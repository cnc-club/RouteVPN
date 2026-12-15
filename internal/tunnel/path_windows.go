package tunnel

import (
	"net"
	"net/netip"
	"strings"
)

func via(ip netip.Addr) string {
	return routeSource(ip).name
}

func routeSource(ip netip.Addr) uplink {
	// Connecting a UDP socket asks Windows to select a source without sending
	// any datagram. No traffic is written to this socket.
	c, e := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 443)))
	if e != nil {
		return uplink{}
	}
	defer c.Close()
	local := c.LocalAddr().(*net.UDPAddr).IP
	devices, _ := net.Interfaces()
	for _, dev := range devices {
		addrs, _ := dev.Addrs()
		for _, a := range addrs {
			if addr, _, e := net.ParseCIDR(a.String()); e == nil && addr.Equal(local) {
				return uplink{dev.Name, c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()}
			}
		}
	}
	return uplink{}
}

func OtherTunnel() bool {
	v := strings.ToLower(via(netip.MustParseAddr("1.1.1.1")))
	return strings.Contains(v, "vpn") || strings.Contains(v, "wireguard") || strings.Contains(v, "wintun")
}
