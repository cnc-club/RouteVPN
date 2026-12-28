package tunnel

import (
	"encoding/json"
	"errors"
	"net/netip"
	"runtime"
	"strconv"
)

const fake4 = "198.18.0.0/15"
const fake6 = "2001:2::/48"

// Request is the whole privilege boundary. A profile cannot provide executable
// names, raw JSON, arbitrary listeners, log paths or shell commands.
type Request struct {
	Profile   string
	Update    bool
	Refresh   bool
	Next      bool
	Rules     []string
	AllowIPv6 bool
}
type Probe struct {
	Port     int
	Password string
}

// Keep old settings IPv4-only unless the user explicitly opts into dual stack.
func (p Profile) ValidateMode(allowIPv6 bool) error {
	if server, err := netip.ParseAddr(p.Server); err == nil && server.Is6() && !allowIPv6 {
		return errors.New("Сервер профиля указан адресом IPv6. Выберите сервер с IPv4 или выключите «Только IPv4».")
	}
	return nil
}

func Build(req Request, probe Probe) ([]byte, error) {
	return build(req, probe, runtime.GOOS == "windows")
}

func build(req Request, probe Probe, windows bool) ([]byte, error) {
	return makeConfig(req, probe, windows, routeSource)
}

// ProfileCheck runs an isolated VLESS connection over the ordinary OS
// route. It never creates a TUN or accepts bypass rules from the caller.
func ProfileCheck(profile string, allowIPv6 bool, probe Probe) ([]byte, error) {
	return makeConfig(Request{Profile: profile, AllowIPv6: allowIPv6}, probe, true, nil)
}

type uplink struct {
	name string
	addr netip.Addr
}

func (u uplink) bind(out object) {
	if u.name == "" || !u.addr.Is4() || !u.addr.IsGlobalUnicast() || u.addr.String() == tun4 {
		return
	}
	out["bind_interface"] = u.name
	out["inet4_bind_address"] = u.addr.String()
}

func makeConfig(req Request, probe Probe, windows bool, source func(netip.Addr) uplink, live ...*LiveRules) ([]byte, error) {
	p, e := Parse(req.Profile)
	if e != nil {
		return nil, e
	}
	if err := p.ValidateMode(req.AllowIPv6); err != nil {
		return nil, err
	}
	checkOnly := source == nil
	if checkOnly && p.Kind != "VLESS" {
		return nil, errors.New("Для этой проверки нужен профиль VLESS.")
	}
	v4only := !req.AllowIPv6 || p.v4only
	strategy := "prefer_ipv4"
	if v4only {
		strategy = "ipv4_only"
	}
	rules, e := Rules(req.Rules)
	if e != nil {
		return nil, e
	}
	domains, cidrs := splitRules(rules)
	dynamic := len(live) > 0 && !checkOnly
	domainRule := func(r object) object {
		if dynamic {
			r["rule_set"] = domainTag
		} else {
			r["domain_suffix"] = domains
		}
		return r
	}
	// Bootstrap and direct-domain lookups must not depend on the VPN.
	bootstrap := object{"tag": "outside", "type": "https", "server": "1.1.1.1"}
	protected := object{"tag": "inside", "type": "https", "server": "1.1.1.1", "detour": "vpn"}
	if !checkOnly && windows && p.Kind == "VLESS" && v4only {
		// Pin only the outer transport and its bootstrap resolver to the
		// route Windows chose before Wintun became the default. Avoid
		// global VPN endpoint exclusions, including on shared server IPs.
		resolver := netip.MustParseAddr("1.1.1.1")
		source(resolver).bind(bootstrap)
		endpoint, err := netip.ParseAddr(p.Server)
		if err != nil {
			// Do not resolve the profile via the system's DNS. Use the
			// pre-TUN Internet interface for the subsequent DoH result.
			endpoint = resolver
		}
		if endpoint.IsGlobalUnicast() {
			source(endpoint).bind(p.vpn)
		}
	}
	if v4only {
		p.dns = p.dns4
	}
	if p.dns != "" {
		protected["type"] = "udp"
		protected["server"] = p.dns
	}
	servers := []object{bootstrap, protected}
	backup := windows && p.dns == ""
	if backup {
		// Keep both DoH transports behind the same VPN outbound. A DNS
		// server supplied by WireGuard must never fall back to public DNS.
		servers = append(servers, object{"type": "https", "tag": "inside-backup", "server": "1.0.0.1", "detour": "vpn",
			"tls": object{"server_name": "cloudflare-dns.com"}})
	}
	if _, err := netip.ParseAddr(p.Server); windows && err != nil {
		// Resolve a named VPN endpoint before its tunnel can carry DNS.
		// Give the DoH dialer two fixed IPv4 targets without calling the OS
		// resolver, which could already point at the new TUN interface.
		const resolver = "cloudflare-dns.com"
		servers = append(servers, object{"type": "hosts", "tag": "bootstrap-addresses",
			"predefined": object{resolver: []string{"1.1.1.1", "1.0.0.1"}}})
		bootstrap["server"] = resolver
		bootstrap["domain_resolver"] = object{"server": "bootstrap-addresses", "strategy": "ipv4_only"}
		bootstrap["connect_timeout"] = "2s"
	}
	dns := object{"final": "inside", "strategy": strategy}
	direct := object{"type": "direct", "tag": "direct", "domain_resolver": "outside", "connect_timeout": "15s"}
	// Process TCP inside the core. This avoids the extra Windows firewall
	// listener used by the mixed stack and TCP reflection on macOS.
	tun := object{"type": "tun", "tag": "device", "address": []string{tun4 + "/30", tun6 + "/126"}, "auto_route": true, "strict_route": true, "dns_mode": "hijack", "mtu": 1400, "stack": "gvisor"}
	check := object{"type": "socks", "tag": "health", "listen": "127.0.0.1", "listen_port": probe.Port, "users": []object{{"username": "probe", "password": probe.Password}}}
	routes := []object{}
	if backup {
		// An explicit server would skip the failover rules below.
		routes = append(routes, object{"inbound": "health", "action": "resolve", "strategy": strategy})
	} else if p.Kind == "WireGuard" || v4only {
		// Resolve the health check inside the tunnel, using the same family as clients.
		routes = append(routes, object{"inbound": "health", "action": "resolve", "server": "inside", "strategy": strategy})
	}
	if !checkOnly {
		routes = append(routes, object{"port": 53, "inbound": "device", "action": "hijack-dns"})
	}
	// Keep both addresses on TUN. Without its IPv6 route the OS can fall back
	// to the physical interface. Reject cached or independently resolved IPv6
	// before sniffing, so TCP clients can immediately retry the IPv4 address.
	if !req.AllowIPv6 {
		routes = append(routes, object{"ip_version": 6, "action": "reject", "no_drop": true})
	}
	routes = append(routes, object{"inbound": "health", "action": "route", "outbound": "vpn"})
	healthRules := routes
	var dnsRules []object
	if v4only {
		// NOERROR with an empty answer leaves the A result intact, unlike NXDOMAIN.
		dnsRules = append(dnsRules, object{"query_type": "AAAA", "action": "predefined", "rcode": "NOERROR"})
	}
	if dynamic || len(domains) > 0 {
		// Only exception names get synthetic addresses. This keeps other names on
		// the same CDN IP private and works for apps without a visible TLS hostname.
		fake := object{"type": "fakeip", "tag": "names", "inet4_range": fake4, "inet6_range": fake6}
		servers = append(servers, fake)
		dnsRules = append(dnsRules,
			domainRule(object{"inbound": "device", "query_type": []string{"A", "AAAA"}, "action": "route", "server": "names", "rewrite_ttl": 1}),
			domainRule(object{"inbound": "device", "action": "route", "server": "outside"}),
		)
		routes = append(routes, domainRule(object{"action": "route", "outbound": "direct"}))
	}
	if dynamic {
		routes = append(routes, object{"rule_set": addressTag, "action": "route", "outbound": "direct"})
	} else if len(cidrs) > 0 {
		routes = append(routes, object{"ip_cidr": cidrs, "action": "route", "outbound": "direct"})
	}
	routes = append(routes, object{"ip_cidr": privateRanges, "action": "route", "outbound": "direct"})
	// Limit the first-payload wait for server-first SSH clients, including
	// VLESS early data. No protocol detection may select the direct outbound.
	sshPorts := []int{22, 2022, 2222}
	routes = append(routes, object{"network": "tcp", "port": sshPorts, "action": "sniff", "sniffer": []string{"ssh"}, "timeout": "10ms"})
	if dynamic || len(domains) > 0 {
		routes = append(routes,
			object{"network": "tcp", "port": sshPorts, "invert": true, "action": "sniff", "sniffer": []string{"tls", "http", "quic"}, "timeout": "300ms"},
			domainRule(object{"action": "route", "outbound": "direct"}),
		)
	}
	if p.v4only && req.AllowIPv6 {
		routes = append(routes, object{"ip_version": 6, "action": "reject", "no_drop": true})
	}
	if backup {
		// A valid negative answer is final. Only retry on a transport
		// failure or a resolver error such as SERVFAIL.
		dnsRules = append(dnsRules,
			object{"action": "evaluate", "server": "inside", "timeout": "3s"},
			object{"match_response": true, "response_rcode": "NOERROR", "action": "respond"},
			object{"match_response": true, "response_rcode": "NXDOMAIN", "action": "respond"},
			object{"action": "route", "server": "inside-backup", "timeout": "4s"},
		)
	}
	dns["servers"] = servers
	if len(dnsRules) > 0 {
		dns["rules"] = dnsRules
	}
	out := object{
		"log": object{"level": "warn", "timestamp": false},
		"dns": dns, "inbounds": []object{tun, check},
		"route": object{"auto_detect_interface": true, "default_domain_resolver": "outside", "final": "vpn", "rules": routes},
	}
	if dynamic {
		router := out["route"].(object)
		router["rule_set"] = live[0].sets()
		if api := live[0].controller; probe.Port != 0 && api.Port > 0 && len(api.Password) >= 32 {
			// Worker-only, per-process credentials. The GUI never receives
			// the key or a general-purpose request interface.
			out["experimental"] = object{"clash_api": object{
				"external_controller": "127.0.0.1:" + strconv.Itoa(api.Port),
				"secret":              api.Password,
			}}
			// Internal DNS queries have no device inbound. Populate the
			// same "outside" cache used by direct connections. Health
			// probes always retain their protected resolver, even on Windows.
			warm := object{"type": "logical", "mode": "and", "rules": []object{
				domainRule(object{}), {"inbound": []string{"health", "device"}, "invert": true},
			}, "action": "route", "server": "outside"}
			dns["rules"] = append([]object{warm}, dnsRules...)
			live[0].dual = !v4only
		}
		if probe.Port == 0 {
			// Mobile platforms supply raw packets through the OS VPN API.
			// Don't open a SOCKS listener or manage host routes here.
			tun["auto_route"], tun["strict_route"], tun["interface_name"] = false, false, "routevpn"
			router["auto_detect_interface"] = false
			var deviceRules []object
			for _, r := range routes {
				if r["inbound"] != "health" {
					deviceRules = append(deviceRules, r)
				}
			}
			router["rules"] = deviceRules
			out["inbounds"] = []object{tun}
			out["log"] = object{"disabled": true}
		}
	}
	if p.Kind == "WireGuard" {
		out["endpoints"] = []object{p.vpn}
		out["outbounds"] = []object{direct}
	} else {
		p.vpn["connect_timeout"] = "15s"
		out["outbounds"] = []object{p.vpn, direct}
	}
	if checkOnly {
		out["inbounds"] = []object{check}
		out["outbounds"] = []object{p.vpn}
		out["route"] = object{"default_domain_resolver": "outside", "final": "vpn", "rules": healthRules}
	}
	return json.Marshal(out)
}
