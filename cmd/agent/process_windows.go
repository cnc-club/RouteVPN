package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"routevpn/internal/control"
)

// This console worker is launched with SW_HIDE. A job object also reclaims
// the child if Windows terminates the worker before it can send Ctrl+Break.
func prepare() bool {
	return windows.GetCurrentProcessToken().IsElevated() && prepareJob()
}

func rulesDirectory() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", err
	}
	path := filepath.Join(root, "RouteVPN-Session-"+control.Token())
	sd, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	return path, windows.CreateDirectory(windows.StringToUTF16Ptr(path), &sa)
}

func runService(arg string) {
	control.RunWindowsService(arg, prepareJob, func(c net.Conn) {
		// Session 0 services normally have no console. Give the core a
		// private console for the same graceful Ctrl+Break shutdown as UAC.
		windows.NewLazySystemDLL("kernel32.dll").NewProc("AllocConsole").Call()
		serve(c, control.Sibling(control.CoreName))
	})
}

func prepareJob() bool {
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return false
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, e := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); e != nil {
		return false
	}
	return windows.AssignProcessToJobObject(job, windows.CurrentProcess()) == nil
}

// Started without runas, via stdin and stdout only. Killing this process
// on cancellation also reclaims its temporary, loopback-only core.
func profileCheckCommand() string {
	core := control.Sibling(control.CoreName)
	if control.VerifyCore(core) != nil || !prepareJob() {
		return "unavailable"
	}
	var input struct {
		Profile   string
		AllowIPv6 bool
	}
	if json.NewDecoder(io.LimitReader(os.Stdin, 512*1024)).Decode(&input) != nil {
		return "invalid"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	return checkProfile(ctx, core, input.Profile, input.AllowIPv6)
}
func setGroup(c *exec.Cmd) {
	c.Dir = filepath.Dir(c.Path)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP, HideWindow: true}
}
func signalStop(c *exec.Cmd) {
	windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.Process.Pid))
}
