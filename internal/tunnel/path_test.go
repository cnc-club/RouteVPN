package tunnel

import (
	"net/netip"
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	r := []string{"example.net", "*.example.org", "192.0.2.0/24"}
	for domain, expected := range map[string]string{"example.net": "example.net", "mail.example.net": "example.net", "badexample.net": "", "example.org": "", "m.example.org": "*.example.org", "example.net.test": ""} {
		if m := matchingDomain(domain, r); m != expected {
			t.Fatal(domain, m)
		}
	}
	if matchingIP(netip.MustParseAddr("192.0.2.105"), r) != "192.0.2.0/24" {
		t.Fatal("missing CIDR match")
	}
	if !strings.Contains(Inspect("https://example.net/path", r, false, false), "напрямую") {
		t.Fatal("missing direct domain")
	}
	if !strings.Contains(Inspect("192.0.2.11", r, false, false), "напрямую") {
		t.Fatal("missing subnet match")
	}
	if strings.Contains(Inspect("notexample.net", r, false, false), "напрямую") {
		t.Fatal("unrelated domain")
	}
}
