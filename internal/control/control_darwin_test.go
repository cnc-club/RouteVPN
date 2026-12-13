package control

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppleScriptSyntax(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check.scpt")
	src := script("/Applications/Name's App.app/Contents/MacOS/route-agent", "/Applications/Name's App.app/Contents/MacOS/sing-box", "/private/tmp/routevpn-test/session")
	c := exec.Command("/usr/bin/osacompile", "-o", path, "-")
	c.Stdin = strings.NewReader(src)
	if out, e := c.CombinedOutput(); e != nil {
		t.Fatalf("%v %s", e, out)
	}
}
