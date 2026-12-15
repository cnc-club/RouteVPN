package control

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

var (
	moduleError  = errors.New("Служба RouteVPN недоступна. Откройте «Служба» в главном окне.")
	updateNeeded = errors.New("Служба относится к другой сборке. Откройте «Служба» и нажмите «Обновить».")
	inUse        = errors.New("Служба RouteVPN занята. Завершите подключение и повторите попытку.")
	checkFailed  = errors.New("Не удалось запустить и остановить службу. Удалите её, чтобы подключаться с подтверждением Windows.")
)

func pipePeer(c net.Conn, server bool) uint32 {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return 0
	}
	lookup := windows.GetNamedPipeClientProcessId
	if server {
		lookup = windows.GetNamedPipeServerProcessId
	}
	var pid uint32
	if lookup(windows.Handle(f.Fd()), &pid) != nil {
		return 0
	}
	return pid
}

func tokenSID(token windows.Token) (string, error) {
	user, err := token.GetTokenUser()
	if err != nil {
		return "", Denied
	}
	return user.User.Sid.String(), nil
}

// Resolve the user from the kernel process token, never from a supplied
// username. Keep the process handle open while checking the image on disk.
func desktopIdentity(pid uint32, expectedSID string) (serviceOwner, error) {
	var none serviceOwner
	if pid == 0 {
		return none, Denied
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return none, Denied
	}
	defer windows.CloseHandle(proc)
	var token windows.Token
	if windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &token) != nil {
		return none, Denied
	}
	defer token.Close()
	sid, err := tokenSID(token)
	if err != nil || expectedSID != "" && sid != expectedSID {
		return none, Denied
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil {
		return none, Denied
	}
	exe := windows.UTF16ToString(buf[:n])
	if !strings.EqualFold(filepath.Base(exe), "RouteVPN.exe") {
		return none, Denied
	}
	file, err := openLocalFile(exe)
	if err != nil {
		return none, Denied
	}
	defer file.Close()
	hash, err := readerHash(file)
	n = uint32(len(buf))
	if windows.QueryFullProcessImageName(proc, 0, &buf[0], &n) != nil || windows.UTF16ToString(buf[:n]) != exe {
		return none, Denied
	}
	state, waitErr := windows.WaitForSingleObject(proc, 0)
	if err != nil || waitErr != nil || state != uint32(windows.WAIT_TIMEOUT) {
		return none, Denied
	}
	return serviceOwner{sid, hash}, nil
}

func localPath(path string) bool {
	volume := filepath.VolumeName(path)
	return len(volume) == 2 && len(path) > 3 && filepath.IsAbs(path) && filepath.Clean(path) == path &&
		!strings.Contains(path[2:], ":") && windows.GetDriveType(windows.StringToUTF16Ptr(volume+"\\")) == windows.DRIVE_FIXED
}

// An elevated process must not follow a redirect from a user-writable
// folder. Open from the volume down and hold parents against renames
// until the regular file is open. Hash or copy that same handle.
func openLocalFile(path string) (*os.File, error) {
	if !localPath(path) {
		return nil, Damaged
	}
	p := path[:3]
	for _, part := range strings.Split(path[3:], "\\") {
		p = filepath.Join(p, part)
		access := uint32(windows.FILE_READ_ATTRIBUTES)
		share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
		if p == path {
			access, share = windows.GENERIC_READ, windows.FILE_SHARE_READ
		}
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(p), access, share, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			return nil, Damaged
		}
		var info windows.ByHandleFileInformation
		if windows.GetFileInformationByHandle(h, &info) != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
			(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != (p != path) {
			windows.CloseHandle(h)
			return nil, Damaged
		}
		if p == path {
			return os.NewFile(uintptr(h), p), nil
		}
		defer windows.CloseHandle(h)
	}
	return nil, Damaged
}

func localFile(path string) bool {
	if !localPath(path) {
		return false
	}
	for p := path; p != filepath.Dir(p); p = filepath.Dir(p) {
		attr, err := windows.GetFileAttributes(windows.StringToUTF16Ptr(p))
		if err != nil || attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return false
		}
	}
	return true
}

func installedService() (*mgr.Service, serviceOwner, error) {
	sid, err := tokenSID(windows.GetCurrentProcessToken())
	o := serviceOwner{sid: sid}
	if err != nil {
		return nil, o, err
	}
	manager, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return nil, o, moduleError
	}
	defer windows.CloseServiceHandle(manager)
	name := o.name()
	h, err := windows.OpenService(manager, windows.StringToUTF16Ptr(name), windows.SERVICE_START|windows.SERVICE_QUERY_CONFIG|windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil, o, nil
	}
	if err != nil {
		return nil, o, moduleError
	}
	s := &mgr.Service{Name: name, Handle: h}
	info, dir, err := o.registration(s)
	if err != nil {
		s.Close()
		return nil, o, err
	}
	self, err := os.Executable()
	if err != nil || Verify(self, info.desktop) != nil || Verify(filepath.Join(dir, "route-agent.exe"), AgentSHA) != nil || VerifyCore(filepath.Join(dir, CoreName)) != nil {
		s.Close()
		return nil, o, updateNeeded
	}
	return s, info, nil
}

func ModuleState() string {
	s, _, err := installedService()
	if err == updateNeeded {
		return "update"
	}
	if err != nil {
		return "error"
	}
	if s == nil {
		return "absent"
	}
	s.Close()
	return "ready"
}

const hello byte = 1

// Run the real handshake as the original desktop user. Closing the pipe
// before sending any request stops the worker without creating a tunnel.
func testInstalledService() error {
	s, owner, err := installedService()
	if err != nil || s == nil {
		return checkFailed
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := owner.connectService(ctx, s)
	if err != nil {
		return checkFailed
	}
	c.Close()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		status, err := s.Query()
		if err != nil {
			break
		}
		if status.State == svc.Stopped {
			if status.Win32ExitCode == 0 {
				return nil
			}
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	return checkFailed
}

// Only SCM can start this service. StartService gets a single nonce,
// never executable arguments. The profile stays on the local pipe until
// both ends have verified the other process.
func (o serviceOwner) connectService(ctx context.Context, s *mgr.Service) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	nonce := Token()
	l, err := winio.ListenPipe(prefix+nonce, &winio.PipeConfig{SecurityDescriptor: "D:P(A;;GA;;;SY)(A;;GA;;;" + o.sid + ")"})
	if err != nil {
		return nil, moduleError
	}
	defer l.Close()
	// A preceding disconnect can leave the process stopping briefly.
	for deadline := time.Now().Add(6 * time.Second); ; {
		if ctx.Err() != nil {
			return nil, Denied
		}
		err = s.Start(nonce)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return nil, moduleError
		}
		if time.Now().After(deadline) {
			return nil, inUse
		}
		time.Sleep(150 * time.Millisecond)
	}
	c, err := accept(ctx, l, nil, func(c net.Conn) bool {
		pid := pipePeer(c, false)
		// svc.Run may still be reporting Running to SCM when the
		// worker opens the pipe. Never trust a PID during StartPending.
		for pid != 0 && ctx.Err() == nil {
			status, err := s.Query()
			if err != nil || status.State != svc.StartPending {
				return err == nil && status.ProcessId == pid && status.State == svc.Running
			}
			time.Sleep(30 * time.Millisecond)
		}
		return false
	})
	if err != nil {
		return nil, moduleError
	}
	c.SetReadDeadline(time.Now().Add(6 * time.Second))
	var ack [1]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil || ack[0] != hello || ctx.Err() != nil {
		c.Close()
		return nil, moduleError
	}
	c.SetReadDeadline(time.Time{})
	return c, nil
}

type windowsWorker struct {
	serviceOwner
	prepare func() bool
	serve   func(net.Conn)
}

func RunWindowsService(arg string, prepare func() bool, serve func(net.Conn)) {
	o, ok := parseOwner(arg)
	if !ok {
		return
	}
	sid, err := windows.StringToSid(o.sid)
	if err != nil || sid.String() != o.sid {
		return
	}
	isService, err := svc.IsWindowsService()
	user, userErr := tokenSID(windows.GetCurrentProcessToken())
	if err != nil || !isService || userErr != nil || user != "S-1-5-18" {
		return
	}
	_ = svc.Run(o.name(), windowsWorker{o, prepare, serve})
}

func (w windowsWorker) Execute(args []string, changes <-chan svc.ChangeRequest, states chan<- svc.Status) (bool, uint32) {
	states <- svc.Status{State: svc.StartPending}
	if !w.validStart(args) || VerifyCore(Sibling(CoreName)) != nil {
		return false, uint32(windows.ERROR_ACCESS_DENIED)
	}
	running := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	states <- running
	// go-winio connects with anonymous impersonation level. The pipe
	// server must never be able to impersonate the LocalSystem client.
	c, err := Dial(prefix + args[1])
	if err != nil {
		return false, uint32(windows.ERROR_BROKEN_PIPE)
	}
	defer c.Close()
	owner, err := desktopIdentity(pipePeer(c, true), w.sid)
	if err != nil || owner != w.serviceOwner || !w.prepare() {
		return false, uint32(windows.ERROR_ACCESS_DENIED)
	}
	c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if _, err := c.Write([]byte{hello}); err != nil {
		return false, uint32(windows.ERROR_BROKEN_PIPE)
	}
	c.SetWriteDeadline(time.Time{})
	done := make(chan struct{})
	go func() { defer close(done); w.serve(c) }()
	for {
		select {
		case <-done:
			states <- svc.Status{State: svc.StopPending}
			return false, 0
		case req := <-changes:
			switch req.Cmd {
			case svc.Interrogate:
				states <- running
			case svc.Stop, svc.Shutdown:
				states <- svc.Status{State: svc.StopPending, WaitHint: 9000}
				c.Close()
				select {
				case <-done:
				case <-time.After(8 * time.Second):
				}
				return false, 0
			}
		}
	}
}
