//go:build linux && !android

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func prepare() bool { return os.Geteuid() == 0 }
func setGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}
func signalStop(cmd *exec.Cmd)        { _ = cmd.Process.Signal(syscall.SIGTERM) }
func profileCheckCommand() string     { return "unavailable" }
func runService(string)               {}
func rulesDirectory() (string, error) { return os.MkdirTemp("/run", "routevpn-") }
