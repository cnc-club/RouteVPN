package tunnel

import (
	"context"
	"io"
	"net/http"
	"time"
)

// CheckSite takes a VPN-only transport. Never fall back to the host network,
// accept a portal redirect, or treat a partial response as a working tunnel.
func CheckSite(parent context.Context, transport http.RoundTripper) bool {
	if transport == nil || parent.Err() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	client := &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://example.org/", nil)
	if err != nil {
		return false
	}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false
	}
	const limit = 256 << 10
	n, err := io.Copy(io.Discard, io.LimitReader(response.Body, limit+1))
	return err == nil && n > 0 && n <= limit && ctx.Err() == nil
}
