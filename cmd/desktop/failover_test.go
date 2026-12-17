package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"routevpn/internal/tunnel"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a := new(App)
	a.load(filepath.Join(t.TempDir(), "settings.json"))
	for _, name := range []string{"a", "b", "c"} {
		a.Profiles = append(a.Profiles, Profile{ID: strings.Repeat(name, 48), Name: name, Kind: "VLESS"})
	}
	a.Selected = a.Profiles[1].ID
	return a
}

func TestActiveSwitch(t *testing.T) {
	a := testApp(t)
	if got := a.activeProfiles(); len(got) != 3 || got[0].Name != "b" || got[2].Name != "a" {
		t.Fatal("legacy order")
	}
	for _, p := range a.Profiles {
		if err := a.action(request{Action: "select", Value: p.ID}); err != nil {
			t.Fatal(err)
		}
		if err := a.action(request{Action: "active", ID: p.ID, Value: "no"}); err != nil {
			t.Fatal(err)
		}
	}
	var b App
	b.load(a.file)
	if len(b.activeProfiles()) != 0 || b.connect() == nil || b.session != nil {
		t.Fatal("started without candidates")
	}
	if err := b.action(request{Action: "active", ID: b.Selected, Value: "yes"}); err != nil || len(b.activeProfiles()) != 1 {
		t.Fatal("cannot enable")
	}
	if err := b.action(request{Action: "active", ID: b.Profiles[1].ID, Value: "no"}); err == nil {
		t.Fatal("accepted stale selection")
	}
}

func TestTwoRoundsWithOneAuthorization(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replies   []string
		want      string
		selection string
	}{
		{"exhausted", []string{"next-offline", "next-invalid", "next-failed", "next-offline"}, "caca", "b"},
		{"first", []string{"online"}, "c", "c"},
		{"second profile", []string{"next-offline", "online"}, "ca", "a"},
		{"second round", []string{"next-failed", "next-conflict", "online"}, "cac", "c"},
		{"permission error", []string{"damaged"}, "c", "b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			if err := a.action(request{Action: "active", ID: a.Selected, Value: "no"}); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := &session{cancel: cancel}
			a.session = s
			ui, agent := net.Pipe()
			defer ui.Close()
			defer agent.Close()
			_ = agent.SetDeadline(time.Now().Add(5 * time.Second))
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer agent.Close()
				decoder := json.NewDecoder(agent)
				for i, reply := range tc.replies {
					var req tunnel.Request
					if err := decoder.Decode(&req); err != nil || req.Next != (i > 0) || req.Update || req.Profile == "" {
						t.Errorf("unexpected request %d: %v", i, err)
						return
					}
					fmt.Fprintln(agent, "starting")
					fmt.Fprintln(agent, reply)
				}
			}()
			var tried []string
			opens := 0
			result := a.runProfiles(ctx, s, a.activeProfiles(), func(id string) (string, error) {
				tried = append(tried, id[:1])
				return "vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:443?security=tls&sni=example.com", nil
			}, func(context.Context) (net.Conn, error) { opens++; return ui, nil })
			<-done
			if opens != 1 || strings.Join(tried, "") != tc.want || strings.HasPrefix(result, exhausted) != (tc.name == "exhausted") {
				t.Fatalf("opens=%d, tried=%v, result=%q", opens, tried, result)
			}
			var saved App
			saved.load(a.file)
			if saved.Selected != strings.Repeat(tc.selection, 48) || !saved.Profiles[1].Disabled {
				t.Fatal("wrong saved profile")
			}
			if slices.Contains(tc.replies, "online") && (a.Status != "online" || a.Attempt != "") {
				t.Fatal("didn't accept winner")
			}
		})
	}
}

func TestCancellationDuringProfileCheck(t *testing.T) {
	a := testApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &session{cancel: cancel}
	a.session = s
	ui, agent := net.Pipe()
	defer ui.Close()
	defer agent.Close()
	_ = agent.SetDeadline(time.Now().Add(5 * time.Second))
	finished := make(chan string, 1)
	calls := 0
	go func() {
		finished <- a.runProfiles(ctx, s, a.activeProfiles(), func(id string) (string, error) {
			calls++
			return "vless://00112233-4455-4677-8899-aabbccddeeff@127.0.0.1:443?security=tls&sni=example.com", nil
		}, func(context.Context) (net.Conn, error) { return ui, nil })
	}()
	decoder := json.NewDecoder(agent)
	var first tunnel.Request
	if err := decoder.Decode(&first); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { a.Lock(); a.disconnect(); a.Unlock(); close(stopped) }()
	var stop map[string]any
	if err := decoder.Decode(&stop); err != nil || len(stop) != 0 {
		t.Fatal("missing stop")
	}
	<-stopped
	fmt.Fprintln(agent, "next-offline")
	agent.Close()
	<-finished
	if calls != 1 || ctx.Err() == nil {
		t.Fatal("another attempt started after stop")
	}
}
