package tunnel

import (
	"slices"
	"testing"
)

func TestDNSDomains(t *testing.T) {
	live, err := NewLiveRules(t.TempDir(), []string{
		"ssh://git.example.org:2022", "192.0.2.0/24", "*.Example.org", "example.org",
		"2001:db8::1", "otherexample.org", "*.пример.рф", "192.0.2.9", "dev.foo.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"example.org", "otherexample.org", "xn--e1afmkfd.xn--p1ai", "dev.foo.test"}
	if got := live.DNSDomains(); !slices.Equal(got, want) {
		t.Fatalf("resolver suffixes %v, expected %v", got, want)
	}
	if err := live.Update([]string{"invalid..domain"}); err == nil || !slices.Equal(live.DNSDomains(), want) {
		t.Fatal("failed update changed DNS")
	}
	if err := live.Update([]string{"git.example.org:2022"}); err != nil || !slices.Equal(live.DNSDomains(), []string{"git.example.org"}) {
		t.Fatal("updated resolver still matches parent")
	}
	if err := live.Update([]string{"192.0.2.1"}); err != nil || len(live.DNSDomains()) != 0 {
		t.Fatal("IP-only rules must leave system DNS untouched")
	}
}
