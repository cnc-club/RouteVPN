package tunnel

import (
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
	"testing"
	"time"
)

// Exercise the real core on loopback. Two different HTTP servers
// identify which outbound handled the request. No TUN, system DNS or real VPN.
func TestLoopback(t *testing.T) {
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
	start(object{
		"inbounds":  []object{{"type": "vless", "listen": "127.0.0.1", "listen_port": service, "users": []object{{"uuid": uid}}, "tls": object{"enabled": true, "certificate": cert, "key": keyPEM}}},
		"route":     object{"rules": []object{{"action": "route", "outbound": "local", "override_address": "127.0.0.1", "override_port": second.Listener.Addr().(*net.TCPAddr).Port}}},
		"outbounds": []object{{"type": "direct", "tag": "local"}},
	}, &log1)
	link := fmt.Sprintf("vless://%s@127.0.0.1:%d?security=tls&sni=example.com", uid, service)
	cfg, e := Build(Request{Profile: link, Rules: []string{"bypass.test", "*.direct.test", "203.0.113.0/24"}}, Probe{health, "localtest"})
	if e != nil {
		t.Fatal(e)
	}
	var c object
	json.Unmarshal(cfg, &c)
	c["inbounds"].([]any)[0] = object{"tag": "device", "type": "socks", "listen": "127.0.0.1", "listen_port": device}
	c["route"].(object)["auto_detect_interface"] = false
	c["outbounds"].([]any)[0].(object)["tls"].(object)["certificate"] = cert
	c["dns"].(object)["servers"].([]any)[0] = object{"type": "hosts", "tag": "outside", "predefined": object{"bypass.test": "127.0.0.1", "a.bypass.test": "127.0.0.1", "a.direct.test": "127.0.0.1"}}
	c["dns"].(object)["servers"].([]any)[1] = object{"type": "hosts", "tag": "inside", "predefined": object{"bypass.test": "192.0.2.1", "unlisted.test": []string{"192.0.2.10", "2001:db8::10"}}}
	start(c, &log2)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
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
}

func encodeKey(t *testing.T, key any) string {
	b, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		t.Fatal(e)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b}))
}
