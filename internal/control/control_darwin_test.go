package control

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWorkerDefinition(t *testing.T) {
	s := service{501, strings.Repeat("a", 40)}
	plist := s.plist()
	if !strings.Contains(plist, "<integer>501</integer>") || !strings.Contains(plist, "<integer>384</integer>") || strings.Contains(plist, "/Users/") || strings.Contains(plist, "RunAtLoad") {
		t.Fatal("wrong permissions or launch conditions")
	}
	c := exec.Command("/usr/bin/plutil", "-lint", "-")
	c.Stdin = strings.NewReader(plist)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, invalid := range []service{{0, s.hash}, {-1, s.hash}, {501, "x"}, {501, strings.Repeat("x", 40)}} {
		if invalid.script("a", "b", false) != "" {
			t.Error("invalid service")
		}
	}
}

func TestAppleScriptSyntax(t *testing.T) {
	s := service{501, strings.Repeat("a", 40)}
	for _, remove := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "check.scpt")
		src := s.script("/Applications/Name's App.app/Contents/MacOS/route-agent", "/Applications/Name's App.app/Contents/MacOS/sing-box", remove)
		c := exec.Command("/usr/bin/osacompile", "-o", path, "-")
		c.Stdin = strings.NewReader(src)
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, out)
		}
	}
}

func TestPeerIdentity(t *testing.T) {
	s := service{os.Getuid(), signingHash(-1)}
	if !s.valid() {
		t.Fatal("no process code signature")
	}
	tmp, err := os.MkdirTemp("/private/tmp", "routevpn-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(tmp)
	path := filepath.Join(tmp, "socket")
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	peer, err := l.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if !s.allowed(peer) {
		t.Fatal("valid process denied")
	}
	wrongUser, wrongCode := s, s
	wrongUser.uid++
	wrongCode.hash = strings.Repeat("0", 40)
	if wrongUser.allowed(peer) || wrongCode.allowed(peer) {
		t.Fatal("did not enforce both identity checks")
	}
}

// Optional integration test. Use a disposable, unprivileged job in the
// current GUI session. No privileged installation, profile or network routes.
func TestLaunchActivation(t *testing.T) {
	s := service{os.Getuid(), signingHash(-1)}
	if os.Getenv("ROUTEVPN_TEST_WORKER") == "yes" {
		c, err := s.accept()
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		return
	}
	if os.Getenv("ROUTEVPN_TEST_LAUNCHD") != "yes" {
		t.Skip("launchd test disabled")
	}
	dir, err := os.MkdirTemp("/private/tmp", "routevpn-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	worker := filepath.Join(dir, "worker")
	if err := exec.Command("/bin/cp", exe, worker).Run(); err != nil {
		t.Fatal(err)
	}
	label := "local.routevpn.test." + Token()[:12]
	socket := filepath.Join(dir, "session")
	plist := strings.NewReplacer(s.dir()+"/route-agent", worker, s.socket(), socket, s.label(), label,
		fmt.Sprintf("%d:%s", s.uid, s.hash), "-test.run=^TestLaunchActivation$",
		"<key>Sockets</key>", "<key>EnvironmentVariables</key><dict><key>ROUTEVPN_TEST_WORKER</key><string>yes</string></dict><key>Sockets</key>").Replace(s.plist())
	path := filepath.Join(dir, label+".plist")
	if err := os.WriteFile(path, []byte(plist), 0600); err != nil {
		t.Fatal(err)
	}
	domain := fmt.Sprintf("gui/%d", s.uid)
	if out, err := exec.Command("/bin/launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	defer func() {
		if out, err := exec.Command("/bin/launchctl", "bootout", domain+"/"+label).CombinedOutput(); err != nil {
			t.Errorf("%v %s", err, out)
		}
	}()
	for i := 0; i < 2; i++ {
		c, err := net.DialTimeout("unix", socket, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(7 * time.Second))
		var b [1]byte
		_, err = io.ReadFull(c, b[:])
		c.Close()
		if err != nil || b[0] != readyByte {
			t.Fatalf("activation %d: %v", i+1, err)
		}
	}
}
