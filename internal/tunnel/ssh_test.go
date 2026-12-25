package tunnel

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSSHTarget(t *testing.T) {
	for _, tc := range []struct {
		input, host string
		port        int
	}{
		{"git.example.org", "git.example.org", 2222},
		{"ssh://git.example.org:2022", "git.example.org", 2022},
		{"ssh://git@GIT.example.org:2022/team/project.git", "git.example.org", 2022},
		{"git.example.org:2022", "git.example.org", 2022},
		{"192.0.2.1:2022", "192.0.2.1", 2022},
		{"[2001:db8::1]:2022", "2001:db8::1", 2022},
		{"2001:db8::2", "2001:db8::2", 2222},
	} {
		host, port := sshTarget(tc.input, 2222)
		if host != tc.host || port != tc.port {
			t.Errorf("target %s: %s %d", tc.input, host, port)
		}
		rules, err := Rules([]string{tc.input})
		if err != nil || !slices.Equal(rules, []string{tc.host}) {
			t.Errorf("rule %s: %v %v", tc.input, rules, err)
		}
	}
	for _, input := range []string{"ssh://user:pass@bad.test:2022", "ssh://:2022", "host.test:0", "ssh://host.test:65536", "ssh://host.test:", "ssh://host.test:abc", "ssh://host.test:22@bad.test"} {
		if host, _ := sshTarget(input, 22); host != "" || rule(input) != "" {
			t.Errorf("accepted invalid target %q", input)
		}
	}
}

func TestSSHRoute(t *testing.T) {
	rules := []string{"example.org", "203.0.113.8", "192.0.2.0/24"}
	for _, tc := range []struct {
		host, ip        string
		captured, probe bool
		label           string
	}{
		{"ssh.example.org", "198.18.0.4", true, true, "напрямую по домену"},
		{"ssh.example.org", "203.0.113.50", true, false, "DNS"},
		{"elsewhere.test", "198.18.0.4", true, false, "служебный IP"},
		{"ssh.example.org", "198.18.0.4", false, false, "служебный IP"},
		{"203.0.113.8", "203.0.113.8", true, true, "напрямую по IP"},
		{"test.example.net", "192.0.2.40", true, true, "напрямую по IP"},
		{"10.0.0.1", "10.0.0.1", false, true, "локальная сеть"},
		{"test.example.net", "203.0.113.50", true, true, "через VPN"},
		{"test.example.net", "203.0.113.50", false, false, "вне RouteVPN"},
	} {
		message, ok := sshRoute(tc.host, netip.MustParseAddr(tc.ip), rules, tc.captured)
		if ok != tc.probe || !strings.Contains(message, tc.label) {
			t.Errorf("%s: %t %s", tc.host, ok, message)
		}
	}
}

func TestSSHHandshake(t *testing.T) {
	if os.Getenv("ROUTEVPN_CORE") == "" {
		t.Skip("local socket tests disabled")
	}
	for _, tc := range []struct{ response, expected string }{
		{"notice\r\nSSH-2.0-test-only\r\n", "ответил по SSH"},
		{"HTTP/1.1 200 OK\r\n", "без приветствия"},
		{"", "не пришло вовремя"},
	} {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan string, 1)
		go func() {
			c, err := l.Accept()
			if err != nil {
				got <- ""
				return
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(2 * time.Second))
			line, _ := bufio.NewReader(c).ReadString('\n')
			got <- line
			if tc.response == "" {
				io.Copy(io.Discard, c)
				return
			}
			io.WriteString(c, tc.response)
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		info := sshGreeting(ctx, l.Addr().String())
		cancel()
		l.Close()
		if <-got != "SSH-2.0-RouteVPN\r\n" || !strings.Contains(info, tc.expected) || strings.Contains(info, "test-only") {
			t.Errorf("unexpected result %s", info)
		}
	}
}

func TestSSHConfig(t *testing.T) {
	for _, profile := range []string{Link, WG} {
		c := testConfig(t, profile, false)
		device := c["inbounds"].([]any)[0].(object)
		if device["stack"] != "gvisor" || device["strict_route"] != true || device["dns_mode"] != "hijack" {
			t.Fatalf("unexpected TUN processing: %v", device)
		}
		if _, bypass := device["route_exclude_address"]; bypass {
			t.Fatal("domain rules must not add system-wide IP exceptions")
		}
		var seenSSH, seenDirect bool
		for _, item := range c["route"].(object)["rules"].([]any) {
			r := item.(object)
			if r["outbound"] == "direct" {
				if _, byPort := r["port"]; byPort {
					t.Fatal("direct SSH bypass without exception")
				}
				seenDirect = true
			}
			if r["action"] != "sniff" {
				continue
			}
			if !reflect.DeepEqual(r["port"], []any{float64(22), float64(2022), float64(2222)}) {
				t.Fatal("SSH and web detection must agree on SSH ports")
			}
			if r["sniffer"].([]any)[0] == "ssh" {
				if !seenDirect || r["network"] != "tcp" || r["timeout"] != "10ms" {
					t.Fatal("SSH handling missing or before direct rules")
				}
				seenSSH = true
			} else if !seenSSH || r["invert"] != true {
				t.Fatal("web detection on SSH")
			}
		}
		if !seenSSH || c["route"].(object)["final"] != "vpn" {
			t.Fatal("wrong SSH defaults")
		}
	}
}
