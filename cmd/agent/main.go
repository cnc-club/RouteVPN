// On macOS launchd starts a worker on demand. Windows uses SCM or UAC.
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
	"os"
	"os/exec"
	"strings"
	"time"

	"routevpn/internal/control"
	"routevpn/internal/tunnel"
)

func main() {
	if len(os.Args) != 2 {
		return
	}
	if strings.HasPrefix(os.Args[1], "--windows-service=") {
		runService(os.Args[1])
		return
	}
	if os.Args[1] == "--test-vless" {
		fmt.Println(profileCheckCommand())
		return
	}
	conn, e := control.Dial(os.Args[1])
	if e != nil {
		return
	}
	defer conn.Close()
	core := control.Sibling(control.CoreName)
	if control.VerifyCore(core) != nil || !prepare() {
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
	dir, err := rulesDirectory()
	if err != nil {
		status("failed")
		return
	}
	defer os.RemoveAll(dir)
	live, err := tunnel.NewLiveRules(dir, req.Rules)
	if err != nil {
		status("invalid")
		return
	}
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
		cfg, e := live.Build(req, probe)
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
		signals := &coreSignals{}
		cmd.Stdout, cmd.Stderr = signals, signals
		setGroup(cmd)
		if cmd.Start() != nil {
			status("failed")
			return
		}
		exit := make(chan struct{})
		go func() { cmd.Wait(); close(exit) }()
		ctx, stopProbe := context.WithCancel(context.Background())
		results := make(chan string)
		go monitor(ctx, probe, signals, results)
		apply := false
		crashed := false
	loop:
		for {
			select {
			case next, open := <-requests:
				if open {
					if err := live.Update(next.Rules); err != nil {
						_ = live.Update(req.Rules)
						if !status("rules-error") {
							ok = false
							break loop
						}
						continue
					}
					if next.AllowIPv6 == req.AllowIPv6 {
						req = next
						if !status("rules-ok") {
							ok = false
							break loop
						}
						continue
					}
				}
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
			if live.Update(next.Rules) != nil {
				status("rules-error")
				continue
			}
			if next.AllowIPv6 == req.AllowIPv6 {
				status("rules-ok")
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

func monitor(ctx context.Context, probe tunnel.Probe, signals *coreSignals, results chan<- string) {
	client := probeClient(probe)
	delay := 900 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		code := signals.explain(checkVPN(ctx, client))
		if code == "online" && !tunnel.SampleRoutes() {
			code = "conflict"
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
