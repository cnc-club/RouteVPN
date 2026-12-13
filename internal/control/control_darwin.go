package control

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const CoreName = "sing-box"
const CoreSHA = "6024a94629970495a6ccbb610b30ea5a68a0f6bf491143ae4003a2f2ab384c97"

func Dial(address string) (net.Conn, error) {
	if !strings.HasPrefix(address, "/private/tmp/routevpn-") || !strings.HasSuffix(address, "/session") || filepath.Clean(address) != address {
		return nil, Denied
	}
	return net.DialTimeout("unix", address, 5*time.Second)
}
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

// Run a verified copy from a private root-owned directory. The admin prompt is
// presented by macOS. No profile, password or other user input goes into it.
func script(agent, core, address string) string {
	cmd := "set -eu; umask 077; d=$(/usr/bin/mktemp -d /private/var/run/routevpn.XXXXXXXX); " +
		"trap '/bin/rm -f \"$d/route-agent\" \"$d/sing-box\"; /bin/rmdir \"$d\"' EXIT; " +
		"/bin/cat " + shellQuote(agent) + " > \"$d/route-agent\"; " +
		"/bin/cat " + shellQuote(core) + " > \"$d/sing-box\"; " +
		"cd \"$d\"; " +
		"echo '" + AgentSHA + "  route-agent' | /usr/bin/shasum -a 256 -c - >/dev/null; " +
		"echo '" + CoreSHA + "  sing-box' | /usr/bin/shasum -a 256 -c - >/dev/null; " +
		"/bin/chmod 700 route-agent sing-box; " +
		"/usr/bin/env -i PATH=/usr/bin:/bin:/usr/sbin:/sbin HOME=/var/root TMPDIR=/private/tmp ./route-agent " + shellQuote(address)
	return "with timeout of 604800 seconds\n do shell script " + strconv.Quote(cmd) + " with administrator privileges with prompt \"RouteVPN запрашивает доступ для создания временного VPN-подключения.\"\nend timeout\n"
}

func Open(ctx context.Context) (net.Conn, error) {
	agent, core := Sibling("route-agent"), Sibling(CoreName)
	if Verify(agent, AgentSHA) != nil || Verify(core, CoreSHA) != nil {
		return nil, Damaged
	}
	dir, e := os.MkdirTemp("/private/tmp", "routevpn-")
	if e != nil {
		return nil, Denied
	}
	defer os.Remove(dir)
	path := filepath.Join(dir, "session")
	l, e := net.Listen("unix", path)
	if e != nil {
		return nil, Denied
	}
	cmd := exec.Command("/usr/bin/osascript", "-")
	cmd.Stdin = strings.NewReader(script(agent, core, path))
	finished := make(chan error, 1)
	go func() { finished <- cmd.Run() }()
	return accept(ctx, l, finished, func(c net.Conn) bool {
		raw, e := c.(*net.UnixConn).SyscallConn()
		if e != nil {
			return false
		}
		ok := false
		raw.Control(func(fd uintptr) {
			user, e := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
			ok = e == nil && user.Uid == 0
		})
		return ok
	})
}
