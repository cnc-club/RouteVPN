// On macOS launchd starts a worker on demand. Windows starts it via UAC.
// It runs only the bundled, hash-pinned core and exits when the GUI disconnects.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"time"

	"routevpn/internal/control"
	"routevpn/internal/tunnel"
)

func main() {
	if len(os.Args) != 2 {
		return
	}
	conn, e := control.Dial(os.Args[1])
	if e != nil {
		return
	}
	defer conn.Close()
	core := control.Sibling(control.CoreName)
	if control.Verify(core, control.CoreSHA) != nil || !prepare() {
		fmt.Fprintln(conn, "damaged")
		return
	}
	serve(conn, core)
}

// The first message establishes one profile. Subsequent messages can only
// change its routing rules and address family. An empty object disconnects.
func readRequests(c io.Reader, requests chan<- tunnel.Request, done <-chan struct{}) {
	defer close(requests)
	var profile string
	s := bufio.NewScanner(c)
	s.Buffer(make([]byte, 4096), 1024*1024)
	for s.Scan() {
		var r tunnel.Request
		if json.Unmarshal(s.Bytes(), &r) != nil {
			return
		}
		if r.Update && r.Profile == "" && profile != "" {
			r.Profile = profile
		} else if !r.Update && r.Profile != "" && profile == "" {
			profile = r.Profile
		} else {
			return
		}
		select {
		case requests <- r:
		case <-done:
			return
		}
	}
}

func serve(c net.Conn, core string) {
	requests := make(chan tunnel.Request, 1)
	done := make(chan struct{})
	defer close(done)
	go readRequests(c, requests, done)
	status := func(code string) bool {
		c.SetWriteDeadline(time.Now().Add(3 * time.Second))
		_, e := fmt.Fprintln(c, code)
		return e == nil
	}
	c.SetReadDeadline(time.Now().Add(20 * time.Second))
	req, ok := <-requests
	if !ok {
		return
	}
	c.SetReadDeadline(time.Time{})
	failures := 0
	for {
		if tunnel.OtherTunnel() {
			status("other")
			return
		}
		if !status("starting") {
			return
		}
		probe, e := newProbe()
		if e != nil {
			status("failed")
			return
		}
		cfg, e := tunnel.Build(req, probe)
		if e != nil {
			status("invalid")
			return
		}
		checkCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		check := exec.CommandContext(checkCtx, core, "check", "-c", "stdin")
		check.Stdin = bytes.NewReader(cfg)
		e = check.Run()
		cancel()
		if e != nil {
			status("invalid")
			return
		}
		cmd := exec.Command(core, "run", "-c", "stdin", "--disable-color")
		cmd.Stdin = bytes.NewReader(cfg)
		setGroup(cmd)
		if cmd.Start() != nil {
			status("failed")
			return
		}
		exit := make(chan struct{})
		go func() { cmd.Wait(); close(exit) }()
		ctx, stopProbe := context.WithCancel(context.Background())
		results := make(chan string)
		go monitor(ctx, probe, results)
		apply := false
		crashed := false
	loop:
		for {
			select {
			case next, open := <-requests:
				req, ok = next, open
				apply = open
				failures = 0
				break loop
			case <-exit:
				crashed = true
				break loop
			case code := <-results:
				if code == "online" {
					failures = 0
				}
				if !status(code) {
					ok = false
					break loop
				}
			}
		}
		stopProbe()
		if !crashed {
			signalStop(cmd)
			select {
			case <-exit:
			case <-time.After(4 * time.Second):
				cmd.Process.Kill()
				<-exit
			}
		}
		if !ok {
			status("stopped")
			return
		}
		if apply {
			continue
		}
		failures++
		if failures >= 3 {
			status("failed")
			return
		}
		if !status("retrying") {
			return
		}
		select {
		case next, open := <-requests:
			if !open {
				return
			}
			req = next
		case <-time.After(time.Duration(failures) * time.Second):
		}
	}
}

func newProbe() (tunnel.Probe, error) {
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return tunnel.Probe{}, e
	}
	defer listener.Close()
	return tunnel.Probe{Port: listener.Addr().(*net.TCPAddr).Port, Password: control.Token()}, nil
}

func monitor(ctx context.Context, probe tunnel.Probe, results chan<- string) {
	// This private SOCKS inbound has an explicit VPN-only route, even if the user
	// added the connectivity test domain to their direct list.
	proxy := &url.URL{Scheme: "socks5", Host: fmt.Sprintf("127.0.0.1:%d", probe.Port), User: url.UserPassword("probe", probe.Password)}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	client := &http.Client{Transport: transport, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	delay := 900 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		success := false
		for _, target := range []string{"https://cp.cloudflare.com/generate_204", "https://www.gstatic.com/generate_204"} {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			response, e := client.Do(req)
			if e != nil {
				continue
			}
			io.Copy(io.Discard, io.LimitReader(response.Body, 1024))
			response.Body.Close()
			if response.StatusCode == 204 {
				success = true
				break
			}
		}
		code := "offline"
		if success {
			code = "online"
			if !tunnel.SampleRoutes() {
				code = "conflict"
			}
		}
		select {
		case results <- code:
		case <-ctx.Done():
			return
		}
		delay = 8 * time.Second
		if code == "online" {
			delay = 60 * time.Second
		}
	}
}
