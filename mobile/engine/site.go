package engine

import (
	"context"
	"net"
	"net/http"
	"time"

	"github.com/sagernet/sing-box/adapter"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"routevpn/internal/tunnel"
)

// The app itself is outside the OS VPN. Use the engine's protected resolver
// and outbound explicitly, even for a site in the user's direct rules.
func (e *Engine) CheckSite() bool {
	transport := e.siteTransport()
	if transport == nil {
		return false
	}
	return tunnel.CheckSite(e.device.ctx, transport)
}

func (e *Engine) siteTransport() *http.Transport {
	e.mu.Lock()
	if e.instance == nil {
		e.mu.Unlock()
		return nil
	}
	outbound, ok := e.instance.Outbound().Outbound("vpn")
	e.mu.Unlock()
	if !ok || e.dns == nil || e.inside == nil {
		return nil
	}
	ctx := e.device.ctx
	return &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(dialCtx context.Context, network, address string) (net.Conn, error) {
			// net/http may detach dialCtx from the request's deadline.
			dialCtx, cancel := context.WithTimeout(dialCtx, 10*time.Second)
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			dest := M.ParseSocksaddr(address)
			ips, err := e.dns.Lookup(dialCtx, dest.Fqdn, adapter.DNSQueryOptions{Transport: e.inside})
			if err != nil {
				return nil, err
			}
			return N.DialSerial(dialCtx, outbound, network, dest, ips)
		},
	}
}
