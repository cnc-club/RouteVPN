package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"routevpn/internal/tunnel"
)

// Consume the core's output without keeping log lines, profile data or
// addresses. Only these two known diagnostic flags may cross into the UI.
type coreSignals struct {
	forwarding atomic.Bool
	reality    atomic.Bool
}

func (s *coreSignals) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("IPv4 forwarding is enabled on ")) {
		s.forwarding.Store(true)
	}
	if bytes.Contains(p, []byte("reality verification failed")) {
		s.reality.Store(true)
	}
	return len(p), nil
}

func (s *coreSignals) explain(result string) string {
	reality := s.reality.Swap(false)
	if result == "offline-timeout" || result == "offline-closed" {
		if reality {
			return "offline-reality"
		}
		if s.forwarding.Load() {
			return "offline-forwarding"
		}
	}
	return result
}

func probeClient(probe tunnel.Probe) *http.Client {
	// Never use the system proxy or the user's direct rules for these tests.
	proxy := &url.URL{Scheme: "socks5", Host: fmt.Sprintf("127.0.0.1:%d", probe.Port), User: url.UserPassword("probe", probe.Password)}
	return &http.Client{
		Transport:     &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func probeHTTP(ctx context.Context, client *http.Client, method, target string, timeout time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return 0, err
	}
	response, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	return response.StatusCode, nil
}

func checkVPN(ctx context.Context, client *http.Client) string {
	var unexpected, cert, timeout bool
	for _, test := range []struct {
		url     string
		timeout time.Duration
	}{
		{"https://cp.cloudflare.com/generate_204", 9 * time.Second},
		// Give a slow connection a full chance to outlast the core's 15s dial timeout.
		{"https://www.gstatic.com/generate_204", 18 * time.Second},
	} {
		code, err := probeHTTP(ctx, client, http.MethodGet, test.url, test.timeout)
		if err == nil {
			if code == http.StatusNoContent {
				return "online"
			}
			unexpected = true
			continue
		}
		if ctx.Err() != nil {
			return "offline"
		}
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "proxyconnect" {
			return "offline-local"
		}
		var verify *tls.CertificateVerificationError
		cert = cert || errors.As(err, &verify)
		var netErr net.Error
		timeout = timeout || errors.As(err, &netErr) && netErr.Timeout()
	}
	if unexpected {
		return "offline-http"
	}
	if cert {
		return "offline-cert"
	}
	// Diagnostic only. An IP response alone cannot prove that DNS works,
	// and must never switch the UI to "connected".
	if _, err := probeHTTP(ctx, client, http.MethodHead, "https://1.1.1.1/", 5*time.Second); err == nil {
		return "offline-names"
	}
	if timeout {
		return "offline-timeout"
	}
	return "offline-closed"
}
