package tunnel

import (
	"errors"
	"html"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// ExtractRules is for user-pasted text only. The worker and saved settings
// still go through Rules, which rejects any unrecognised entry.
func ExtractRules(text string) ([]string, error) {
	if len(text) > 512*1024 {
		return nil, errors.New("Список больше 512 КБ.")
	}
	if strings.TrimSpace(text) == "" {
		return []string{}, nil
	}
	text = html.UnescapeString(text)
	text = nextURL.ReplaceAllString(text, " $1")
	// Drop URL tails before splitting on list punctuation. Commas and
	// parentheses can be part of query strings or filenames.
	text = urlTail.ReplaceAllString(text, "$1 ")
	// Keep bracketed IPv6 with a port together. Square brackets around
	// markdown labels are just separators.
	text = bracketIP.ReplaceAllString(text, " $1 ")
	parts := strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.In(r, unicode.Cf) ||
			strings.ContainsRune(",;|()[]{}<>«»“”„‘’\"'`•", r)
	})
	out := make([]string, 0)
	seen := make(map[string]bool)
	total := 0
	for _, part := range parts {
		v := extractHost(part)
		if v == "" || seen[v] {
			continue
		}
		total += len(v) + 1
		if len(out) >= 2000 || total > 512*1024 {
			return nil, errors.New("В списке допускается до 2 000 адресов и до 512 КБ.")
		}
		out = append(out, v)
		seen[v] = true
	}
	if len(out) == 0 {
		return nil, errors.New("В тексте нет доменов, IP или подсетей.")
	}
	return out, nil
}

var nextURL = regexp.MustCompile(`(?i)[,;|](https?://|ftp://|ssh://)`)
var urlTail = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://[^\s/?#<>"'«»()]+)[/?#][^\s<>"'«»]*`)
var bracketIP = regexp.MustCompile(`\[([0-9A-Fa-f.]*:[0-9A-Fa-f:.]+)\](?::[0-9]+)?`)

func extractHost(token string) string {
	s := strings.ToLower(strings.Trim(token, "!…。，、—–"))
	s = strings.TrimRight(s, ":.!?^*")
	if strings.HasPrefix(s, "**") {
		s = strings.TrimPrefix(s, "**")
	}
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "href=") {
		s = strings.TrimPrefix(s, "href=")
	}
	// Consume an entire URL as a single candidate, never scanning its
	// path, query or fragment for additional bypass domains.
	authority := false
	if scheme, tail, ok := strings.Cut(s, "://"); ok && !strings.ContainsAny(scheme, "/?#") {
		if scheme == "ssh" {
			return rule(s)
		}
		if scheme != "http" && scheme != "https" && scheme != "ftp" {
			return ""
		}
		s = tail
		authority = true
	} else if strings.HasPrefix(s, "//") {
		s = s[2:]
		authority = true
	}
	if !authority {
		if ip, err := netip.ParseAddr(token); err == nil && ip.Zone() == "" {
			return rule(token)
		}
		if host, _, ok := strings.Cut(s, "/"); ok {
			if _, err := netip.ParseAddr(host); err == nil {
				if _, err := netip.ParsePrefix(s); err == nil {
					return rule(s)
				}
				tail := s[len(host)+1:]
				if tail != "" && strings.Trim(tail, "0123456789") == "" {
					return ""
				}
			}
		}
	}
	if pos := strings.IndexAny(s, "/?#"); pos != -1 {
		s = s[:pos]
	}
	if strings.ContainsAny(s, "@=\\%") {
		return ""
	}
	if strings.Count(s, ":") == 1 {
		host, port, _ := strings.Cut(s, ":")
		if port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil || n == 0 {
				return ""
			}
		}
		s = host
	}
	s = strings.TrimSuffix(s, ".")
	if len(s) > 1024 || s == "" {
		return ""
	}
	return rule(s)
}
