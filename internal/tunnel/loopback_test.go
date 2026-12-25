package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/proxy"
)

// Exercise the real core on loopback. Two different HTTP servers
// identify which outbound handled the request. No TUN, system DNS or real VPN.
func TestLoopback(t *testing.T) {
	t.Run("macOS", func(t *testing.T) { testLoopback(t, false) })
	t.Run("WindowsDNSFailover", func(t *testing.T) { testLoopback(t, true) })
}

func testLoopback(t *testing.T, windows bool) {
	bin := os.Getenv("ROUTEVPN_CORE")
	if bin == "" {
		t.Skip("set ROUTEVPN_CORE")
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "direct") }))
	defer target.Close()
	peer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: peer.Certificate().Raw}))
	key := peer.TLS.Certificates[0].PrivateKey
	peer.Close()
	keyPEM := encodeKey(t, key)
	port := func() int {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	service, device, health := port(), port(), port()
	const uid = "00112233-4455-4677-8899-aabbccddeeff"
	var log1, log2 bytes.Buffer
	start := func(config object, log *bytes.Buffer) {
		b, _ := json.Marshal(config)
		cmd := exec.Command(bin, "run", "-c", "stdin", "--disable-color")
		cmd.Stdin = bytes.NewReader(b)
		cmd.Stderr = log
		cmd.Stdout = log
		if e := cmd.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			cmd.Process.Kill()
			cmd.Wait()
			if t.Failed() {
				t.Log(log.String())
			}
		})
	}
	// A test VLESS endpoint sends any TCP request to a different HTTP server.
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "vpn") }))
	defer second.Close()
	sshPort, tunnelKey := sshFixture(t, "tunnel")
	directPort, directKey := sshFixture(t, "direct")
	start(object{
		"inbounds": []object{{"type": "vless", "listen": "127.0.0.1", "listen_port": service, "users": []object{{"uuid": uid}}, "tls": object{"enabled": true, "certificate": cert, "key": keyPEM}}},
		"route": object{"rules": []object{
			{"port": []int{22, 2022, 2222}, "action": "route", "outbound": "local", "override_address": "127.0.0.1", "override_port": sshPort},
			{"action": "route", "outbound": "local", "override_address": "127.0.0.1", "override_port": second.Listener.Addr().(*net.TCPAddr).Port},
		}},
		"outbounds": []object{{"type": "direct", "tag": "local"}},
	}, &log1)
	link := fmt.Sprintf("vless://%s@127.0.0.1:%d?security=tls&sni=example.com", uid, service)
	initial := []string{"bypass.test", "*.direct.test", "203.0.113.0/24"}
	live, e := NewLiveRules(t.TempDir(), initial)
	if e != nil {
		t.Fatal(e)
	}
	cfg, e := makeConfig(Request{Profile: link, Rules: initial}, Probe{health, "localtest"}, windows, routeSource, live)
	if e != nil {
		t.Fatal(e)
	}
	var c object
	json.Unmarshal(cfg, &c)
	c["inbounds"].([]any)[0] = object{"tag": "device", "type": "socks", "listen": "127.0.0.1", "listen_port": device}
	c["route"].(object)["auto_detect_interface"] = false
	// Redirect the test's direct SSH targets to a high local port. Keep all
	// production rules (including fake IP restoration) and their order intact.
	var routes []any
	for _, item := range c["route"].(object)["rules"].([]any) {
		r := item.(object)
		if r["outbound"] == "direct" {
			sub := object{}
			for k, v := range r {
				sub[k] = v
			}
			sub["port"] = []int{22, 2022, 2222}
			sub["network"] = "tcp"
			sub["override_address"] = "127.0.0.1"
			sub["override_port"] = directPort
			routes = append(routes, sub)
		}
		routes = append(routes, item)
	}
	c["route"].(object)["rules"] = routes
	c["outbounds"].([]any)[0].(object)["tls"].(object)["certificate"] = cert
	c["dns"].(object)["servers"].([]any)[0] = object{"type": "hosts", "tag": "outside", "predefined": object{"bypass.test": "127.0.0.1", "a.bypass.test": "127.0.0.1", "a.direct.test": "127.0.0.1"}}
	servers := c["dns"].(object)["servers"].([]any)
	answers := object{"bypass.test": "192.0.2.1", "unlisted.test": []string{"192.0.2.10", "2001:db8::10"}, "missing.test": "192.0.2.20", "timeout.test": "192.0.2.30"}
	var queries atomic.Int32
	if windows {
		if servers[1].(object)["detour"] != "vpn" || servers[2].(object)["detour"] != "vpn" {
			t.Fatal("both resolvers must use the tunnel")
		}
		servers[1] = object{"type": "udp", "tag": "inside", "server": "127.0.0.1", "server_port": brokenResolver(t, &queries)}
		servers[2] = object{"type": "hosts", "tag": "inside-backup", "predefined": answers}
	} else {
		servers[1] = object{"type": "hosts", "tag": "inside", "predefined": answers}
	}
	start(c, &log2)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	for _, p := range []int{device, service} {
		for {
			conn, e := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), 100*time.Millisecond)
			if e == nil {
				conn.Close()
				break
			}
			if ctx.Err() != nil {
				t.Fatal("core did not listen")
			}
			time.Sleep(40 * time.Millisecond)
		}
	}
	for _, test := range []struct {
		domain, want string
		check        bool
	}{
		{"bypass.test", "direct", false}, {"a.bypass.test", "direct", false}, {"a.direct.test", "direct", false},
		{"unlisted.test", "vpn", false}, {"notbypass.test", "vpn", false}, {"bypass.test", "vpn", true},
		{"[2001:db8::1]", "reject", false},
	} {
		proxy, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", device))
		if test.check {
			proxy, _ = url.Parse(fmt.Sprintf("socks5://probe:localtest@127.0.0.1:%d", health))
		}
		client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 3 * time.Second}
		res, e := client.Get(strings.Replace(target.URL, "127.0.0.1", test.domain, 1))
		if test.want == "reject" {
			if e == nil {
				res.Body.Close()
				t.Fatal("cached IPv6 destination reached a server")
			}
			if strings.Contains(e.Error(), "timeout") {
				t.Fatal("IPv6 connection hung instead of failing promptly")
			}
			continue
		}
		if e != nil {
			t.Fatalf("%s: %v", test.domain, e)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if string(b) != test.want {
			t.Fatalf("%s: got %s want %s", test.domain, b, test.want)
		}
		t.Logf("%s (probe=%t) → %s", test.domain, test.check, b)
	}
	socks, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", device), nil, &net.Dialer{Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	lookup := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		return socks.(proxy.ContextDialer).DialContext(ctx, "tcp", "1.1.1.1:53")
	}}
	// OpenSSH resolves the host first and hands a numeric address to TCP.
	ips, err := lookup.LookupIP(ctx, "ip4", "a.bypass.test.")
	if err != nil || len(ips) == 0 || !strings.HasPrefix(ips[0].String(), "198.18.") {
		t.Fatalf("fake DNS: %v %v", ips, err)
	}
	if windows {
		if queries.Load() == 0 {
			t.Fatal("health probe skipped protected DNS for a bypass domain")
		}
		ips, err := lookup.LookupIP(ctx, "ip4", "unlisted.test.")
		if err != nil || len(ips) != 1 || ips[0].String() != "192.0.2.10" {
			t.Fatalf("DNS fallback: %v %v", ips, err)
		}
		if ips, err := lookup.LookupIP(ctx, "ip4", "missing.test."); err == nil || len(ips) != 0 {
			t.Fatal("replaced a valid negative answer with a backup result")
		}
		if ips, err := lookup.LookupIP(ctx, "ip4", "timeout.test."); err != nil || len(ips) != 1 || ips[0].String() != "192.0.2.30" {
			t.Fatalf("no fallback after a DNS timeout: %v %v", ips, err)
		}
	}
	for _, test := range []struct{ address, want string }{
		{ips[0].String() + ":2022", "direct"}, {"a.direct.test:2022", "direct"}, {"203.0.113.5:2022", "direct"},
		{"192.0.2.10:2022", "tunnel"}, {"unlisted.test:2022", "tunnel"},
		{ips[0].String() + ":22", "direct"}, {"203.0.113.5:22", "direct"}, {"a.direct.test:2222", "direct"},
		{"192.0.2.10:22", "tunnel"}, {"unlisted.test:2222", "tunnel"},
	} {
		start := time.Now()
		conn, err := socks.(proxy.ContextDialer).DialContext(ctx, "tcp", test.address)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		greeting, err := bufio.NewReader(conn).ReadString('\n')
		conn.Close()
		if err != nil || greeting != "SSH-2.0-"+test.want+"\r\n" {
			t.Fatalf("SSH %s: got %q %v", test.address, greeting, err)
		}
		t.Logf("SSH %s → %s in %v", test.address, test.want, time.Since(start))
		conn, err = socks.(proxy.ContextDialer).DialContext(ctx, "tcp", test.address)
		if err != nil {
			t.Fatal(err)
		}
		key := directKey
		if test.want == "tunnel" {
			key = tunnelKey
		}
		sshTyping(t, conn, test.address, key, func() {
			if test.address == "203.0.113.5:22" {
				// Drop this very SSH server from the direct list mid-session.
				if err := live.Update(initial[:2]); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	// Keep one connection alive as both rule sets change and verify that
	// subsequent connections take the new route using the same core process.
	purl, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", device))
	transport := &http.Transport{Proxy: http.ProxyURL(purl)}
	defer transport.CloseIdleConnections()
	persistent := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	fresh := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(purl), DisableKeepAlives: true}, Timeout: 2 * time.Second}
	get := func(client *http.Client) string {
		response, err := client.Get(strings.Replace(target.URL, "127.0.0.1", "bypass.test", 1))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return string(body)
	}
	if get(persistent) != "direct" {
		t.Fatal("initial path")
	}
	for _, change := range []struct {
		rules     []string
		want, ssh string
	}{
		{nil, "vpn", "tunnel"}, {initial, "direct", "direct"}, {[]string{"203.0.113.5"}, "vpn", "direct"}, {[]string{"bypass.test"}, "direct", "tunnel"},
	} {
		if err := live.Update(change.rules); err != nil {
			t.Fatal(err)
		}
		for until := time.Now().Add(4 * time.Second); ; {
			time.Sleep(120 * time.Millisecond)
			path := get(fresh)
			conn, err := socks.(proxy.ContextDialer).DialContext(ctx, "tcp", "203.0.113.5:22")
			if err != nil {
				t.Fatal(err)
			}
			conn.SetReadDeadline(time.Now().Add(time.Second))
			greeting, _ := bufio.NewReader(conn).ReadString('\n')
			conn.Close()
			if path == change.want && greeting == "SSH-2.0-"+change.ssh+"\r\n" {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("rules not reloaded: HTTP %q, SSH %q", path, greeting)
			}
		}
		if get(persistent) != "direct" {
			t.Fatal("existing connection changed path")
		}
	}
}

// Local DNS fixture. Return SERVFAIL for the health probe and normal traffic,
// and a valid NXDOMAIN for a name that the backup would otherwise resolve.
func brokenResolver(t *testing.T, queries *atomic.Int32) int {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, addr, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			m.Response, m.RecursionAvailable = true, true
			m.RCode = dnsmessage.RCodeServerFailure
			switch m.Questions[0].Name.String() {
			case "timeout.test.":
				continue
			case "missing.test.":
				m.RCode = dnsmessage.RCodeNameError
			case "bypass.test.":
				queries.Add(1)
			}
			if data, err := m.Pack(); err == nil {
				conn.WriteTo(data, addr)
			}
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func encodeKey(t *testing.T, key any) string {
	b, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		t.Fatal(e)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b}))
}
