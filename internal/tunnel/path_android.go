package tunnel

import "net/netip"

// The Android VPN service owns the TUN and exempts its own package.
func routeSource(netip.Addr) uplink { return uplink{} }
func via(netip.Addr) string         { return "" }
