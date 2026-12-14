package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestMontereyLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "LaunchAgents", loginLabel+".plist")
	if agentLogin(path, "", -1) != 0 || agentLogin(path, "", 0) != 0 {
		t.Fatal("missing job should be disabled")
	}
	for _, bundle := range []string{"/Users/test/Мои & ваши <VPN>/RouteVPN.app", "/Applications/RouteVPN.app"} {
		if agentLogin(path, bundle, 1) != 1 || agentLogin(path, "", -1) != 1 {
			t.Fatal("enable or move login item")
		}
		data, err := exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", path).Output()
		if err != nil {
			t.Fatal(err)
		}
		var job struct {
			Label, LimitLoadToSessionType string
			ProgramArguments              []string
			RunAtLoad, KeepAlive          bool
		}
		if json.Unmarshal(data, &job) != nil || !slices.Equal(job.ProgramArguments, []string{"/usr/bin/open", bundle}) ||
			job.Label != loginLabel || job.LimitLoadToSessionType != "Aqua" || !job.RunAtLoad || job.KeepAlive {
			t.Fatalf("unexpected login job %s", data)
		}
	}
	if agentLogin(path, "", 0) != 0 || agentLogin(path, "", -1) != 0 {
		t.Fatal("disable login item")
	}
	if err := os.WriteFile(path, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	if agentLogin(path, "", 0) != -1 || agentLogin(path, "/Applications/RouteVPN.app", 1) != -1 {
		t.Fatal("unexpected file should not be removed or overwritten")
	}
}
