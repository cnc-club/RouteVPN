//go:build linux && !android

package main

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"routevpn/internal/control"
	"routevpn/internal/locale"
)

//go:embed linux.js
var bridge string

// The public shell has an independent CSP nonce. Only a user who can open
// the private launcher gets the API capability. It never appears in argv,
// HTTP request URLs, the public HTML, referrers or cookies.
func browserPage(html string) string {
	script := control.Token()
	html = strings.ReplaceAll(html, nonce, script)
	html = strings.Replace(html, "default-src 'none';", "default-src 'none'; connect-src 'self';", 1)
	html = strings.Replace(html, "const token='"+script+"';", locale.Current.UI(bridge), 1)
	html = strings.Replace(html, "</header>", locale.Current.UI(`<button class="link" id="quit" title="[[i18n:Отключить VPN и выйти из RouteVPN:i18n]]">[[i18n:Выйти:i18n]]</button></header>`), 1)
	return html
}

func browserHandler(host, page string, quit func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		if r.Host != host || r.URL.RawQuery != "" {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			h.Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, page)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/request" ||
			r.Header.Get("Origin") != "http://"+host || r.Header.Get("Content-Type") != "application/json" ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-RouteVPN")), []byte(nonce)) != 1 {
			http.Error(w, "Forbidden", 403)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		var req request
		if err != nil || json.Unmarshal(body, &req) != nil || req.Token != nonce {
			http.Error(w, "Bad request", 400)
			return
		}
		h.Set("Content-Type", "application/json")
		if req.Action == "quit" {
			_, _ = io.WriteString(w, `{"ok":true}`)
			quit()
			return
		}
		_, _ = io.WriteString(w, dispatch(string(body)))
	})
}

func runWindow(html string) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		alert("Не удалось открыть локальный интерфейс RouteVPN.")
		return
	}
	defer listener.Close()
	host := listener.Addr().String()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	server := &http.Server{Handler: browserHandler(host, browserPage(html), stop),
		ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	// Keep the session key in the fragment, which browsers don't send to the server.
	launch := `<!doctype html><meta charset="utf-8"><meta name="referrer" content="no-referrer"><title>RouteVPN</title><script>location.replace("http://` + host + "/#" + nonce + `")</script>`
	if privateFile(entry(), launch) != nil {
		alert(saveError.Error())
		return
	}
	defer os.Remove(entry())
	go func() { _ = server.Serve(listener); stop() }()
	openPage()
	<-ctx.Done()
	wait, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = server.Shutdown(wait)
}
