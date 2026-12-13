package tunnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
	"unicode"
)

func rule(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		u, e := url.Parse(s)
		if e != nil || u.User != nil {
			return ""
		}
		s = u.Hostname()
	}
	if ip, e := netip.ParseAddr(s); e == nil && ip.Zone() == "" {
		return ip.Unmap().String()
	}
	if p, e := netip.ParsePrefix(s); e == nil {
		if p.Bits() == 0 || p.Addr().Is4In6() {
			return ""
		}
		if p.IsSingleIP() {
			return p.Addr().String()
		}
		return p.Masked().String()
	}
	wildcard := strings.HasPrefix(s, "*.")
	s = strings.TrimPrefix(s, "*.")
	d := hostname(s)
	if d == "" || (!wildcard && !strings.Contains(d, ".")) {
		return ""
	}
	if _, e := netip.ParseAddr(d); e == nil {
		return ""
	}
	if wildcard {
		return "*." + d
	}
	return d
}

func Rules(lines []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, line := range lines {
		for _, s := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
			v := rule(s)
			if v == "" {
				return nil, fmt.Errorf("Проверьте адрес № %d. Введите домен, IP или подсеть с префиксом больше нуля.", len(out)+1)
			}
			if !seen[v] {
				out = append(out, v)
				seen[v] = true
			}
			if len(out) > 2000 {
				return nil, errors.New("Допускается до 2 000 исключений.")
			}
		}
	}
	return out, nil
}

// Only decode the fields necessary for an explicitly requested import.
func Bypass(data []byte) ([]string, error) {
	var cfg struct {
		RoutingMode string
		Domains     []struct {
			Enabled, IsWildcard bool
			Domain              string
		}
		Services []struct {
			Enabled           bool
			Domains, IPRanges []string
		}
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.RoutingMode != "bypass" {
		return nil, errors.New("Нужен файл настроек VPN Bypass в обычном режиме исключений.")
	}
	var values []string
	for _, d := range cfg.Domains {
		if !d.Enabled {
			continue
		}
		s := d.Domain
		if d.IsWildcard && !strings.HasPrefix(s, "*.") {
			s = "*." + strings.TrimPrefix(s, ".")
		}
		values = append(values, s)
	}
	for _, service := range cfg.Services {
		if service.Enabled {
			values = append(values, service.Domains...)
			values = append(values, service.IPRanges...)
		}
	}
	return Rules(values)
}
