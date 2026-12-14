package control

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const CoreName = "sing-box.exe"
const CoreSHA = "3b05bed4dcbfcaf2cea3de786486d8bcc0354582b104a31db67c3a7c27ff9b2c"
const cronetSHA = "605af9efeb8daeab3926f6c3f34e0f075edf31645e2952be2e2a5dca13a97fc2"
const prefix = "\\\\.\\pipe\\routevpn-"

// The upstream Windows build ships a separate Cronet library beside the core.
func VerifyCore(file string) error {
	if err := Verify(file, CoreSHA); err != nil {
		return err
	}
	return Verify(filepath.Join(filepath.Dir(file), "libcronet.dll"), cronetSHA)
}

func Dial(address string) (net.Conn, error) {
	if !strings.HasPrefix(address, prefix) || len(address) != len(prefix)+48 {
		return nil, Denied
	}
	t := 5 * time.Second
	return winio.DialPipe(address, &t)
}

type shellExecuteInfo struct {
	Size, Mask              uint32
	Window                  windows.Handle
	Verb, File, Params, Dir *uint16
	Show                    int32
	Instance                windows.Handle
	IDList                  uintptr
	Class                   *uint16
	ClassKey                windows.Handle
	HotKey                  uint32
	Icon, Process           windows.Handle
}

func Open(ctx context.Context) (net.Conn, error) {
	agent := Sibling("route-agent.exe")
	if Verify(agent, AgentSHA) != nil || VerifyCore(Sibling(CoreName)) != nil {
		return nil, Damaged
	}
	pipe := prefix + Token()
	l, e := winio.ListenPipe(pipe, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;BA)(A;;GA;;;SY)(A;;GA;;;OW)"})
	if e != nil {
		return nil, Denied
	}
	defer l.Close()
	info := shellExecuteInfo{Mask: 0x40 | 0x100, Verb: windows.StringToUTF16Ptr("runas"), File: windows.StringToUTF16Ptr(agent), Params: windows.StringToUTF16Ptr(pipe), Dir: windows.StringToUTF16Ptr(filepath.Dir(agent))}
	info.Size = uint32(unsafe.Sizeof(info))
	rc, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW").Call(uintptr(unsafe.Pointer(&info)))
	if rc == 0 || info.Process == 0 {
		return nil, Denied
	}
	pid, e := windows.GetProcessId(info.Process)
	if e != nil {
		windows.CloseHandle(info.Process)
		return nil, Denied
	}
	done := make(chan error, 1)
	go func() {
		_, e := windows.WaitForSingleObject(info.Process, windows.INFINITE)
		windows.CloseHandle(info.Process)
		done <- e
	}()
	return accept(ctx, l, done, func(c net.Conn) bool {
		f, ok := c.(interface{ Fd() uintptr })
		if !ok {
			return false
		}
		var client uint32
		return windows.GetNamedPipeClientProcessId(windows.Handle(f.Fd()), &client) == nil && client == pid
	})
}
