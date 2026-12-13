package tunnel

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

const Link = "vless://00112233-4455-4677-8899-aabbccddeeff@203.0.113.5:443?encryption=none&type=tcp&flow=xtls-rprx-vision&security=reality&fp=chrome&sni=www.example.org&pbk=NUekCu0dAh4BIw9PL_LA0c67BtG7_j0GepN91SbRQDA&sid=af20&spx=%2F#Red%20Shield"
const WG = "[Interface]\nAddress = 10.24.3.1/32\nDNS = 10.0.0.53\nPrivateKey = NvF8JQ7pNrYGfTNy+NxKM8M9G1fzFo4Kt7QLy+D3lFQ=\n[Peer]\nPublicKey = QyZfu2VQ4BKCyBChwS9HuCUM+DF2X44k6boiIY1/2Hs=\nEndpoint = 198.51.100.1:55555\nAllowedIPs = 0.0.0.0/0\nPersistentKeepalive = 25"

func TestRules(t *testing.T) {
	got, e := Rules([]string{"https://Example.com/a?b=123 Example.com,пример.рф", "*.ru 192.0.2.1/24;2001:db8::1"})
	want := []string{"example.com", "xn--e1afmkfd.xn--p1ai", "*.ru", "192.0.2.0/24", "2001:db8::1"}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", got, e)
	}
	for _, bad := range []string{"999.999.0.0", "a..com", "0.0.0.0/0", "::/0", "*.", "foo", "*", "https://user:pass@example.com", "uk/a", "evil.tld:abcd", "1.2.3.4/48"} {
		if _, e := Rules([]string{bad}); e == nil {
			t.Error("accepted", bad)
		}
	}
}
func TestInvalidProfiles(t *testing.T) {
	for i, bad := range []string{"", Link + "\n" + Link, strings.Replace(Link, "reality", "none", 1), strings.Replace(Link, "sid=af20", "sid=af2", 1), strings.Replace(Link, "443", "68001", 1), strings.Replace(Link, "pbk=", "key=", 1), WG + "\n[Peer]", WG + "\nPostUp=echo", strings.Replace(WG, "0.0.0.0/0", "10.0.0.0/8", 1), strings.Replace(WG, "PublicKey", "Public_Key", 1)} {
		if _, e := Parse(bad); e == nil {
			t.Error("accepted invalid profile", i)
		}
	}
}
func TestBypass(t *testing.T) {
	rules, e := Bypass([]byte("{\"routingMode\":\"bypass\",\"domains\":[{\"domain\":\"abc.org\",\"enabled\":true},{\"domain\":\"private.io\",\"enabled\":false}],\"services\":[{\"enabled\":true,\"ipRanges\":[\"10.0.0.0/16\"]}]}"))
	if e != nil || !reflect.DeepEqual(rules, []string{"abc.org", "10.0.0.0/16"}) {
		t.Fatal(rules, e)
	}
}
func TestCore(t *testing.T) {
	bin := os.Getenv("ROUTEVPN_CORE")
	for _, input := range []string{Link, WG, strings.Replace(WG, "198.51.100.1", "wg.example.net", 1), strings.Replace(strings.Replace(WG, "10.24.3.1/32", "10.24.3.1/32,fd00:234::1/128", 1), "0.0.0.0/0", "0.0.0.0/0, ::/0", 1), "vless://00112233-4455-4677-8899-aabbccddeeff@example.org:443?security=tls&type=ws&path=%2Fproxy"} {
		for _, rules := range [][]string{nil, {"example.org", "*.test", "192.0.2.11", "2001:db8::/48"}} {
			for _, allow := range []bool{false, true} {
				cfg, e := Build(Request{Profile: input, Rules: rules, AllowIPv6: allow}, Probe{39232, "test-only"})
				if e != nil {
					t.Fatal(e)
				}
				var c object
				if json.Unmarshal(cfg, &c) != nil || c["route"].(object)["final"] != "vpn" || c["dns"].(object)["final"] != "inside" {
					t.Fatal("wrong defaults")
				}
				if bin != "" {
					cmd := exec.Command(bin, "check", "-c", "stdin")
					cmd.Stdin = bytes.NewReader(cfg)
					if out, e := cmd.CombinedOutput(); e != nil {
						t.Fatalf("%v: %s", e, out)
					}
				}
			}
		}
	}
}
func TestLocalImportCount(t *testing.T) {
	path := os.Getenv("ROUTEVPN_TEST_BYPASS")
	if path == "" {
		t.Skip("local import disabled")
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	values, e := Bypass(b)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("active unique entries: %d", len(values))
}
