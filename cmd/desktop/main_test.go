package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"routevpn/internal/tunnel"
)

func TestWindowBuildLabel(t *testing.T) {
	page := windowHTML("2.4.1", "07.03.2026")
	header, _, ok := strings.Cut(page, "</header>")
	if !ok || !strings.Contains(header, "RouteVPN") || !strings.Contains(header, "<b>2.4.1</b><span>07.03.2026</span>") {
		t.Fatal("missing version or build date next to the app name")
	}
	if strings.Contains(page, "__TOKEN__") || strings.Contains(page, "__APP_VERSION__") ||
		strings.Contains(page, "__BUILD_DATE__") || !strings.Contains(page, "const token='"+nonce+"'") {
		t.Fatal("incomplete desktop HTML substitution")
	}
	if strings.Contains(windowHTML("<test>", "<date>"), "<test>") {
		t.Fatal("build label was rendered as markup")
	}
}

func TestRulesWithoutReconnect(t *testing.T) {
	client, worker := net.Pipe()
	defer client.Close()
	defer worker.Close()
	var a App
	a.load(filepath.Join(t.TempDir(), "settings.json"))
	a.session = &session{conn: client}
	a.Status = "online"
	a.Since = 123
	updates := make(chan tunnel.Request, 3)
	go func() {
		decoder := json.NewDecoder(worker)
		for {
			var req tunnel.Request
			if decoder.Decode(&req) != nil {
				return
			}
			updates <- req
		}
	}()
	if err := a.action(request{Action: "ipv4", Value: "no"}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"first.example", "next.example", "final.example"} {
		if err := a.action(request{Action: "rules", Rules: []string{v}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"first.example", "final.example"} {
		if !a.UpdatingRules {
			t.Fatal("no update pending")
		}
		r := <-updates
		if r.Profile != "" || !r.Update || r.AllowIPv6 || !slices.Equal(r.Rules, []string{want}) {
			t.Fatal("unexpected live update")
		}
		a.rulesResult(true)
	}
	if a.Since != 123 || a.Status != "online" || a.UpdatingRules || !a.Pending || !slices.Equal(a.session.rules, a.Rules) {
		t.Fatal("restarted session or lost pending IP mode")
	}
}

func TestRefreshKeepsConnection(t *testing.T) {
	client, worker := net.Pipe()
	defer client.Close()
	defer worker.Close()
	a := new(App)
	if a.action(request{Action: "refresh"}) == nil {
		t.Fatal("refresh while disconnected")
	}
	s := &session{conn: client, rules: []string{"one.example"}}
	a.Status, a.Since, a.session = "online", 123, s
	a.AllowIPv6, a.Pending = true, true
	received := make(chan tunnel.Request, 1)
	go func() {
		var req tunnel.Request
		if json.NewDecoder(worker).Decode(&req) == nil {
			received <- req
		}
		close(received)
	}()
	if err := a.action(request{Action: "refresh"}); err != nil {
		t.Fatal(err)
	}
	got := <-received
	if !got.Refresh || got.Profile != "" || got.Update || got.Next || got.AllowIPv6 || len(got.Rules) != 0 {
		t.Fatal("refresh should carry no configuration")
	}
	if !a.Refreshing || a.session != s || a.Since != 123 || s.allowIPv6 || !a.Pending || a.Status != "online" || a.action(request{Action: "refresh"}) == nil {
		t.Fatal("changed running profile, address family or started twice")
	}
}

func TestEditProfile(t *testing.T) {
	var a App
	file := filepath.Join(t.TempDir(), "settings.json")
	a.load(file)
	id := strings.Repeat("d", 48)
	a.Settings = Settings{Selected: id, Auto: true, Rules: []string{"one.example"}, Profiles: []Profile{{ID: id, Name: "A", Kind: "VLESS", Server: "example.net"}}}
	a.session = &session{}
	if err := a.action(request{Action: "edit", ID: id, Name: " B "}); err != nil {
		t.Fatal(err)
	}
	if a.Selected != id || a.Profiles[0].Name != "B" || !a.Auto || len(a.Rules) != 1 {
		t.Fatal("rename changed other settings")
	}
	if err := a.action(request{Action: "edit", ID: id, Name: "C", Value: "private"}); err != busy {
		t.Fatal("accepted replacement during session")
	}
	a.session = nil
	if err := a.action(request{Action: "edit", ID: id, Value: "private"}); err == nil {
		t.Fatal("accepted invalid key")
	}
	if err := a.action(request{Action: "edit", ID: "wrong", Name: "C"}); err == nil {
		t.Fatal("accepted stale selection")
	}
	var saved App
	saved.load(file)
	if saved.Selected != id || saved.Profiles[0].Name != "B" {
		t.Fatal("invalid edit changed saved profile")
	}
}

func TestModuleChangesWhileBusy(t *testing.T) {
	for _, action := range []string{"installModule", "removeModule"} {
		a := &App{session: &session{}}
		if err := a.action(request{Action: action}); err == nil {
			t.Fatal("service change accepted during a VPN session")
		}
		a.session = nil
		a.Monitoring = true
		if err := a.action(request{Action: action}); err == nil {
			t.Fatal("service change accepted during a profile check")
		}
	}
}

func TestPersistence(t *testing.T) {
	var app App
	file := filepath.Join(t.TempDir(), "settings.json")
	app.load(file)
	if e := app.action(request{Action: "rules", Rules: []string{"site.ru", "https://site.ru/", "*.example.com", "192.0.2.4"}}); e != nil {
		t.Fatal(e)
	}
	if len(app.Rules) != 3 {
		t.Fatal(app.Rules)
	}
	if e := app.action(request{Action: "rules", Rules: []string{"0.0.0.0/0"}}); e == nil {
		t.Fatal("invalid rule accepted")
	}
	var after App
	after.load(file)
	if len(after.Rules) != 3 {
		t.Fatal("saved values changed")
	}
	os.WriteFile(file, []byte("{broken"), 0600)
	var broken App
	broken.load(file)
	if !broken.blocked || broken.save(Settings{}) == nil {
		t.Fatal("overwrote corrupt settings")
	}
}

func TestTextEditor(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	var a App
	a.load(file)
	if err := a.action(request{Action: "rules", Rules: []string{"old.example", "site.ru"}}); err != nil {
		t.Fatal(err)
	}
	a.session = &session{rules: slices.Clone(a.Rules)}
	original, _ := os.ReadFile(file)
	err := a.action(request{Action: "rules", Rules: []string{"site.ru", "", "site.ru", "bad..name"}})
	var bad *tunnel.RuleError
	if !errors.As(err, &bad) || bad.Line != 4 {
		t.Fatal("wrong line", err)
	}
	after, _ := os.ReadFile(file)
	if !slices.Equal(original, after) || a.Pending || !slices.Equal(a.Rules, a.session.rules) {
		t.Fatal("invalid text changed settings")
	}
	if err := a.action(request{Action: "rules", Rules: []string{"\ufeffExample.org\r", "*.Example.net", "", "192.0.2.4, 203.0.113.1/24", "example.org "}}); err != nil {
		t.Fatal(err)
	}
	var saved App
	saved.load(file)
	if !a.Pending || !slices.Equal(saved.Rules, []string{"example.org", "*.example.net", "192.0.2.4", "203.0.113.0/24"}) {
		t.Fatal(saved.Rules)
	}
	if !slices.Equal(a.session.rules, []string{"old.example", "site.ru"}) {
		t.Fatal("running rules changed before apply")
	}
	if err := a.action(request{Action: "rules", Rules: []string{"", "   "}}); err != nil || len(a.Rules) != 0 {
		t.Fatal("failed to clear rules")
	}
	if err := a.action(request{Action: "ssh", Value: "example.org", Port: 22}); err != nil || a.Monitoring || a.Report == "" {
		t.Fatal("SSH check without active tunnel")
	}
}

func TestNoCommandsWithoutToken(t *testing.T) {
	if dispatch("{\"Action\":\"state\",\"Token\":\"wrong\"}") != "{}" {
		t.Fatal("unguarded action")
	}
}

func TestPastePreviewDoesNotApplyRoutes(t *testing.T) {
	before := slices.Clone(app.Rules)
	b, _ := json.Marshal(request{Token: nonce, Action: "extractRules", Value: "[Сайт](https://site.example:8443/docs) SITE.EXAMPLE"})
	var r reply
	if err := json.Unmarshal([]byte(dispatch(string(b))), &r); err != nil || r.Error != "" ||
		!slices.Equal(r.Extracted, []string{"site.example"}) || !slices.Equal(before, app.Rules) {
		t.Fatal("paste must return a clean preview without editing the saved list")
	}
}

func TestConnectionStatus(t *testing.T) {
	var a App
	for code := range probeMessages {
		if !a.connectionStatus(code) || a.Status != "offline" || !strings.HasPrefix(a.Message, "VPN-") || a.Since != 0 {
			t.Fatal("missing connection diagnostic", code)
		}
		if !a.connectionStatus("online") || a.Since == 0 || a.Message != "" {
			t.Fatal("stale diagnostic after recovery")
		}
	}
	if a.connectionStatus("offline-secret raw output") || a.Status != "online" || a.Message != "" {
		t.Fatal("accepted an unknown diagnostic")
	}
}

func TestOfflineProfileCheck(t *testing.T) {
	var a App
	a.ProfileTest = true
	a.Profiles = []Profile{{ID: "test", Kind: "VLESS"}}
	a.Selected = "test"
	a.session = &session{}
	if a.action(request{Action: "testProfile"}) == nil || a.Monitoring {
		t.Fatal("must not test with the tunnel up")
	}
	a.session = nil
	a.Profiles[0].Kind = "WireGuard"
	if a.action(request{Action: "testProfile"}) == nil {
		t.Fatal("attempted VLESS test on a WireGuard profile")
	}
	if !strings.HasPrefix(profileReport("online"), "VLESS-OK") ||
		!strings.Contains(profileReport("offline-timeout"), "VPN-02") ||
		strings.Contains(profileReport("private output"), "private") {
		t.Fatal("unexpected offline diagnostic")
	}
}

func TestIPv4Settings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(file, []byte(`{"Auto":true,"Rules":["example.net"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var a App
	a.load(file)
	if a.AllowIPv6 || !a.Auto || a.blocked {
		t.Fatal("wrong migration")
	}
	a.session = &session{rules: a.Rules}
	if err := a.action(request{Action: "ipv4", Value: "no"}); err != nil {
		t.Fatal(err)
	}
	var after App
	after.load(file)
	if !a.Pending || !after.AllowIPv6 || !after.Auto || after.Rules[0] != "example.net" {
		t.Fatal("dual stack not saved")
	}
	if err := a.action(request{Action: "ipv4", Value: "yes"}); err != nil || a.Pending || a.AllowIPv6 {
		t.Fatal("IPv4 setting not restored")
	}
}
