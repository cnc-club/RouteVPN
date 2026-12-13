package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/proxy"
	"routevpn/internal/control"
	"routevpn/internal/tunnel"
)

// TestSelectedProfile is an opt-in check for this specific app and profile.
// No TUN, system changes, cookies, browser session, query strings or raw logs.
// The default test suite does not touch the Keychain or the network.
func TestSelectedProfile(t *testing.T) {
	if os.Getenv("ROUTEVPN_TEST_PROFILE") != "yes" {
		t.Skip("live profile test disabled")
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal("no user configuration directory")
	}
	dataDir = base + string(os.PathSeparator) + "RouteVPN"
	var settings App
	settings.load(dataDir + string(os.PathSeparator) + "settings.json")
	if settings.blocked || settings.profile(settings.Selected) < 0 {
		t.Fatal("missing selection")
	}
	bin := os.Getenv("ROUTEVPN_CORE")
	if control.Verify(bin, control.CoreSHA) != nil {
		t.Fatal("unexpected core digest")
	}
	raw, e := readSecret(settings.Selected)
	if e != nil {
		t.Fatal("no profile access")
	}
	p, e := tunnel.Parse(raw)
	if e != nil || p.Kind != "VLESS" {
		t.Fatal("requires VLESS")
	}
	port := func() int {
		l, e := net.Listen("tcp4", "127.0.0.1:0")
		if e != nil {
			t.Fatal("loopback unavailable")
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	pass := control.Token()
	h, d := port(), port()
	cfg, e := tunnel.Build(tunnel.Request{Profile: raw, Rules: settings.Rules}, tunnel.Probe{Port: h, Password: pass})
	if e != nil {
		t.Fatal("invalid profile")
	}
	var c map[string]any
	if json.Unmarshal(cfg, &c) != nil {
		t.Fatal("invalid config")
	}
	c["inbounds"].([]any)[0] = map[string]any{"type": "socks", "tag": "device", "listen": "127.0.0.1", "listen_port": d, "users": []map[string]string{{"username": "probe", "password": pass}}}
	route := c["route"].(map[string]any)
	route["auto_detect_interface"] = false
	for _, v := range route["rules"].([]any) {
		r := v.(map[string]any)
		if r["outbound"] == "direct" {
			delete(r, "outbound")
			r["action"] = "reject"
		}
	}
	cfg, _ = json.Marshal(c)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "run", "-c", "stdin", "--disable-color")
	cmd.Stdin = bytes.NewReader(cfg)
	if cmd.Start() != nil {
		t.Fatal("failed to launch core")
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	health := testProxy(h, pass)
	device := testProxy(d, pass)
	for i := 0; i < 50; i++ {
		conn, e := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(d), time.Second)
		if e == nil {
			conn.Close()
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	for _, host := range []string{"chatgpt.com", "auth.openai.com", "cdn.oaistatic.com", "cp.cloudflare.com"} {
		if ctx.Err() != nil {
			t.Fatal("check timed out")
		}
		status := checkHTTPS(ctx, health, host, host)
		t.Log(host, "VPN health path", status)
		if !httpStatus(status) {
			t.Error("failed VPN health test")
		}
		for _, q := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
			ips, e := testLookup(ctx, device, host, q)
			if e != nil {
				t.Error(host, q, "DNS:", layer(e))
				continue
			}
			if q == dnsmessage.TypeAAAA {
				if len(ips) != 0 {
					t.Error("unexpected IPv6 DNS answer for", host)
				} else {
					t.Log(host, "no IPv6 records")
				}
				continue
			}
			if len(ips) == 0 {
				t.Error(host, "no A record")
				continue
			}
			status := checkHTTPS(ctx, device, host, ips[0].String())
			t.Log(host, "device IPv4", status)
			if !httpStatus(status) {
				t.Error(host, "failed HTTPS over IPv4")
			}
		}
	}
}

func testProxy(port int, pass string) proxy.ContextDialer {
	x, _ := proxy.SOCKS5("tcp", "127.0.0.1:"+strconv.Itoa(port), &proxy.Auth{User: "probe", Password: pass}, &net.Dialer{Timeout: 6 * time.Second})
	return x.(proxy.ContextDialer)
}

func layer(e error) string {
	var ne net.Error
	if errors.As(e, &ne) && ne.Timeout() {
		return "timeout"
	}
	if errors.Is(e, io.EOF) || errors.Is(e, io.ErrUnexpectedEOF) {
		return "closed"
	}
	for _, s := range []string{"reset by peer", "certificate", "refused", "handshake failure", "network unreachable", "no route to host", "broken pipe"} {
		if strings.Contains(e.Error(), s) {
			return s
		}
	}
	return "failed"
}

func testLookup(parent context.Context, d proxy.ContextDialer, host string, q dnsmessage.Type) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	c, e := d.DialContext(ctx, "tcp", "1.1.1.1:53")
	if e != nil {
		return nil, e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(6 * time.Second))
	msg := dnsmessage.Message{Header: dnsmessage.Header{ID: 174, RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(host + "."), Type: q, Class: dnsmessage.ClassINET}}}
	data, _ := msg.Pack()
	if _, e = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(data))), data...)); e != nil {
		return nil, e
	}
	var n uint16
	if e = binary.Read(c, binary.BigEndian, &n); e != nil {
		return nil, e
	}
	buf := make([]byte, n)
	if _, e = io.ReadFull(c, buf); e != nil {
		return nil, e
	}
	var response dnsmessage.Message
	if e = response.Unpack(buf); e != nil {
		return nil, e
	}
	if response.RCode != dnsmessage.RCodeSuccess {
		return nil, errors.New("resolver failure")
	}
	var ips []netip.Addr
	for _, a := range response.Answers {
		switch v := a.Body.(type) {
		case *dnsmessage.AResource:
			ips = append(ips, netip.AddrFrom4(v.A))
		case *dnsmessage.AAAAResource:
			ips = append(ips, netip.AddrFrom16(v.AAAA))
		}
	}
	return ips, nil
}

func httpStatus(status string) bool {
	return len(status) >= 8 && strings.HasPrefix(status, "HTTP ") && status[5] >= '1' && status[5] <= '5'
}

func checkHTTPS(parent context.Context, d proxy.ContextDialer, name, target string) string {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	c, e := d.DialContext(ctx, "tcp", net.JoinHostPort(target, "443"))
	if e != nil {
		return "TCP " + layer(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(15 * time.Second))
	client := tls.Client(c, &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12})
	if e := client.HandshakeContext(ctx); e != nil {
		return "TLS " + layer(e)
	}
	method := "HEAD"
	if name == "chatgpt.com" && target != name {
		method = "GET"
	}
	req, _ := http.NewRequest(method, "https://"+name+"/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	if e := req.Write(client); e != nil {
		return "send " + layer(e)
	}
	response, e := http.ReadResponse(bufio.NewReader(client), req)
	if e != nil {
		return "headers " + layer(e)
	}
	defer response.Body.Close()
	if method == "GET" {
		c.SetDeadline(time.Now().Add(30 * time.Second))
		var body io.Reader = response.Body
		if response.Header.Get("Content-Encoding") == "gzip" {
			g, e := gzip.NewReader(body)
			if e != nil {
				return "gzip " + layer(e)
			}
			defer g.Close()
			body = g
		}
		n, err := io.Copy(io.Discard, io.LimitReader(body, 4<<20))
		if err != nil {
			return "body " + layer(err) + " after " + strconv.FormatInt(n, 10) + " bytes"
		}
		if n == 0 || n == 4<<20 {
			return "invalid page size"
		}
		return "HTTP " + strconv.Itoa(response.StatusCode) + " " + strconv.FormatInt(n, 10) + " bytes"
	}
	return "HTTP " + strconv.Itoa(response.StatusCode)
}
