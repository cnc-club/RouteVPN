package tunnel

import (
	"encoding/json"
	"net/netip"
	"strings"
)

// Request is the whole privilege boundary. A profile cannot provide executable
// names, raw JSON, arbitrary listeners, log paths or shell commands.
type Request struct {
	Profile string
	Rules   []string
}
type Probe struct {
	Port     int
	Password string
}

func Build(req Request, probe Probe) ([]byte, error) {
	p, e := Parse(req.Profile)
	if e != nil {
		return nil, e
	}
	rules, e := Rules(req.Rules)
	if e != nil {
		return nil, e
	}
	var domains, cidrs []string
	for _, s := range rules {
		if ip, e := netip.ParseAddr(s); e == nil {
			cidrs = append(cidrs, netip.PrefixFrom(ip, ip.BitLen()).String())
		} else if strings.Contains(s, "/") {
			cidrs = append(cidrs, s)
		} else {
			domains = append(domains, strings.TrimPrefix(s, "*"))
		}
	}
	// Bootstrap and direct-domain lookups must not depend on the VPN.
	bootstrap := object{"tag": "outside", "type": "https", "server": "1.1.1.1"}
	protected := object{"tag": "inside", "type": "https", "server": "1.1.1.1", "detour": "vpn"}
	if p.dns != "" {
		protected["type"] = "udp"
		protected["server"] = p.dns
	}
	dns := object{"servers": []object{bootstrap, protected}, "final": "inside", "strategy": "prefer_ipv4"}
	direct := object{"type": "direct", "tag": "direct", "domain_resolver": "outside"}
	tun := object{"type": "tun", "tag": "device", "address": []string{tun4 + "/30", tun6 + "/126"}, "auto_route": true, "strict_route": true, "dns_mode": "hijack", "mtu": 1400, "stack": "mixed"}
	check := object{"type": "socks", "tag": "health", "listen": "127.0.0.1", "listen_port": probe.Port, "users": []object{{"username": "probe", "password": probe.Password}}}
	routes := []object{}
	if p.Kind == "WireGuard" {
		// A WireGuard endpoint needs IP destinations, including for the health check.
		routes = append(routes, object{"inbound": "health", "action": "resolve", "server": "inside", "strategy": "prefer_ipv4"})
	}
	routes = append(routes, object{"inbound": "health", "action": "route", "outbound": "vpn"}, object{"port": 53, "action": "hijack-dns"})
	if len(domains) > 0 {
		// Only exception names get synthetic addresses. This keeps other names on
		// the same CDN IP private and works for apps without a visible TLS hostname.
		fake := object{"type": "fakeip", "tag": "names", "inet4_range": "198.18.0.0/15", "inet6_range": "2001:2::/48"}
		dns["servers"] = []object{bootstrap, protected, fake}
		dns["rules"] = []object{
			{"inbound": "device", "domain_suffix": domains, "query_type": []string{"A", "AAAA"}, "action": "route", "server": "names", "rewrite_ttl": 1},
			{"domain_suffix": domains, "action": "route", "server": "outside"},
		}
		routes = append(routes, object{"domain_suffix": domains, "action": "route", "outbound": "direct"})
	}
	if len(cidrs) > 0 {
		routes = append(routes, object{"ip_cidr": cidrs, "action": "route", "outbound": "direct"})
	}
	routes = append(routes, object{"ip_cidr": privateRanges, "action": "route", "outbound": "direct"})
	if len(domains) > 0 {
		routes = append(routes, object{"action": "sniff", "sniffer": []string{"tls", "http", "quic"}, "timeout": "300ms"}, object{"domain_suffix": domains, "action": "route", "outbound": "direct"})
	}
	if p.v4only {
		dns["strategy"] = "ipv4_only"
		routes = append(routes, object{"ip_version": 6, "action": "reject"})
	}
	out := object{
		"log": object{"level": "warn", "timestamp": false},
		"dns": dns, "inbounds": []object{tun, check},
		"route": object{"auto_detect_interface": true, "default_domain_resolver": "outside", "final": "vpn", "rules": routes},
	}
	if p.Kind == "WireGuard" {
		out["endpoints"] = []object{p.vpn}
		out["outbounds"] = []object{direct}
	} else {
		out["outbounds"] = []object{p.vpn, direct}
	}
	return json.Marshal(out)
}
