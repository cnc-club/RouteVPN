//go:build linux && !android

package tunnel

import (
	"net"
	"net/netip"
	"strings"
)

// Linux sing-box tracks the default interface and its policy routing table.
func routeSource(netip.Addr) uplink { return uplink{} }

// Connecting a UDP socket asks the kernel to select a source address.
// No probes or DNS requests are sent, and iproute2 is not required.
func via(ip netip.Addr) string {
	conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 443)))
	if err != nil {
		return ""
	}
	defer conn.Close()
	local := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
	interfaces, _ := net.Interfaces()
	for _, dev := range interfaces {
		if dev.Flags&net.FlagUp == 0 {
			continue
		}
		addresses, _ := dev.Addrs()
		for _, addr := range addresses {
			if prefix, err := netip.ParsePrefix(addr.String()); err == nil && prefix.Addr().Unmap() == local {
				return dev.Name
			}
		}
	}
	return ""
}

func OtherTunnel() bool {
	if interfaceName() != "" {
		return true
	}
	for _, target := range []string{"1.1.1.1", "149.112.112.112"} {
		name := via(netip.MustParseAddr(target))
		for _, prefix := range []string{"tun", "tap", "wg", "ppp", "tailscale", "proton"} {
			if strings.HasPrefix(name, prefix) {
				return true
			}
		}
	}
	return false
}
