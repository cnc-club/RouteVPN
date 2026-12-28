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

// Rule updates reuse the current profile. A new profile needs an explicit
// Next request, accepted by serve only after the previous worker has exited.
// An empty object disconnects and cancels the current attempt.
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
		if r.Refresh {
			if profile == "" || r.Update || r.Next || r.Profile != "" || len(r.Rules) != 0 || r.AllowIPv6 {
				return
			}
		} else if r.Update && !r.Next && r.Profile == "" && profile != "" {
			r.Profile = profile
		} else if !r.Update && r.Profile != "" && r.Next == (profile != "") {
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
	session, cancelSession := context.WithCancel(context.Background())
	defer cancelSession()
	go func() {
		defer cancelSession()
		readRequests(c, requests, done)
	}()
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
	testing := true
	// Ask only for the next candidate, keeping one authorization for the
	// entire connection. No TUN or network check survives between attempts.
	nextProfile := func(code string) bool {
		if !status(code) {
			return false
		}
		c.SetReadDeadline(time.Now().Add(2 * time.Minute))
		next, open := <-requests
		c.SetReadDeadline(time.Time{})
		if !open || !next.Next || next.Update {
			return false
		}
		if live.Update(next.Rules) != nil {
			status("invalid")
			return false
		}
		req = next
		return true
	}
	failures := 0
	for session.Err() == nil {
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
		api, e := newProbe()
		if e != nil || api.Port == probe.Port {
			status("failed")
			return
		}
		live.EnableRefresh(api)
		cfg, e := live.Build(req, probe)
		if e == nil {
			checkCtx, cancel := context.WithTimeout(session, 10*time.Second)
			check := exec.CommandContext(checkCtx, core, "check", "-c", "stdin")
			check.Stdin = bytes.NewReader(cfg)
			e = check.Run()
			cancel()
		}
		if session.Err() != nil {
			return
		}
		if e != nil {
			if testing {
				if nextProfile("next-invalid") {
					continue
				}
				return
			}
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
		ctx, stopProbe := context.WithCancel(session)
		results := make(chan string)
		go monitor(ctx, probe, signals, results, testing)
		retryCode := "next-failed"
		apply := false
		crashed := false
		var dns bypassDNS
		dnsReady := false
		var refresh *tunnel.Refresher
		var closeResolver func()
		var job *tunnel.RefreshJob
		var finished <-chan struct{}
	loop:
		for {
			select {
			case <-finished:
				finished = nil
				if !status(fmt.Sprintf("refresh-%d", job.Result)) {
					ok = false
					break loop
				}
			case next, open := <-requests:
				if open && next.Refresh {
					if refresh == nil {
						status("refresh-3")
						continue
					}
					job = refresh.Start()
					finished = job.Done
					continue
				}
				if open && (testing || !next.Update) {
					ok = false
					break loop
				}
				if open {
					if err := live.Update(next.Rules); err != nil ||
						(dnsReady && next.AllowIPv6 == req.AllowIPv6 && !dns.apply(live)) {
						_ = live.Update(req.Rules)
						if !status("rules-error") {
							ok = false
							break loop
						}
						continue
					}
					if next.AllowIPv6 == req.AllowIPv6 {
						if refresh != nil {
							refresh.Update(live)
						}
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
				if testing && code != "online" {
					retryCode = "next-" + code
					break loop
				}
				if code == "online" {
					// The DNS peer exists only after this core has started and
					// its routes have passed the connection check.
					if !dnsReady && !dns.apply(live) {
						status("dns-error")
						ok = false
						break loop
					}
					if !dnsReady {
						resolver, closeIdle := desktopResolver(api, live.DualStack())
						closeResolver = closeIdle
						refresh = tunnel.NewRefresher(live, resolver)
					}
					dnsReady = true
					testing = false
					failures = 0
				}
				if !status(code) {
					ok = false
					break loop
				}
			}
		}
		stopProbe()
		if refresh != nil {
			refresh.Close()
			closeResolver()
		}
		dns.close()
		if !crashed {
			signalStop(cmd)
			select {
			case <-exit:
			case <-time.After(4 * time.Second):
				cmd.Process.Kill()
				<-exit
			}
		}
		if !ok || session.Err() != nil {
			status("stopped")
			return
		}
		if testing {
			if nextProfile(retryCode) {
				continue
			}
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
			if open && next.Refresh {
				status("refresh-3")
				continue
			}
			if !open || !next.Update {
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

func monitor(ctx context.Context, probe tunnel.Probe, signals *coreSignals, results chan<- string, testing bool) {
	client := probeClient(probe)
	delay := 900 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		var code string
		if testing {
			testing = false
			if tunnel.CheckSite(ctx, client.Transport) {
				code = "online"
			} else {
				code = "offline"
			}
		} else {
			code = signals.explain(checkVPN(ctx, client))
		}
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
