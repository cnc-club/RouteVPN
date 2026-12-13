package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPersistence(t *testing.T) {
	var app App
	file := filepath.Join(t.TempDir(), "settings.json")
	app.load(file)
	r := reply{}
	if e := app.action(request{Action: "rules", Rules: []string{"site.ru", "https://site.ru/", "*.example.com", "192.0.2.4"}}, &r); e != nil {
		t.Fatal(e)
	}
	if len(app.Rules) != 3 {
		t.Fatal(app.Rules)
	}
	if e := app.action(request{Action: "rules", Rules: []string{"0.0.0.0/0"}}, &r); e == nil {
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

func TestNoCommandsWithoutToken(t *testing.T) {
	if dispatch("{\"Action\":\"state\",\"Token\":\"wrong\"}") != "{}" {
		t.Fatal("unguarded action")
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
	if err := a.action(request{Action: "ipv4", Value: "no"}, &reply{}); err != nil {
		t.Fatal(err)
	}
	var after App
	after.load(file)
	if !a.Pending || !after.AllowIPv6 || !after.Auto || after.Rules[0] != "example.net" {
		t.Fatal("dual stack not saved")
	}
	if err := a.action(request{Action: "ipv4", Value: "yes"}, &reply{}); err != nil || a.Pending || a.AllowIPv6 {
		t.Fatal("IPv4 setting not restored")
	}
}
