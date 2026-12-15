package control

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Only the explicitly requested, ephemeral Windows job builds this test
// as RouteVPN.exe with a pinned worker. No profile, DNS or TUN is needed.
func TestWindowsService(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("ROUTEVPN_TEST_WINDOWS_SERVICE") != "yes" {
		t.Skip("requires the disposable Windows service runner")
	}
	if !windows.GetCurrentProcessToken().IsElevated() || ModuleState() != "absent" ||
		!strings.EqualFold(Sibling("RouteVPN.exe"), filepath.Join(os.Getenv("RUNNER_TEMP"), "service test", "RouteVPN.exe")) {
		t.Fatal("requires an elevated runner with no existing service")
	}
	owner, err := desktopIdentity(uint32(os.Getpid()), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := desktopIdentity(uint32(os.Getpid()), "S-1-5-18"); err == nil {
		t.Fatal("another SID passed the desktop check")
	}
	if err := owner.changeModule(false); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := owner.changeModule(true); err != nil || ModuleState() != "absent" {
			t.Errorf("remove service: %v", err)
		}
	}()
	for i := 0; i < 2; i++ {
		if err := testInstalledService(); err != nil {
			t.Fatalf("start/stop %d: %v", i+1, err)
		}
	}
	// Test the worker's own check, even if a different desktop process
	// skips the normal client-side version check.
	s, _, err := installedService()
	if err != nil || s == nil {
		t.Fatal("missing test service")
	}
	defer s.Close()
	changed := serviceOwner{owner.sid, strings.Repeat("0", 64)}
	if err := changed.changeModule(false); err != nil || ModuleState() != "update" {
		t.Fatalf("version mismatch: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if c, err := owner.connectService(ctx, s); err == nil {
		c.Close()
		t.Fatal("worker accepted an unapproved desktop build")
	}
	for deadline := time.Now().Add(6 * time.Second); ; {
		err := owner.changeModule(false)
		if err == nil {
			break
		}
		if err != inUse || time.Now().After(deadline) {
			t.Fatalf("restore service: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := testInstalledService(); err != nil {
		t.Fatal(err)
	}
}
