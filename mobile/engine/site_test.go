package engine

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"routevpn/internal/tunnel"
)

// Keep the TLS peer and the control page on loopback. The only DNS answer
// for example.org is a TEST-NET address. Only the local VLESS server knows
// how to deliver the request to the fixture.
func TestMobileStartupViaVLESS(t *testing.T) {
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.org" {
			t.Error("unexpected host")
		}
		fmt.Fprint(w, "local site")
	}))
	defer site.Close()
	key, err := x509.MarshalPKCS8PrivateKey(site.TLS.Certificates[0].PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: site.Certificate().Raw}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	e := &Engine{device: newDevice(), dir: t.TempDir()}
	defer e.Close()
	rules := []string{"example.org", "192.0.2.0/24"}
	e.live, err = tunnel.NewLiveRules(e.dir, rules)
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Replace(fixture, ":443?", fmt.Sprintf(":%d?", port), 1)
	data, err := e.live.Build(tunnel.Request{Profile: raw, Rules: rules}, tunnel.Probe{})
	if err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	var cfg object
	if err = json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["dns"] = object{"strategy": "ipv4_only", "servers": []object{
		{"tag": "outside", "type": "hosts"},
		{"tag": "inside", "type": "hosts", "predefined": object{"example.org": "192.0.2.25"}},
	}}
	cfg["inbounds"] = append(cfg["inbounds"].([]any), object{
		"type": "vless", "tag": "peer", "listen": "127.0.0.1", "listen_port": port,
		"users": []object{{"uuid": "00112233-4455-4677-8899-aabbccddeeff"}},
		"tls":   object{"enabled": true, "certificate": certPEM, "key": keyPEM}})
	cfg["outbounds"].([]any)[0].(object)["tls"].(object)["certificate"] = certPEM
	route := cfg["route"].(object)
	route["rules"] = append([]any{object{"inbound": "peer", "action": "route", "outbound": "direct",
		"override_address": "127.0.0.1", "override_port": site.Listener.Addr().(*net.TCPAddr).Port}}, route["rules"].([]any)...)
	data, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.boot(data); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(site.Certificate())
	transport := e.siteTransport()
	transport.TLSClientConfig = &tls.Config{RootCAs: roots, ServerName: "example.com"}
	if !tunnel.CheckSite(e.device.ctx, transport) {
		t.Fatal("mobile VLESS check failed")
	}
}

func TestCloseCancelsMobileCheck(t *testing.T) {
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	raw := strings.Replace(fixture, "127.0.0.1:443", listener.Addr().String(), 1)
	e, err := Start(Config{Profile: raw, Rules: "example.org"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	done := make(chan bool, 1)
	go func() { done <- e.CheckSite() }()
	listener.SetDeadline(time.Now().Add(3 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	go e.Close()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("closed check passed")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("closing did not interrupt HTTPS")
	}
}
