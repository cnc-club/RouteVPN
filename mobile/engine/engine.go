// Package engine runs the same strict profile parser, DNS policy, and
// sing-box rules as the desktop worker on a packet-based mobile VPN API.
package engine

import (
	"context"
	"errors"
	"os"
	"runtime/debug"
	"strings"
	"sync"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"github.com/sagernet/sing/service"
	"routevpn/internal/tunnel"
)

type Config struct {
	Profile   string
	Rules     string
	AllowIPv6 bool
}

func (c Config) Validate() error {
	if len(c.Profile) > 65536 || len(c.Rules) > 512*1024 || strings.ContainsRune(c.Profile, 0) {
		return errors.New("invalid input")
	}
	p, err := tunnel.Parse(c.Profile)
	if err != nil {
		return err
	}
	if err = p.ValidateMode(c.AllowIPv6); err != nil {
		return err
	}
	_, err = tunnel.Rules([]string{c.Rules})
	return err
}

type Engine struct {
	device   *packetDevice
	instance *box.Box
	dns      adapter.DNSRouter
	inside   adapter.DNSTransport
	live     *tunnel.LiveRules
	refresh  *tunnel.Refresher
	dir      string
	mu       sync.Mutex
}

func Start(c Config, cache string) (*Engine, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	debug.SetMemoryLimit(32 << 20)
	dir, err := os.MkdirTemp(cache, "routevpn-")
	if err != nil {
		return nil, err
	}
	e := &Engine{device: newDevice(), dir: dir}
	started := false
	defer func() {
		if !started {
			e.Close()
		}
	}()
	lines := []string{c.Rules}
	e.live, err = tunnel.NewLiveRules(dir, lines)
	if err != nil {
		return nil, err
	}
	data, err := e.live.Build(tunnel.Request{Profile: c.Profile, Rules: lines, AllowIPv6: c.AllowIPv6}, tunnel.Probe{})
	if err != nil {
		return nil, err
	}
	if err = e.boot(data); err != nil {
		return nil, err
	}
	started = true
	return e, nil
}

func (e *Engine) boot(data []byte) error {
	ctx := include.Context(context.Background())
	ctx = service.ContextWith[adapter.PlatformInterface](ctx, &platform{device: e.device})
	options, err := json.UnmarshalExtendedContext[option.Options](ctx, data)
	if err != nil {
		return err
	}
	e.instance, err = box.New(box.Options{Context: ctx, Options: options})
	if err != nil {
		return err
	}
	e.dns = service.FromContext[adapter.DNSRouter](ctx)
	transports := service.FromContext[adapter.DNSTransportManager](ctx)
	if transports == nil || e.dns == nil {
		return errors.New("missing DNS service")
	}
	e.inside, _ = transports.Transport("inside")
	if e.inside == nil {
		return errors.New("missing tunnel DNS")
	}
	if err = e.instance.Start(); err != nil {
		return err
	}
	outside, ok := transports.Transport("outside")
	if !ok {
		return errors.New("missing direct DNS")
	}
	if e.live != nil {
		e.refresh = tunnel.NewRefresher(e.live, tunnel.RouteResolver{
			Flush: func(context.Context) error { e.dns.ClearCache(); return nil },
			Lookup: func(ctx context.Context, name string) bool {
				addrs, err := e.dns.Lookup(ctx, name, adapter.DNSQueryOptions{Transport: outside})
				return err == nil && len(addrs) > 0
			},
		})
	}
	return nil
}

func (e *Engine) Update(text string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.instance == nil || len(text) > 512*1024 {
		return errors.New("unavailable")
	}
	if err := e.live.Update([]string{text}); err != nil {
		return err
	}
	e.refresh.Update(e.live)
	return nil
}

// Refresh can run on a background task while packets continue to flow.
func (e *Engine) Refresh() tunnel.RefreshResult {
	e.mu.Lock()
	if e.instance == nil || e.refresh == nil {
		e.mu.Unlock()
		return tunnel.RefreshCanceled
	}
	job := e.refresh.Start()
	e.mu.Unlock()
	<-job.Done
	return job.Result
}
func (e *Engine) Input(packet []byte) { e.device.input(packet) }
func (e *Engine) Output() []byte {
	select {
	case data := <-e.device.out:
		return data
	case <-e.device.ctx.Done():
		return nil
	}
}
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.device.cancel()
	if e.refresh != nil {
		e.refresh.Close()
		e.refresh = nil
	}
	if e.instance != nil {
		_ = e.instance.Close()
		e.instance = nil
	}
	_ = os.RemoveAll(e.dir)
}
