package tunnel

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type siteTransport func(*http.Request) (*http.Response, error)

func (f siteTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestCheckSite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"complete", 200, "hello", true},
		{"empty", 200, "", false},
		{"redirect", 302, "portal", false},
		{"http error", 503, "no", false},
		{"oversized", 200, strings.Repeat("x", 256*1024+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := siteTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				deadline, ok := req.Context().Deadline()
				if !ok || time.Until(deadline) > 10*time.Second || req.Method != "GET" || req.URL.String() != "https://example.org/" {
					t.Fatal("unexpected request or deadline")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{"Location": {"https://other.example"}}}, nil
			})
			if got := CheckSite(context.Background(), transport); got != tc.want || calls != 1 {
				t.Fatalf("result %v, calls %d", got, calls)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if CheckSite(ctx, nil) || CheckSite(ctx, siteTransport(func(r *http.Request) (*http.Response, error) {
		cancel()
		<-r.Context().Done()
		return nil, r.Context().Err()
	})) {
		t.Fatal("unavailable transport or canceled request succeeded")
	}
}
