package main

import (
	"os"
	"os/exec"
	"syscall"
)

func prepare() bool          { return os.Geteuid() == 0 }
func setGroup(c *exec.Cmd)   { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func signalStop(c *exec.Cmd) { c.Process.Signal(syscall.SIGTERM) }

func profileCheckCommand() string { return "unavailable" }

func runService(string) {}

func rulesDirectory() (string, error) {
	return os.MkdirTemp("/private/var/run", "routevpn-")
}
