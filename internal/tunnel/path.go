package tunnel

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const tun4 = "172.29.231.1"
const tun6 = "fd87:24da:973b::1"

var privateRanges = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10"}

func interfaceName() string {
	devices, _ := net.Interfaces()
	for _, dev := range devices {
		if dev.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := dev.Addrs()
		for _, a := range addrs {
			if ip, _, err := net.ParseCIDR(a.String()); err == nil && ip.String() == tun4 {
				return dev.Name
			}
		}
	}
	return ""
}

func SampleRoutes() bool {
	iface := interfaceName()
	if iface == "" {
		return false
	}
	for _, addr := range []string{"1.1.1.1", "93.184.216.34", "142.250.185.37", "208.67.222.222", "2606:4700:4700::1111"} {
		if via(netip.MustParseAddr(addr)) != iface {
			return false
		}
	}
	return true
}

func matchingDomain(host string, rules []string) string {
	for _, r := range rules {
		if strings.Contains(r, "/") {
			continue
		}
		d := strings.TrimPrefix(r, "*.")
		if (d == r && host == d) || strings.HasSuffix(host, "."+d) {
			return r
		}
	}
	return ""
}
func matchingIP(ip netip.Addr, rules []string) string {
	for _, s := range rules {
		if a, e := netip.ParseAddr(s); e == nil && a == ip {
			return s
		}
		if p, e := netip.ParsePrefix(s); e == nil && p.Contains(ip) {
			return s
		}
	}
	return ""
}

// Inspect the OS decision for a new connection. Don't send HTTP probes to
// user-supplied destinations or reveal any addresses in the report.
func Inspect(input string, rules []string, live, allowIPv6 bool) string {
	host := rule(input)
	if host == "" || strings.ContainsAny(host, "*/") {
		return "Введите один домен, ссылку на сайт или IP."
	}
	ips := []netip.Addr{}
	if ip, e := netip.ParseAddr(host); e == nil {
		if ip.Is6() && !allowIPv6 {
			return "IPv6 → отключён в RouteVPN. Включён режим «Только IPv4»."
		}
		if m := matchingIP(ip, rules); m != "" {
			return fmt.Sprintf("%s → напрямую по правилу «%s».", host, m)
		}
		ips = append(ips, ip)
	} else if m := matchingDomain(host, rules); m != "" {
		return fmt.Sprintf("%s → напрямую по правилу «%s».", host, m)
	}
	if !live {
		return host + " → совпадения с правилом по имени нет. Включите RouteVPN, чтобы проверить маршруты для IP."
	}
	iface := interfaceName()
	if iface == "" {
		return "Интерфейс RouteVPN не найден. Защита не подтверждена."
	}
	if len(ips) == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var e error
		ips, e = net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if e != nil || len(ips) == 0 {
			return "Не удалось получить адреса сайта. Проверьте имя и DNS."
		}
	}
	var lines []string
	for _, ip := range ips {
		ip = ip.Unmap()
		family := "IPv4"
		if ip.Is6() {
			family = "IPv6"
		}
		result := ""
		if ip.Is6() && !allowIPv6 {
			result = "отключён в RouteVPN"
		} else if m := matchingIP(ip, rules); m != "" {
			result = "напрямую по правилу «" + m + "»"
		} else if matchingIP(ip, privateRanges) != "" || ip.IsLoopback() {
			result = "локальная сеть"
		} else if device := via(ip); device == "" {
			result = "маршрут не найден"
		} else if device != iface {
			result = "в обход RouteVPN через " + device
		} else {
			result = "через RouteVPN"
		}
		line := family + " → " + result
		if !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	return host + "\n" + strings.Join(lines, "\n")
}
