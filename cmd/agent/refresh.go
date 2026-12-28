package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"routevpn/internal/tunnel"
)

// The endpoint and token are generated in the worker. Only these two fixed
// operations are used. Do not inherit proxies or follow HTTP redirects.
func desktopResolver(api tunnel.Probe, dual bool) (tunnel.RouteResolver, func()) {
	client := &http.Client{
		Transport:     &http.Transport{MaxIdleConnsPerHost: 8, IdleConnTimeout: 15 * time.Second},
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	call := func(ctx context.Context, method, path string, target any) error {
		req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+strconv.Itoa(api.Port)+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+api.Password)
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if target == nil && res.StatusCode == http.StatusNoContent {
			return nil
		}
		if target == nil || res.StatusCode != http.StatusOK {
			return errors.New("DNS operation failed")
		}
		return json.NewDecoder(io.LimitReader(res.Body, 256<<10)).Decode(target)
	}
	query := func(ctx context.Context, name, qtype string, t int) bool {
		var answer struct {
			Status int
			Answer []struct{ Type int }
		}
		if call(ctx, http.MethodGet, "/dns/query?name="+url.QueryEscape(name)+"&type="+qtype, &answer) != nil || answer.Status != 0 {
			return false
		}
		for _, rr := range answer.Answer {
			if rr.Type == t {
				return true
			}
		}
		return false
	}
	return tunnel.RouteResolver{
		// Never reset the fake-IP mapping: existing clients may retain it.
		Flush: func(ctx context.Context) error { return call(ctx, http.MethodPost, "/cache/dns/flush", nil) },
		Lookup: func(ctx context.Context, name string) bool {
			a := query(ctx, name, "A", 1)
			if dual {
				return query(ctx, name, "AAAA", 28) || a
			}
			return a
		},
	}, client.CloseIdleConnections
}
