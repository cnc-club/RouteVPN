package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"routevpn/internal/control"
	"routevpn/internal/tunnel"
)

// Opt in only on an ephemeral Windows runner. Route just TEST-NET-1 and
// leave system DNS alone. All peers and answers are local test fixtures.
func TestWindowsTUN(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("ROUTEVPN_TEST_WINDOWS_TUN") != "yes" || os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("requires isolated Windows runner")
	}
	core := os.Getenv("ROUTEVPN_CORE")
	if control.VerifyCore(core) != nil || !prepare() {
		t.Fatal("need a verified Windows core and elevated test process")
	}
	testVLESSHealth(t, core, true, false)
}

func TestVLESSHealth(t *testing.T) {
	core := os.Getenv("ROUTEVPN_CORE")
	if core == "" {
		t.Skip("set ROUTEVPN_CORE")
	}
	t.Run("Online", func(t *testing.T) { testVLESSHealth(t, core, false, false) })
	t.Run("NamesUnavailable", func(t *testing.T) { testVLESSHealth(t, core, false, true) })
}

func TestProfileCheckRefused(t *testing.T) {
	core := os.Getenv("ROUTEVPN_CORE")
	if core == "" {
		t.Skip("set ROUTEVPN_CORE")
	}
	unused, err := newProbe()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	link := fmt.Sprintf("vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:%d?security=tls&sni=example.com", unused.Port)
	if code := checkProfile(ctx, core, link, false); code != "offline-server" {
		t.Fatalf("closed VLESS endpoint gave %q", code)
	}
}

func testVLESSHealth(t *testing.T, core string, native, brokenDNS bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "example.org" {
			fmt.Fprint(w, "local VPN fixture")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer site.Close()
	key, err := x509.MarshalPKCS8PrivateKey(site.TLS.Certificates[0].PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: site.Certificate().Raw}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	roots := x509.NewCertPool()
	roots.AddCert(site.Certificate())
	trust := &tls.Config{RootCAs: roots, ServerName: "example.com"}
	probe, err := newProbe()
	if err != nil {
		t.Fatal(err)
	}
	peer, err := newProbe()
	if err != nil || peer.Port == probe.Port {
		t.Fatal("cannot reserve local VLESS test port")
	}
	const uuid = "00112233-4455-4677-8899-aabbccddeeff"
	link := fmt.Sprintf("vless://%s@127.0.0.1:%d?security=tls&sni=example.com", uuid, peer.Port)
	var config []byte
	if native {
		config, err = tunnel.Build(tunnel.Request{Profile: link}, probe)
	} else {
		config, err = tunnel.ProfileCheck(link, false, probe)
	}
	if err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	var cfg object
	if err = json.Unmarshal(config, &cfg); err != nil {
		t.Fatal(err)
	}
	ins := cfg["inbounds"].([]any)
	if native {
		tun := ins[0].(object)
		tun["route_address"] = []string{"192.0.2.0/24"}
		tun["dns_mode"] = "disabled"
	} else {
		if len(ins) != 1 || ins[0].(object)["tag"] != "health" || cfg["route"].(object)["auto_detect_interface"] != nil {
			t.Fatal("standalone check must not manage routes")
		}
		// Only the test peer needs a direct outbound to its local fixture.
		cfg["outbounds"] = append(cfg["outbounds"].([]any), object{"type": "direct", "tag": "direct"})
	}
	cfg["inbounds"] = append(ins, object{"type": "vless", "tag": "peer", "listen": "127.0.0.1", "listen_port": peer.Port,
		"users": []object{{"uuid": uuid}}, "tls": object{"enabled": true, "certificate": certPEM, "key": keyPEM}})
	cfg["outbounds"].([]any)[0].(object)["tls"].(object)["certificate"] = certPEM
	route := cfg["route"].(object)
	route["rules"] = append([]any{object{"inbound": "peer", "action": "route", "outbound": "direct",
		"override_address": "127.0.0.1", "override_port": site.Listener.Addr().(*net.TCPAddr).Port}}, route["rules"].([]any)...)
	for _, server := range cfg["dns"].(object)["servers"].([]any) {
		s := server.(object)
		tag := s["tag"]
		clear(s)
		s["tag"], s["type"] = tag, "hosts"
		if brokenDNS {
			s["predefined"] = object{"cp.cloudflare.com": "2001:db8::10", "www.gstatic.com": "2001:db8::11"}
		} else {
			s["predefined"] = object{"example.org": "192.0.2.15", "cp.cloudflare.com": "192.0.2.10", "www.gstatic.com": "192.0.2.11", "device.test": "192.0.2.12"}
		}
	}
	config, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, core, "run", "-c", "stdin", "--disable-color")
	cmd.Stdin = bytes.NewReader(config)
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	setGroup(cmd)
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exit := make(chan struct{})
	go func() { cmd.Wait(); close(exit) }()
	defer func() {
		signalStop(cmd)
		select {
		case <-exit:
		case <-time.After(4 * time.Second):
			cmd.Process.Kill()
			<-exit
		}
		if t.Failed() {
			t.Log(log.String())
		}
	}()
	// Wait for the authenticated listener before running production probes.
	for {
		c, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", probe.Port), 200*time.Millisecond)
		if err == nil {
			c.Close()
			break
		}
		select {
		case <-exit:
			t.Fatal("core exited before probe")
		case <-ctx.Done():
			t.Fatal("core readiness timeout")
		case <-time.After(100 * time.Millisecond):
		}
	}
	health := probeClient(probe)
	health.Transport.(*http.Transport).TLSClientConfig = trust
	if got := tunnel.CheckSite(ctx, health.Transport); got == brokenDNS {
		t.Fatalf("startup site via local VLESS = %v, DNS broken = %v", got, brokenDNS)
	}
	want := "online"
	if brokenDNS {
		want = "offline-names"
	}
	if code := checkVPN(ctx, health); code != want {
		t.Fatalf("VPN-only health check returned %s, want %s", code, want)
	}
	t.Log("VPN-only health check through local VLESS:", want)
	if !native {
		return
	}
	// Confirm Windows selected TUN before sending DNS and HTTPS traffic.
	for {
		c, err := net.Dial("udp4", "192.0.2.12:443")
		if err == nil {
			ip := c.LocalAddr().(*net.UDPAddr).IP.String()
			c.Close()
			if ip == "172.29.231.1" {
				break
			}
		}
		select {
		case <-exit:
			t.Fatal("core exited while creating the adapter")
		case <-ctx.Done():
			t.Fatal("Windows did not select TUN")
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Log("Windows selected the TUN for TEST-NET-1")
	resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, "192.0.2.53:53")
	}}
	ips, err := resolver.LookupIP(ctx, "ip4", "device.test.")
	if err != nil || len(ips) != 1 || ips[0].String() != "192.0.2.12" {
		t.Fatalf("DNS via TUN: %v %v", ips, err)
	}
	device := &http.Client{Transport: &http.Transport{TLSClientConfig: trust, DisableKeepAlives: true}}
	if status, err := probeHTTP(ctx, device, http.MethodGet, "https://192.0.2.12/", 6*time.Second); err != nil || status != http.StatusNoContent {
		t.Fatalf("HTTPS via TUN: %d %v", status, err)
	}
	t.Log("Windows DNS and HTTPS passed through TUN with a local VLESS peer")
}
