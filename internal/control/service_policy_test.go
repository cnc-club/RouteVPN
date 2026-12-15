package control

import (
	"strings"
	"testing"
)

func TestServiceOwner(t *testing.T) {
	o := serviceOwner{"S-1-5-21-111-222-333-1001", strings.Repeat("ab", 32)}
	if got, ok := parseOwner(o.argument()); !ok || got != o {
		t.Fatalf("owner round trip = %v, %v", got, ok)
	}
	upgrade := serviceOwner{o.sid, strings.Repeat("d", 64)}
	other := serviceOwner{"S-1-12-1-1-2-3-4294967295", o.desktop}
	if o.name() != upgrade.name() || o.name() == other.name() || !strings.HasPrefix(o.name(), "RouteVPN-") {
		t.Fatal("one stable service name per user required")
	}
	if _, ok := parseOwner(other.argument()); !ok {
		t.Fatal("rejected a valid cloud SID")
	}
	for _, sid := range []string{"", "S-1-5", "S-1-5-", "S-1-5--1", "S-1-5-01", "S-1-5-4294967296",
		"S-1-5-12/A", "S-1-5-2:aa", "S-1-5" + strings.Repeat("-1", 16), "S-1-5-21)(A;;GA;;;WD"} {
		if _, ok := parseOwner(serviceOwner{sid, o.desktop}.argument()); ok {
			t.Errorf("accepted malformed SID %q", sid)
		}
	}
	for _, arg := range []string{"", o.sid + ":" + o.desktop, o.argument() + " --extra", o.argument()[:len(o.argument())-1],
		workerFlag + o.sid + ":" + strings.ToUpper(o.desktop), workerFlag + o.sid + ":" + strings.Repeat("g", 64)} {
		if _, ok := parseOwner(arg); ok {
			t.Errorf("accepted malformed command %q", arg)
		}
	}
}

func TestServiceInputs(t *testing.T) {
	o := serviceOwner{"S-1-5-21-1-2-3-1001", strings.Repeat("b", 64)}
	n := Token()
	if !o.validStart([]string{strings.ToUpper(o.name()), n}) {
		t.Fatal("expected service name and one random nonce")
	}
	for _, args := range [][]string{nil, {o.name()}, {o.name(), ""}, {"Other", n}, {o.name(), n, "-c"},
		{o.name(), n[1:]}, {o.name(), "vless://example"}, {o.name(), n[:46] + ".."}, {o.name(), strings.Repeat("A", 48)}} {
		if o.validStart(args) {
			t.Error("unexpected start arguments accepted")
		}
	}
	dir := o.name() + "-" + n[:24]
	if !o.validDir(dir) {
		t.Fatal("rejected private directory")
	}
	for _, name := range []string{"", o.name(), dir + "0", dir[:len(dir)-1], "../" + dir, dir + "\\..", "Other-" + n[:24]} {
		if o.validDir(name) {
			t.Errorf("accepted directory %q", name)
		}
	}
}
