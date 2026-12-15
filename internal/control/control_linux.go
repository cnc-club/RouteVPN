//go:build linux && !android

package control

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const CoreName = "sing-box"
const socketPrefix = "@routevpn-"

var CoreSHA string

func VerifyCore(file string) error { return Verify(file, CoreSHA) }

// Abstract Unix sockets have no filesystem permissions. Verify Linux peer
// credentials on both ends before transferring a profile or accepting commands.
func peer(conn net.Conn, uid uint32) bool {
	socket, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return false
	}
	valid := false
	err = raw.Control(func(fd uintptr) {
		cred, e := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		valid = e == nil && cred.Uid == uid
	})
	return err == nil && valid
}

func Dial(address string) (net.Conn, error) {
	suffix, ok := strings.CutPrefix(address, socketPrefix)
	if os.Geteuid() != 0 || !ok || !lowerHex(suffix, 48) {
		return nil, Denied
	}
	owner := os.Getenv("PKEXEC_UID")
	if owner == "" {
		owner = os.Getenv("SUDO_UID")
	}
	uid, e := strconv.ParseUint(owner, 10, 32)
	if e != nil || uid == 0 {
		return nil, Denied
	}
	conn, e := net.DialTimeout("unix", address, 5*time.Second)
	if e != nil {
		return nil, Denied
	}
	if !peer(conn, uint32(uid)) {
		conn.Close()
		return nil, Denied
	}
	return conn, nil
}

func Open(ctx context.Context) (net.Conn, error) {
	agent := Sibling("route-agent")
	if Verify(agent, AgentSHA) != nil || VerifyCore(Sibling(CoreName)) != nil {
		return nil, Damaged
	}
	if _, err := os.Stat("/dev/net/tun"); err != nil {
		return nil, errors.New("Нет доступа к /dev/net/tun. Проверьте поддержку TUN в Linux.")
	}
	address := socketPrefix + Token()
	listener, err := net.Listen("unix", address)
	if err != nil {
		return nil, Denied
	}
	defer listener.Close()
	var cmd *exec.Cmd
	_, pkerr := os.Stat("/usr/bin/pkexec")
	if pkerr == nil && os.Getenv("ROUTEVPN_USE_SUDO") != "1" {
		cmd = exec.Command("/usr/bin/pkexec", agent, address)
	} else {
		if _, e := os.Stat("/usr/bin/sudo"); e != nil {
			return nil, errors.New("Для подключения нужен pkexec или sudo.")
		}
		cmd = exec.Command("/usr/bin/sudo", "--", agent, address)
		cmd.Stdin = os.Stdin
	}
	cmd.Dir = "/"
	cmd.Stderr = os.Stderr
	if ctx.Err() != nil || cmd.Start() != nil {
		return nil, Denied
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	conn, err := accept(ctx, listener, done, func(c net.Conn) bool { return peer(c, 0) })
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	// Closing conn asks the agent to gracefully undo the VPN routes.
	return conn, nil
}
