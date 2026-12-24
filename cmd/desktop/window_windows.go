package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"routevpn/internal/control"
	"routevpn/internal/locale"
)

func runProfileCheck(ctx context.Context, id string, allowIPv6 bool) string {
	agent := control.Sibling("route-agent.exe")
	if control.Verify(agent, control.AgentSHA) != nil || control.VerifyCore(control.Sibling(control.CoreName)) != nil {
		return control.Damaged.Error()
	}
	raw, err := readSecret(id)
	if err != nil {
		return secretError.Error()
	}
	data, err := json.Marshal(struct {
		Profile   string
		AllowIPv6 bool
	}{raw, allowIPv6})
	if err != nil {
		return secretError.Error()
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, agent, "--test-vless")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return "Не удалось запустить проверку профиля."
	}
	return profileReport(strings.TrimSpace(string(out)))
}

func serviceCommand(action string) bool     { return control.ModuleCommand(action) }
func windowsModuleState() string            { return control.ModuleState() }
func changeWindowsModule(remove bool) error { return control.ChangeModule(remove) }

func openAccount() {
	windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), windows.StringToUTF16Ptr("https://my.redshieldvpn.com/"), nil, nil, windows.SW_SHOW)
}
func alert(message string) {
	windows.MessageBox(0, windows.StringToUTF16Ptr(locale.Current.Message(message)), windows.StringToUTF16Ptr("RouteVPN"), windows.MB_ICONERROR)
}
func runWindow(html string) {
	local, _ := os.UserCacheDir()
	w := webview.NewWithOptions(webview.WebViewOptions{DataPath: filepath.Join(local, "RouteVPN", "WebView"), AutoFocus: true,
		WindowOptions: webview.WindowOptions{Title: "RouteVPN", Width: 542, Height: 728, Center: true, IconId: 1}})
	if w == nil {
		alert("Установите Microsoft Edge WebView2 Runtime и повторите запуск.")
		return
	}
	defer w.Destroy()
	w.SetSize(460, 555, webview.HintMin)
	w.Bind("routeRequest", dispatch)
	w.SetHtml(html)
	w.Run()
}

func crypt(input []byte, encrypt bool) ([]byte, error) {
	if len(input) == 0 {
		return nil, secretError
	}
	src := windows.DataBlob{Size: uint32(len(input)), Data: &input[0]}
	var out windows.DataBlob
	var e error
	if encrypt {
		e = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		e = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if e != nil {
		return nil, e
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte{}, unsafe.Slice(out.Data, int(out.Size))...), nil
}
func putSecret(id, raw string) error {
	b, e := crypt([]byte(raw), true)
	if e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(dataDir, id+".key"), b, 0600)
}
func readSecret(id string) (string, error) {
	b, e := os.ReadFile(filepath.Join(dataDir, id+".key"))
	if e != nil {
		return "", e
	}
	plain, e := crypt(b, false)
	return string(plain), e
}
func deleteSecret(id string) error {
	e := os.Remove(filepath.Join(dataDir, id+".key"))
	if os.IsNotExist(e) {
		return nil
	}
	return e
}
func lockInstance() (func(), error) {
	h, e := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("Local\\RouteVPN.Instance"))
	if e != nil {
		return nil, e
	}
	return func() { windows.CloseHandle(h) }, nil
}

const autoKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"

func getLogin() bool {
	k, e := registry.OpenKey(registry.CURRENT_USER, autoKey, registry.QUERY_VALUE)
	if e != nil {
		return false
	}
	defer k.Close()
	entry, _, e := k.GetStringValue("RouteVPN")
	return e == nil && entry != ""
}
func setLogin(on bool) error {
	k, _, e := registry.CreateKey(registry.CURRENT_USER, autoKey, registry.SET_VALUE)
	if e != nil {
		return loginErr
	}
	defer k.Close()
	if !on {
		if e := k.DeleteValue("RouteVPN"); e != nil && e != registry.ErrNotExist {
			return loginErr
		}
		return nil
	}
	exe, e := os.Executable()
	if e != nil {
		return loginErr
	}
	cmd := "\"" + exe + "\""
	if len(windows.StringToUTF16(cmd)) > 260 || k.SetStringValue("RouteVPN", cmd) != nil {
		return loginErr
	}
	return nil
}

func systemLanguage() string {
	names, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err == nil && len(names) > 0 {
		return names[0]
	}
	return "en"
}
