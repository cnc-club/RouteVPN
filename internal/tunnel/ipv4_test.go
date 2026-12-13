package tunnel

import (
	"encoding/json"
	"strings"
	"testing"
)

func testConfig(t *testing.T, profile string, dual bool) object {
	t.Helper()
	b, err := Build(Request{Profile: profile, Rules: []string{"example.org", "2001:db8::/32"}, AllowIPv6: dual}, Probe{39232, "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	var config object
	if err = json.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func TestIPv4ByDefault(t *testing.T) {
	c := testConfig(t, Link, false)
	dns := c["dns"].(object)
	first := dns["rules"].([]any)[0].(object)
	if dns["strategy"] != "ipv4_only" || first["query_type"] != "AAAA" || first["action"] != "predefined" || first["rcode"] != "NOERROR" {
		t.Fatalf("AAAA may still resolve: %v", first)
	}
	addresses := c["inbounds"].([]any)[0].(object)["address"].([]any)
	if len(addresses) != 2 || addresses[1] != tun6+"/126" {
		t.Error("IPv6 must be captured even when blocked")
	}
	blocked := false
	for _, v := range c["route"].(object)["rules"].([]any) {
		r := v.(object)
		if r["ip_version"] == float64(6) && r["action"] == "reject" && r["no_drop"] == true {
			blocked = true
		}
		if !blocked && (r["outbound"] == "direct" || r["action"] == "sniff") {
			t.Fatal("late IPv6 reject")
		}
	}
	if !blocked {
		t.Fatal("no IPv6 reject")
	}
	if !strings.Contains(Inspect("2001:db8::1", []string{"2001:db8::1"}, false, false), "отключён") {
		t.Error("IPv6 exception reported as active")
	}
}

func TestDualStackOptIn(t *testing.T) {
	c := testConfig(t, Link, true)
	if c["dns"].(object)["strategy"] != "prefer_ipv4" {
		t.Fatal("expected dual-stack")
	}
	for _, v := range c["route"].(object)["rules"].([]any) {
		r := v.(object)
		if r["ip_version"] == float64(6) && r["action"] == "reject" {
			t.Fatal("blocked dual stack")
		}
	}
	p := strings.Replace(Link, "203.0.113.5", "[2001:db8::1]", 1)
	if _, err := Build(Request{Profile: p}, Probe{}); err == nil || !strings.Contains(err.Error(), "Только IPv4") {
		t.Fatal("IPv6-only endpoint must be explained")
	}
	testConfig(t, p, true)
}

func TestWireGuardDNSFamily(t *testing.T) {
	wg := strings.NewReplacer("10.24.3.1/32", "10.24.3.1/32, fd00::2/128", "0.0.0.0/0", "0.0.0.0/0, ::/0", "DNS = 10.0.0.53", "DNS = 2001:db8::53, 10.0.0.53").Replace(WG)
	for _, tc := range []struct {
		profile string
		dual    bool
		server  string
	}{
		{wg, false, "10.0.0.53"}, {wg, true, "2001:db8::53"},
		{strings.Replace(wg, ", 10.0.0.53", "", 1), false, "1.1.1.1"},
	} {
		server := testConfig(t, tc.profile, tc.dual)["dns"].(object)["servers"].([]any)[1].(object)
		if server["server"] != tc.server || server["detour"] != "vpn" {
			t.Errorf("wrong protected resolver: %v", server)
		}
	}
}
