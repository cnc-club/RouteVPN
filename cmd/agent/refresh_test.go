package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	"routevpn/internal/tunnel"
)

// No TUN or public DNS. Change a real cached response with 1 hour left,
// keeping the original TCP stream open throughout the operation.
func TestRefreshRunningCore(t *testing.T) {
	core := os.Getenv("ROUTEVPN_CORE")
	if core == "" {
		t.Skip("set ROUTEVPN_CORE")
	}
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	var queries atomic.Int32
	go func() {
		buf := make([]byte, 2048)
		for {
			n, remote, e := udp.ReadFrom(buf)
			if e != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil || len(msg.Questions) != 1 {
				continue
			}
			q := msg.Questions[0]
			msg.Response = true
			msg.RecursionAvailable = true
			if q.Type == dnsmessage.TypeA && q.Name.String() == "git.example." {
				last := byte(1)
				if queries.Add(1) == 2 {
					last = 2
				}
				msg.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 3600}, Body: &dnsmessage.AResource{A: [4]byte{127, 0, 0, last}}}}
			}
			if reply, e := msg.Pack(); e == nil {
				_, _ = udp.WriteTo(reply, remote)
			}
		}
	}()
	httpSite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.RemoteAddr) }))
	defer httpSite.Close()
	getProbe := func() tunnel.Probe {
		p, e := newProbe()
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	api, health, device := getProbe(), getProbe(), getProbe()
	live, err := tunnel.NewLiveRules(t.TempDir(), []string{"git.example"})
	if err != nil {
		t.Fatal(err)
	}
	live.EnableRefresh(api)
	raw, err := live.Build(tunnel.Request{Profile: "vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:443?security=tls&sni=example.com", Rules: []string{"git.example"}}, health)
	if err != nil {
		t.Fatal(err)
	}
	type obj = map[string]any
	var cfg obj
	if err = json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["inbounds"].([]any)[0] = obj{"type": "socks", "tag": "device", "listen": "127.0.0.1", "listen_port": device.Port}
	cfg["route"].(obj)["auto_detect_interface"] = false
	cfg["dns"].(obj)["servers"].([]any)[0] = obj{"type": "udp", "tag": "outside", "server": "127.0.0.1", "server_port": udp.LocalAddr().(*net.UDPAddr).Port}
	raw, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	cmd := exec.Command(core, "run", "-c", "stdin", "--disable-color")
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Stderr = &logs
	cmd.Stdout = &logs
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Log(logs.String())
		}
	}()
	proxy, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", device.Port))
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	defer transport.CloseIdleConnections()
	persistent := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	get := func(c *http.Client) string {
		res, e := c.Get(strings.Replace(httpSite.URL, "127.0.0.1", "git.example", 1))
		if e != nil {
			return ""
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return string(body)
	}
	start := time.Now()
	var session string
	for session == "" && time.Since(start) < 4*time.Second {
		time.Sleep(50 * time.Millisecond)
		session = get(persistent)
	}
	if session == "" || queries.Load() != 1 {
		t.Fatalf("initial request failed, DNS count %d", queries.Load())
	}
	rejected := api
	rejected.Password = "invalid"
	bad, closeBad := desktopResolver(rejected, false)
	defer closeBad()
	if bad.Flush(context.Background()) == nil {
		t.Fatal("unauthenticated cache reset")
	}
	res, closeIdle := desktopResolver(api, false)
	defer closeIdle()
	r := tunnel.NewRefresher(live, res)
	defer r.Close()
	for i := 2; i <= 3; i++ {
		j := r.Start()
		<-j.Done
		if j.Result != tunnel.RefreshOK || queries.Load() != int32(i) {
			t.Fatalf("refresh %d: code %d, DNS count %d", i, j.Result, queries.Load())
		}
		if get(persistent) != session {
			t.Fatal("established connection interrupted")
		}
		fresh := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 2 * time.Second}
		if got := get(fresh); (got != "") != (i == 3) || queries.Load() != int32(i) {
			t.Fatalf("fresh connection did not use new cached answer %d: %q (%d queries)", i, got, queries.Load())
		}
	}
}
