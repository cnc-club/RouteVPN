package tunnel

import (
	"bytes"
	"encoding/json"
	"net/netip"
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
func TestCore(t *testing.T) {
	t.Run("macOS", func(t *testing.T) { testCore(t, false) })
	t.Run("Windows", func(t *testing.T) { testCore(t, true) })
}

func TestIsolatedProfileConfiguration(t *testing.T) {
	if _, err := ProfileCheck(WG, false, Probe{}); err == nil {
		t.Fatal("accepted a non-VLESS profile")
	}
	for _, dual := range []bool{false, true} {
		cfg, err := ProfileCheck(strings.Replace(Link, "203.0.113.5", "vpn.example.org", 1), dual, Probe{39232, "test-only"})
		if err != nil {
			t.Fatal(err)
		}
		var c object
		if err := json.Unmarshal(cfg, &c); err != nil {
			t.Fatal(err)
		}
		ins, outs := c["inbounds"].([]any), c["outbounds"].([]any)
		if len(ins) != 1 || ins[0].(object)["listen"] != "127.0.0.1" || len(ins[0].(object)["users"].([]any)) != 1 ||
			len(outs) != 1 || outs[0].(object)["type"] != "vless" || c["route"].(object)["final"] != "vpn" ||
			bytes.Contains(cfg, []byte("bind_interface")) || bytes.Contains(cfg, []byte("auto_route")) {
			t.Fatal("unsafe diagnostic path")
		}
		if bin := os.Getenv("ROUTEVPN_CORE"); bin != "" {
			cmd := exec.Command(bin, "check", "-c", "stdin")
			cmd.Stdin = bytes.NewReader(cfg)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
	}
}

func TestWindowsVLESSUplink(t *testing.T) {
	for _, tt := range []struct {
		name, server, iface    string
		windows, dual, missing bool
	}{
		{"routed server", "203.0.113.5", "Ethernet", true, false, false},
		{"named server", "vpn.example.org", "Wi-Fi", true, false, false},
		{"test peer", "127.0.0.1", "", true, false, false},
		{"route unavailable", "203.0.113.5", "", true, false, true},
		{"dual stack", "vpn.example.org", "", true, true, false},
		{"macOS", "203.0.113.5", "", false, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := Request{Profile: strings.Replace(Link, "203.0.113.5", tt.server, 1), AllowIPv6: tt.dual}
			cfg, err := makeConfig(req, Probe{39232, "test-only"}, tt.windows, func(ip netip.Addr) uplink {
				if tt.missing {
					return uplink{}
				}
				if ip.String() == "203.0.113.5" {
					return uplink{"Ethernet", netip.MustParseAddr("10.0.0.21")}
				}
				return uplink{"Wi-Fi", netip.MustParseAddr("192.168.1.17")}
			})
			if err != nil {
				t.Fatal(err)
			}
			var c object
			if err := json.Unmarshal(cfg, &c); err != nil {
				t.Fatal(err)
			}
			vpn := c["outbounds"].([]any)[0].(object)
			iface, _ := vpn["bind_interface"].(string)
			ip, _ := vpn["inet4_bind_address"].(string)
			if iface != tt.iface || ip != (map[string]string{"Ethernet": "10.0.0.21", "Wi-Fi": "192.168.1.17"})[tt.iface] {
				t.Fatalf("unexpected outer binding %q %q", iface, ip)
			}
			dns := c["dns"].(object)["servers"].([]any)
			if tt.iface != "" && dns[0].(object)["bind_interface"] != "Wi-Fi" {
				t.Fatal("wrong DNS bootstrap route")
			}
			if dns[1].(object)["detour"] != "vpn" || dns[1].(object)["bind_interface"] != nil ||
				c["route"].(object)["final"] != "vpn" || c["inbounds"].([]any)[0].(object)["route_exclude_address"] != nil {
				t.Fatal("physical uplink must not bypass VPN protection")
			}
			if bin := os.Getenv("ROUTEVPN_CORE"); bin != "" {
				cmd := exec.Command(bin, "check", "-c", "stdin")
				cmd.Stdin = bytes.NewReader(cfg)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
			}
		})
	}
}

func testCore(t *testing.T, windows bool) {
	bin := os.Getenv("ROUTEVPN_CORE")
	for _, input := range []string{Link, WG, strings.Replace(WG, "198.51.100.1", "wg.example.net", 1), strings.Replace(strings.Replace(WG, "10.24.3.1/32", "10.24.3.1/32,fd00:234::1/128", 1), "0.0.0.0/0", "0.0.0.0/0, ::/0", 1), "vless://00112233-4455-4677-8899-aabbccddeeff@example.org:443?security=tls&type=ws&path=%2Fproxy"} {
		for _, rules := range [][]string{nil, {"example.org", "*.test", "192.0.2.11", "2001:db8::/48"}} {
			for _, allow := range []bool{false, true} {
				cfg, e := build(Request{Profile: input, Rules: rules, AllowIPv6: allow}, Probe{39232, "test-only"}, windows)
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
