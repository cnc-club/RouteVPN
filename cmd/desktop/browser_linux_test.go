//go:build linux && !android

package main

import (
	"github.com/zalando/go-keyring"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserLoopback(t *testing.T) {
	const host = "127.0.0.1:43210"
	const origin = "http://" + host
	page := browserPage(strings.ReplaceAll(ui, "__TOKEN__", nonce))
	if strings.Contains(page, nonce) || strings.Contains(page, "__TOKEN__") ||
		!strings.Contains(page, "window.routeRequest") || !strings.Contains(page, `id="quit"`) {
		t.Fatal("public HTML exposed a secret or missed the browser bridge")
	}
	quit := false
	handler := browserHandler(host, page, func() { quit = true })
	for _, tc := range []struct {
		host, origin, token, body string
		code                      int
	}{
		{host, origin, nonce, nonce, 200},
		{"invalid.example", origin, nonce, nonce, 403},
		{host, "https://invalid.example", nonce, nonce, 403},
		{host, "null", nonce, nonce, 403},
		{host, origin, "", nonce, 403},
		{host, origin, nonce, "wrong", 400},
	} {
		body := `{"Token":"` + tc.body + `","Action":"quit"}`
		req := httptest.NewRequest("POST", "http://"+tc.host+"/request", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-RouteVPN", tc.token)
		req.Header.Set("Origin", tc.origin)
		res := httptest.NewRecorder()
		quit = false
		handler.ServeHTTP(res, req)
		if res.Code != tc.code || quit != (tc.code == 200) {
			t.Fatalf("unexpected response %d, quit=%v", res.Code, quit)
		}
	}
}

func TestLinuxProfileAndLogin(t *testing.T) {
	keyring.MockInit()
	defer keyring.MockRestore()
	if e := putSecret("test", "demo"); e != nil {
		t.Fatal(e)
	}
	if v, e := readSecret("test"); v != "demo" || e != nil {
		t.Fatal("read failed")
	}
	if deleteSecret("test") != nil {
		t.Fatal("delete failed")
	}
	if _, e := readSecret("test"); e == nil {
		t.Fatal("secret survived deletion")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if setLogin(true) != nil || !getLogin() {
		t.Fatal("autostart")
	}
	if setLogin(false) != nil || getLogin() {
		t.Fatal("disable autostart")
	}
	if _, e := desktopLine("/bin/bad\nName=bad"); e == nil {
		t.Fatal("unexpected newline")
	}
	if data, e := desktopLine("/path with spaces/100%/RouteVPN"); e != nil || !strings.Contains(data, `Exec="/path with spaces/100%%/RouteVPN"`) {
		t.Fatal("unsafe path")
	}
	path := filepath.Join(dir, "open.html")
	if err := privateFile(path, "test"); err != nil {
		t.Fatal(err)
	}
	if info, e := os.Stat(path); e != nil || info.Mode().Perm() != 0600 {
		t.Fatal("insecure file permissions")
	}
}
