package control

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"routevpn/internal/locale"
)

const CoreName = "sing-box"

// The build embeds the SHA-256 of the signed universal core in both executables.
var CoreSHA string

const helpers = "/Library/PrivilegedHelperTools"
const daemons = "/Library/LaunchDaemons"
const readyByte = 1

var serviceError = errors.New("Сетевой модуль недоступен. Проверьте разрешение на работу в фоне в настройках macOS и повторите подключение.")

type service struct {
	uid  int
	hash string
}

func VerifyCore(file string) error { return Verify(file, CoreSHA) }

func (s service) valid() bool {
	_, err := hex.DecodeString(s.hash)
	return s.uid > 0 && s.uid < 1<<31 && err == nil && len(s.hash) == 40
}

func (s service) label() string  { return "local.routevpn.worker." + strconv.Itoa(s.uid) }
func (s service) dir() string    { return helpers + "/" + s.label() }
func (s service) path() string   { return daemons + "/" + s.label() + ".plist" }
func (s service) socket() string { return s.dir() + "/session" }

// Only launchd may start the installed worker. Both the socket permissions
// and the worker restrict access to the user who set it up. The worker also
// checks the exact code signature of the desktop build on every connection.
func (s service) plist() string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array>
<string>%s/route-agent</string><string>%d:%s</string>
</array>
<key>Sockets</key><dict><key>Session</key><dict>
<key>SockPathName</key><string>%s</string>
<key>SockPathOwner</key><integer>%d</integer>
<key>SockPathMode</key><integer>384</integer>
<key>SockType</key><string>stream</string>
</dict></dict>
<key>ThrottleInterval</key><integer>1</integer>
<key>ExitTimeOut</key><integer>8</integer>
</dict></plist>
`, s.label(), s.dir(), s.uid, s.hash, s.socket(), s.uid)
}

func Dial(address string) (net.Conn, error) {
	owner, hash, found := strings.Cut(address, ":")
	uid, err := strconv.Atoi(owner)
	s := service{uid, hash}
	if !found || err != nil || !s.valid() || os.Geteuid() != 0 || Sibling("route-agent") != s.dir()+"/route-agent" {
		return nil, Denied
	}
	return s.accept()
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

func protectedPath(path string, kind os.FileMode) bool {
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode().Type() != kind || fi.Mode().Perm()&0022 != 0 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}

func (s service) installed() bool {
	if !protectedPath(helpers, os.ModeDir) || !protectedPath(s.dir(), os.ModeDir) ||
		!protectedPath(daemons, os.ModeDir) || !protectedPath(s.path(), 0) ||
		!protectedPath(s.dir()+"/route-agent", 0) || !protectedPath(s.dir()+"/sing-box", 0) {
		return false
	}
	p, err := os.ReadFile(s.path())
	return err == nil && string(p) == s.plist() && Verify(s.dir()+"/route-agent", AgentSHA) == nil &&
		VerifyCore(s.dir()+"/sing-box") == nil
}

// The one-time system dialog installs fixed files, never a user-supplied
// command or config. Copy into a private root directory before verification.
// No sudoers entry, stored administrator password, or executable in $HOME.
func (s service) script(agent, core string, remove bool) string {
	if !s.valid() {
		return ""
	}
	prompt := "RouteVPN установит сетевой модуль для вашей учётной записи. В дальнейшем VPN сможет подключаться без запроса пароля администратора."
	base := "set -eu; umask 077; PATH=/usr/bin:/bin:/usr/sbin:/sbin; export PATH; cd /; " +
		"d=" + shellQuote(s.dir()) + "; p=" + shellQuote(s.path()) + "; job=" + shellQuote("system/"+s.label()) + "; " +
		"test ! -L \"$d\"; test ! -L \"$p\"; "
	stop := "if /bin/launchctl print \"$job\" >/dev/null 2>&1; then /bin/launchctl bootout \"$job\"; fi; "
	var cmd string
	if remove {
		prompt = "RouteVPN удалит сетевой модуль для этой учётной записи. Профили и настройки сохранятся."
		cmd = base + stop +
			"/bin/rm -f \"$p\" \"$d/session\" \"$d/route-agent\" \"$d/sing-box\"; " +
			"if test -d \"$d\"; then /bin/rmdir \"$d\"; fi"
	} else {
		cmd = base +
			"umask 022; /bin/mkdir -p " + helpers + " " + daemons + "; umask 077; " +
			"tmp=$(/usr/bin/mktemp -d " + helpers + "/.routevpn.XXXXXXXX); " +
			"trap '/bin/rm -f \"$tmp/route-agent\" \"$tmp/sing-box\" \"$tmp/worker.plist\"; /bin/rmdir \"$tmp\"' EXIT; " +
			"cd \"$tmp\"; /bin/cat " + shellQuote(agent) + " > route-agent; /bin/cat " + shellQuote(core) + " > sing-box; " +
			"echo " + shellQuote(AgentSHA+"  route-agent") + " | /usr/bin/shasum -a 256 -c - >/dev/null; " +
			"echo " + shellQuote(CoreSHA+"  sing-box") + " | /usr/bin/shasum -a 256 -c - >/dev/null; " +
			"/usr/bin/printf '%s' " + shellQuote(s.plist()) + " > worker.plist; /usr/bin/plutil -lint worker.plist >/dev/null; " +
			"/usr/sbin/chown root:wheel route-agent sing-box worker.plist; /bin/chmod 755 route-agent sing-box; /bin/chmod 644 worker.plist; " +
			stop + "/bin/mkdir -p \"$d\"; /usr/sbin/chown root:wheel \"$d\"; /bin/chmod 755 \"$d\"; " +
			"/bin/rm -f \"$d/session\"; /bin/mv -f route-agent sing-box \"$d/\"; /bin/mv -f worker.plist \"$p\"; " +
			"cd /; /bin/launchctl bootstrap system \"$p\""
	}
	return "with timeout of 180 seconds\n do shell script " + strconv.Quote(cmd) + " with administrator privileges with prompt " + strconv.Quote(locale.T(prompt)) + "\nend timeout\n"
}

func (s service) change(ctx context.Context, remove bool) error {
	if !s.valid() {
		return Damaged
	}
	for _, dir := range []string{helpers, daemons, s.dir()} {
		if _, err := os.Lstat(dir); !os.IsNotExist(err) && !protectedPath(dir, os.ModeDir) {
			return Damaged
		}
	}
	agent, core := Sibling("route-agent"), Sibling(CoreName)
	if !remove && (Verify(agent, AgentSHA) != nil || VerifyCore(core) != nil) {
		return Damaged
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-")
	cmd.Stdin = strings.NewReader(s.script(agent, core, remove))
	if err := cmd.Run(); err != nil {
		return Denied
	}
	return nil
}

func (s service) connect(ctx context.Context) (net.Conn, error) {
	if !s.valid() || !s.installed() {
		return nil, serviceError
	}
	return s.handshake(ctx)
}

func (s service) handshake(ctx context.Context) (net.Conn, error) {
	// The user owns the socket, but cannot replace it in this root-owned
	// directory. Wait for an authenticated worker before sending any secret.
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", s.socket())
	if err != nil {
		return nil, serviceError
	}
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var greeting [1]byte
	_, err = io.ReadFull(c, greeting[:])
	if err != nil || greeting[0] != readyByte || ctx.Err() != nil {
		c.Close()
		return nil, serviceError
	}
	c.SetReadDeadline(time.Time{})
	return c, nil
}

func Open(ctx context.Context) (net.Conn, error) {
	s := service{os.Getuid(), signingHash(-1)}
	if !s.valid() {
		return nil, Damaged
	}
	if !s.installed() {
		if err := s.change(ctx, false); err != nil {
			return nil, err
		}
		if !s.installed() {
			return nil, serviceError
		}
	}
	return s.handshake(ctx)
}

// Manage the installation without reading a VPN profile or changing routes.
func ManageService(ctx context.Context, action string) error {
	s := service{os.Getuid(), signingHash(-1)}
	if action == "--remove-service" {
		if _, err := os.Lstat(s.path()); os.IsNotExist(err) {
			return nil
		}
		return s.change(ctx, true)
	}
	var c net.Conn
	var err error
	switch action {
	case "--install-service":
		c, err = s.connect(ctx)
		if err != nil {
			if err = s.change(ctx, false); err != nil {
				return err
			}
			c, err = s.connect(ctx)
		}
	case "--check-service":
		c, err = s.connect(ctx)
	default:
		return Denied
	}
	if err == nil {
		c.Close()
	}
	return err
}
