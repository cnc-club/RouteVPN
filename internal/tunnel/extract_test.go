package tunnel

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestExtractRules(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"  Перейти на https://WWW.Example.COM:8443/a?to=other.test#top. Потом example.com/test! ", []string{"www.example.com", "example.com"}},
		{"[Сайт](https://slicer.3dlam.com:443/x?q=one.example) — 3dlam.com; SLICER.3DLAM.COM.", []string{"slicer.3dlam.com", "3dlam.com"}},
		{"<a href=\"https://пример.рф/путь\">сайт</a> \nПример.рф, *.Example.ORG | **example.org**", []string{"xn--e1afmkfd.xn--p1ai", "*.example.org", "example.org"}},
		{"192.0.2.15:22 192.0.2.16/24 [2001:db8::1]:443 2001:db8::2/64 2001:db8::", []string{"192.0.2.15", "192.0.2.0/24", "2001:db8::1", "2001:db8::/64", "2001:db8::"}},
		{"https://example.net/?ref=(other.test)&x=yes https://safe.test/a;file.js https://safe.test:8080/path", []string{"example.net", "safe.test"}},
		{"письмо user@example.org https://user:password@invalid.test/ vless://example.org@private.test:443 #заголовок https://good.test/a.png", []string{"good.test"}},
		{"https://sub.example.com/path?redirect=https://unlisted.test https://another.test/link#foreign.org", []string{"sub.example.com", "another.test"}},
		{"example.org/test?next=https://unlisted.test https://a.test/p,https://b.test/x;https://c.test/", []string{"example.org", "a.test", "b.test", "c.test"}},
		{"ssh://git.example.org:2022,ssh://git@other.example.org:2200/team/project.git?url=ignored.test ssh://u:p@bad.test", []string{"git.example.org", "other.example.org"}},
		{"  \n ", []string{}},
	} {
		actual, err := ExtractRules(tc.input)
		if err != nil || !slices.Equal(actual, tc.want) {
			t.Errorf("got %q %v, want %q", actual, err, tc.want)
		}
		again, err := Rules(actual)
		if err != nil || !slices.Equal(again, actual) {
			t.Errorf("cannot store result %q", actual)
		}
	}
	for _, bad := range []string{"ни одного адреса", "bad..test", "0.0.0.0/0", "::/0", "192.0.2.1/99", "a@b.test", "http://u:p@bad.test", strings.Repeat("a", 512*1024+1)} {
		if _, err := ExtractRules(bad); err == nil {
			t.Error("invalid text accepted")
		}
	}
	var text strings.Builder
	for i := 0; i < 2001; i++ {
		fmt.Fprintf(&text, "host%d.example\n", i)
	}
	if _, err := ExtractRules(text.String()); err == nil {
		t.Fatal("missing exception limit")
	}
}
