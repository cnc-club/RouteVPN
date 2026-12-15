package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"

	"routevpn/internal/tunnel"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProbeResults(t *testing.T) {
	failed := errors.New("private host identifier")
	cert := &tls.CertificateVerificationError{Err: failed}
	for _, tt := range []struct {
		want    string
		replies []any
	}{
		{"online", []any{204}},
		{"online", []any{failed, 204}},
		{"online", []any{302, 204}},
		{"offline-http", []any{302, 200}},
		{"offline-local", []any{&net.OpError{Op: "proxyconnect", Err: failed}}},
		{"offline-cert", []any{cert, failed}},
		{"offline-names", []any{failed, failed, 204}},
		{"offline-timeout", []any{context.DeadlineExceeded, failed, failed}},
		{"offline-closed", []any{failed, failed, failed}},
	} {
		t.Run(tt.want, func(t *testing.T) {
			client := probeClient(tunnel.Probe{Port: 4444, Password: "test-only"})
			proxy := client.Transport.(*http.Transport).Proxy
			calls := 0
			client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
				if calls >= len(tt.replies) {
					t.Fatal("unexpected request")
				}
				target := []string{"cp.cloudflare.com", "www.gstatic.com", "1.1.1.1"}[calls]
				url, err := proxy(r)
				if err != nil || url.Scheme != "socks5" || url.Host != "127.0.0.1:4444" || url.User.String() != "probe:test-only" {
					t.Fatal("probe must always use private SOCKS listener")
				}
				if r.URL.Scheme != "https" || r.URL.Host != target || (calls == 2) != (r.Method == http.MethodHead) {
					t.Fatal("unexpected probe target")
				}
				s := tt.replies[calls]
				calls++
				if err, ok := s.(error); ok {
					return nil, err
				}
				return &http.Response{StatusCode: s.(int), Body: io.NopCloser(strings.NewReader("")), Header: http.Header{"Location": []string{"https://unexpected.test/"}}}, nil
			})
			if got := checkVPN(context.Background(), client); got != tt.want || calls != len(tt.replies) {
				t.Fatalf("got %s after %d requests", got, calls)
			}
		})
	}
}

func TestCoreSignals(t *testing.T) {
	var signals coreSignals
	signals.Write([]byte("using outbound/direct[direct]: dial tcp test\nusing outbound/vless[vpn]: unrelated"))
	if signals.explain("offline-timeout") != "offline-timeout" {
		t.Fatal("mistook a direct error for an upstream failure")
	}
	signals.Write([]byte("open connection to test using outbound/vless[vpn]: dial tcp 192.0.2.1:443: connectex: failed"))
	if signals.explain("offline-closed") != "offline-server" || signals.explain("offline-closed") != "offline-closed" {
		t.Fatal("lost or stale VLESS dial error")
	}
	signals.Write([]byte("WARN IPv4 forwarding is enabled on private-adapter"))
	signals.Write([]byte("ERROR private-server: reality verification failed"))
	if signals.explain("offline-closed") != "offline-reality" || signals.explain("offline-timeout") != "offline-forwarding" {
		t.Fatal("wrong signal or stale handshake failure")
	}
	for _, s := range []string{"online", "offline-names", "offline-cert", "offline-http", "offline-local"} {
		if signals.explain(s) != s {
			t.Fatal("overrode a definitive probe result")
		}
	}
}

func TestProbeTLSStages(t *testing.T) {
	for _, tt := range []struct {
		complete bool
		want     string
	}{{false, "offline-handshake"}, {true, "offline-response"}} {
		client := &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
			trace := httptrace.ContextClientTrace(r.Context())
			trace.TLSHandshakeStart()
			if tt.complete {
				trace.TLSHandshakeDone(tls.ConnectionState{}, nil)
			}
			return nil, context.DeadlineExceeded
		})}
		if got := checkVPN(context.Background(), client); got != tt.want {
			t.Fatalf("got %s, want %s", got, tt.want)
		}
	}
}
