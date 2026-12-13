package main

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"syscall"
	"unsafe"
)

// This console worker is launched with SW_HIDE. A job object also reclaims
// the child if Windows terminates the worker before it can send Ctrl+Break.
func prepare() bool {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return false
	}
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
func setGroup(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP, HideWindow: true}
}
func signalStop(c *exec.Cmd) {
	windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.Process.Pid))
}
