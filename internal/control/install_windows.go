package control

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	installFlag = "--install-windows-service="
	removeFlag  = "--remove-windows-service="
	agentName   = "route-agent.exe"
)

// Called by the desktop only after an explicit click or during removal.
// The elevated copy obtains the original user's SID from that process
// (the UAC administrator may be a different account).
func ChangeModule(remove bool) error {
	self, err := os.Executable()
	if err != nil || !localFile(self) {
		return Damaged
	}
	flag := installFlag
	if remove {
		flag = removeFlag
	}
	h, err := elevate(self, flag+strconv.Itoa(os.Getpid()))
	if err != nil {
		return errors.New("Windows не подтвердила изменение службы.")
	}
	defer windows.CloseHandle(h)
	state, err := windows.WaitForSingleObject(h, 120000)
	var code uint32
	if err != nil || state != windows.WAIT_OBJECT_0 || windows.GetExitCodeProcess(h, &code) != nil {
		return moduleError
	}
	switch code {
	case 0:
		if !remove {
			return testInstalledService()
		}
		return nil
	case 2:
		return inUse
	case 3:
		return Damaged
	}
	return moduleError
}

// All modes exit before loading the UI, autoconnect or the user's keys.
func ModuleCommand(arg string) bool {
	if arg == "--uninstall-windows-service" {
		if ModuleState() != "absent" && ChangeModule(true) != nil {
			os.Exit(1)
		}
		return true
	}
	flag := installFlag
	if strings.HasPrefix(arg, removeFlag) {
		flag = removeFlag
	}
	raw, ok := strings.CutPrefix(arg, flag)
	if !ok {
		return false
	}
	pid, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || !windows.GetCurrentProcessToken().IsElevated() {
		os.Exit(1)
	}
	owner, err := desktopIdentity(uint32(pid), "")
	self, selfErr := os.Executable()
	if err != nil || selfErr != nil || !localFile(self) || Verify(self, owner.desktop) != nil {
		os.Exit(3)
	}
	switch owner.changeModule(flag == removeFlag) {
	case nil:
		return true
	case inUse:
		os.Exit(2)
	case Damaged:
		os.Exit(3)
	default:
		os.Exit(1)
	}
	return true
}

func programFiles() (string, error) {
	path, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil || !localFile(path) {
		return "", Damaged
	}
	return path, nil
}

// Refuse to adopt, reconfigure or delete an unrelated service. The SCM
// entry always names an absolute, quoted path inside a private directory.
func (o serviceOwner) registration(s *mgr.Service) (serviceOwner, string, error) {
	var none serviceOwner
	cfg, err := s.Config()
	if err != nil || cfg.ServiceType != windows.SERVICE_WIN32_OWN_PROCESS || cfg.StartType != mgr.StartManual ||
		!strings.EqualFold(cfg.ServiceStartName, "LocalSystem") || s.Name != o.name() {
		return none, "", moduleError
	}
	args, err := windows.DecomposeCommandLine(cfg.BinaryPathName)
	if err != nil || len(args) != 2 || windows.ComposeCommandLine(args) != cfg.BinaryPathName {
		return none, "", moduleError
	}
	who, ok := parseOwner(args[1])
	root, err := programFiles()
	dir := filepath.Dir(args[0])
	if !ok || who.sid != o.sid || err != nil || !strings.EqualFold(filepath.Dir(dir), root) ||
		!o.validDir(filepath.Base(dir)) || args[0] != filepath.Join(dir, agentName) {
		return none, "", moduleError
	}
	// Missing payloads can still be repaired or unregistered. Refuse
	// permission failures and redirected directories even during removal.
	if _, err := os.Lstat(dir); !os.IsNotExist(err) && (err != nil || !localFile(dir)) {
		return none, "", moduleError
	}
	return who, dir, nil
}

var moduleFiles = []string{agentName, CoreName, "libcronet.dll"}

func cleanModule(dir string) {
	// Only files in a freshly created directory or verified registration.
	// No recursive removal, including for unknown files.
	for _, file := range moduleFiles {
		_ = os.Remove(filepath.Join(dir, file))
	}
	_ = os.Remove(dir)
}

func copyModuleFile(dir, name string) error {
	src, err := openLocalFile(Sibling(name))
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 180<<20 {
		return Damaged
	}
	dst, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(dst, src, info.Size())
	closeErr := dst.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func (o serviceOwner) stage() (string, error) {
	root, err := programFiles()
	if err != nil {
		return "", err
	}
	// Do not inherit write access from the per-user installer or use a
	// user-supplied location. Never reuse a pre-existing staging directory.
	dir := filepath.Join(root, o.name()+"-"+Token()[:24])
	sd, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FRFX;;;BU)")
	if err != nil {
		return "", err
	}
	var sa windows.SecurityAttributes
	sa.Length = uint32(unsafe.Sizeof(sa))
	sa.SecurityDescriptor = sd
	if err := windows.CreateDirectory(windows.StringToUTF16Ptr(dir), &sa); err != nil {
		return "", err
	}
	for _, name := range moduleFiles {
		if err := copyModuleFile(dir, name); err != nil {
			cleanModule(dir)
			return "", err
		}
	}
	// Hash the protected copies, never trust a check of the source alone.
	if Verify(filepath.Join(dir, agentName), AgentSHA) != nil || VerifyCore(filepath.Join(dir, CoreName)) != nil {
		cleanModule(dir)
		return "", Damaged
	}
	return dir, nil
}

func (o serviceOwner) grantStart(s *mgr.Service) error {
	// SERVICE_QUERY_CONFIG | SERVICE_QUERY_STATUS | SERVICE_START.
	// Only SYSTEM and administrators can change the program or permissions.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;0xf01ff;;;SY)(A;;0xf01ff;;;BA)(A;;0x15;;;" + o.sid + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return Denied
	}
	return windows.SetSecurityInfo(s.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

func (o serviceOwner) changeModule(remove bool) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	oldDir := ""
	current, err := m.OpenService(o.name())
	if err == nil {
		defer current.Close()
		_, oldDir, err = o.registration(current)
		if err != nil {
			return err
		}
		state, err := current.Query()
		if err != nil || state.State != svc.Stopped {
			return inUse
		}
		if remove {
			if err := current.Delete(); err != nil {
				return err
			}
			cleanModule(oldDir)
			return nil
		}
	} else if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	} else if remove {
		return nil
	}
	dir, err := o.stage()
	if err != nil {
		return err
	}
	exe := filepath.Join(dir, agentName)
	if current == nil {
		s, err := m.CreateService(o.name(), exe, mgr.Config{
			DisplayName: "RouteVPN (" + o.name()[9:] + ")",
			StartType:   mgr.StartManual, ErrorControl: mgr.ErrorNormal,
			Description: "Сетевой модуль RouteVPN для одной учётной записи. Работает по запросу приложения.",
		}, o.argument())
		if err != nil {
			cleanModule(dir)
			return err
		}
		defer s.Close()
		if err := o.grantStart(s); err != nil {
			_ = s.Delete()
			cleanModule(dir)
			return err
		}
	} else {
		// Commit an update by swapping the path only after full verification.
		command := windows.ComposeCommandLine([]string{exe, o.argument()})
		err = windows.ChangeServiceConfig(current.Handle, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE, windows.SERVICE_NO_CHANGE,
			windows.StringToUTF16Ptr(command), nil, nil, nil, nil, nil, nil)
		if err != nil {
			cleanModule(dir)
			return err
		}
		cleanModule(oldDir)
	}
	return nil
}
