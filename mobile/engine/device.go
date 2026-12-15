package engine

import (
	"context"
	"github.com/sagernet/gvisor/pkg/buffer"
	"github.com/sagernet/gvisor/pkg/tcpip/header"
	"github.com/sagernet/gvisor/pkg/tcpip/link/channel"
	"github.com/sagernet/gvisor/pkg/tcpip/stack"
	tun "github.com/sagernet/sing-tun"
	"io"
)

// A packet queue works with Android VpnService and Apple's public
// NEPacketTunnelFlow without looking up private descriptors.
type packetDevice struct {
	ctx    context.Context
	cancel context.CancelFunc
	link   *channel.Endpoint
	out    chan []byte
}

var _ tun.GVisorTun = (*packetDevice)(nil)

func newDevice() *packetDevice {
	ctx, cancel := context.WithCancel(context.Background())
	return &packetDevice{ctx, cancel, channel.New(128, 1400, ""), make(chan []byte, 128)}
}
func (d *packetDevice) Name() (string, error)                { return "routevpn", nil }
func (d *packetDevice) Close() error                         { d.cancel(); return nil }
func (d *packetDevice) Start() error                         { return nil }
func (d *packetDevice) UpdateRouteOptions(tun.Options) error { return nil }
func (d *packetDevice) Read([]byte) (int, error)             { return 0, io.ErrClosedPipe }
func (d *packetDevice) Write(b []byte) (int, error) {
	select {
	case d.out <- append([]byte(nil), b...):
		return len(b), nil
	case <-d.ctx.Done():
		return 0, io.ErrClosedPipe
	}
}
func (d *packetDevice) WritePacket(p *stack.PacketBuffer) (int, error) {
	v := p.ToView()
	defer v.Release()
	return d.Write(v.AsSlice())
}
func (d *packetDevice) NewEndpoint() (stack.LinkEndpoint, stack.NICOptions, error) {
	go func() {
		for {
			p := d.link.ReadContext(d.ctx)
			if p == nil {
				return
			}
			_, err := d.WritePacket(p)
			p.DecRef()
			if err != nil {
				return
			}
		}
	}()
	return d.link, stack.NICOptions{}, nil
}
func (d *packetDevice) input(b []byte) {
	if len(b) < 20 || len(b) > 65535 || d.ctx.Err() != nil {
		return
	}
	protocol := header.IPv4ProtocolNumber
	switch b[0] >> 4 {
	case 4:
	case 6:
		if len(b) < 40 {
			return
		}
		protocol = header.IPv6ProtocolNumber
	default:
		return
	}
	p := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), b...))})
	d.link.InjectInbound(protocol, p)
	p.DecRef()
}
