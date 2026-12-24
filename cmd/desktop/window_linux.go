//go:build linux && !android

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/zalando/go-keyring"
	"golang.org/x/sys/unix"
	"routevpn/internal/control"
	"routevpn/internal/locale"
)

func init() {
	secretError = errors.New("Не удалось открыть профиль. Проверьте, что в сеансе Linux работает и разблокировано хранилище Secret Service (например, GNOME Keyring или KWallet).")
}
func putSecret(id, raw string) error       { return keyring.Set("RouteVPN", id, raw) }
func readSecret(id string) (string, error) { return keyring.Get("RouteVPN", id) }
func deleteSecret(id string) error {
	err := keyring.Delete("RouteVPN", id)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
func runProfileCheck(context.Context, string, bool) string { return "" }
func windowsModuleState() string                           { return "" }
func changeWindowsModule(bool) error                       { return control.Denied }
func serviceCommand(string) bool                           { return false }
func alert(message string)                                 { fmt.Fprintln(os.Stderr, locale.Current.Message(message)) }
func openAccount()                                         { go exec.Command("xdg-open", "https://my.redshieldvpn.com/").Run() }
func entry() string                                        { return filepath.Join(dataDir, "open.html") }

func openPage() {
	file := entry()
	fmt.Fprintln(os.Stdout, locale.T("Открыть RouteVPN в браузере:"), file)
	go func() {
		if err := exec.Command("xdg-open", file).Run(); err != nil {
			_ = exec.Command("gio", "open", file).Run()
		}
	}()
}

func lockInstance() (func(), error) {
	if os.Geteuid() == 0 {
		alert("Запустите RouteVPN от обычного пользователя. Права администратора запрашиваются только при подключении.")
		return nil, control.Denied
	}
	f, e := os.OpenFile(filepath.Join(dataDir, "client.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			openPage()
		}
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

func loginFile() (string, error) {
	dir, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(dir, "autostart", "club.cnc.RouteVPN.desktop"), nil
}
func getLogin() bool {
	file, err := loginFile()
	if err != nil {
		return false
	}
	data, err := os.ReadFile(file)
	return err == nil && strings.Contains(string(data), "X-RouteVPN=true")
}
func desktopLine(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n\x00") {
		return "", loginErr
	}
	escaped := strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "$", "\\\\$", "\x60", "\\\\\x60", "%", "%%").Replace(path)
	return "[Desktop Entry]\nType=Application\nName=RouteVPN\nX-RouteVPN=true\nExec=\"" + escaped + "\"\nTerminal=false\n", nil
}
func setLogin(on bool) error {
	path, err := loginFile()
	if err != nil {
		return loginErr
	}
	if _, e := os.Lstat(path); e == nil && !getLogin() {
		return loginErr
	}
	if !on {
		if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
			return loginErr
		}
		return nil
	}
	self, e := os.Executable()
	if e != nil {
		return loginErr
	}
	data, e := desktopLine(self)
	if e != nil || os.MkdirAll(filepath.Dir(path), 0700) != nil || privateFile(path, data) != nil {
		return loginErr
	}
	return nil
}

func privateFile(path, content string) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".routevpn-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.WriteString(content)
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func systemLanguage() string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANGUAGE", "LANG"} {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return "en"
}
