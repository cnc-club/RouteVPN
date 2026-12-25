package tunnel

import (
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
	} else if strings.HasPrefix(s, "ssh://") || strings.Count(s, ":") == 1 || strings.HasPrefix(s, "[") {
		s, _ = sshTarget(s, 22)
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

// RuleError identifies the line in the original text, before blank lines
// and duplicates are removed. Never echo a possibly sensitive pasted value.
type RuleError struct {
	Line    int
	Problem string
}

func (e *RuleError) Error() string {
	return fmt.Sprintf("Строка %d. %s", e.Line, e.Problem)
}

func Rules(lines []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for i, line := range lines {
		line = strings.TrimPrefix(line, "\ufeff")
		for _, s := range strings.FieldsFunc(line, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
			v := rule(s)
			if v == "" {
				return nil, &RuleError{i + 1, "Укажите домен, IP или подсеть с ненулевым префиксом."}
			}
			if !seen[v] {
				out = append(out, v)
				seen[v] = true
			}
			if len(out) > 2000 {
				return nil, &RuleError{i + 1, "Допускается до 2 000 исключений."}
			}
		}
	}
	return out, nil
}
