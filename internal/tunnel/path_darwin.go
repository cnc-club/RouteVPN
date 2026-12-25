package tunnel

import (
	"context"
	"net/netip"
	"os/exec"
	"strings"
	"time"
)

// macOS keeps the core's automatic route tracking.
func routeSource(netip.Addr) uplink { return uplink{} }

// DeviceDNS returns only the DNS peer of our own active TUN. Never install
// a system resolver pointing at this address on a physical LAN.
func DeviceDNS() string {
	peer := netip.MustParseAddr(tun4).Next()
	if iface := interfaceName(); strings.HasPrefix(iface, "utun") && via(peer) == iface {
		return peer.String()
	}
	return ""
}

func via(ip netip.Addr) string {
	family := "-inet"
	if ip.Is6() {
		family = "-inet6"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	output, e := exec.CommandContext(ctx, "/sbin/route", "-n", "get", family, ip.String()).Output()
	if e != nil {
		return ""
	}
	for _, s := range strings.Split(string(output), "\n") {
		k, v, _ := strings.Cut(s, ":")
		if strings.TrimSpace(k) == "interface" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
func OtherTunnel() bool {
	for _, ip := range []string{"1.1.1.1", "149.112.112.112"} {
		v := via(netip.MustParseAddr(ip))
		if strings.HasPrefix(v, "utun") || strings.HasPrefix(v, "ppp") || strings.HasPrefix(v, "tun") {
			return true
		}
	}
	return false
}
