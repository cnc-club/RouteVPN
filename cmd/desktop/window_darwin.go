package main

/*
#cgo CFLAGS: -mmacosx-version-min=12.5 -Werror=unguarded-availability
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework Security -framework ServiceManagement -mmacosx-version-min=12.5
#include <stdlib.h>
char *uiLanguage(void);
void windowRun(const char *html);
int loginService(int action);
void alertUser(const char *message);
int secretPut(const char *identifier,const char *raw);
char *secretGet(const char *identifier);
int secretRemove(const char *identifier);
*/
import "C"

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/unix"
	"routevpn/internal/control"
	"routevpn/internal/locale"
)

func runProfileCheck(context.Context, string, bool) string { return "" }
func windowsModuleState() string                           { return "" }
func changeWindowsModule(bool) error                       { return control.Denied }

func serviceCommand(action string) bool {
	switch action {
	case "--install-service", "--remove-service", "--check-service":
		if err := control.ManageService(context.Background(), action); err != nil {
			println(err.Error())
			os.Exit(1)
		}
		println("OK")
		return true
	}
	return false
}

//export manageService
func manageService(remove C.int) {
	app.Lock()
	active := app.session != nil
	app.Unlock()
	if active {
		alert("Сначала отключите RouteVPN.")
		return
	}
	action, message := "--install-service", "Модуль готов. Повторное подключение не требует пароля администратора."
	if remove != 0 {
		action, message = "--remove-service", "Модуль удалён. При следующем подключении macOS запросит установку."
	}
	if err := control.ManageService(context.Background(), action); err != nil {
		message = err.Error()
	}
	alert(message)
}

//export routeDispatch
func routeDispatch(input *C.char) *C.char { return C.CString(dispatch(C.GoString(input))) }

func openAccount()          { go exec.Command("/usr/bin/open", "https://my.redshieldvpn.com/").Run() }
func runWindow(html string) { s := C.CString(html); defer C.free(unsafe.Pointer(s)); C.windowRun(s) }
func alert(message string) {
	s := C.CString(locale.Current.Message(message))
	defer C.free(unsafe.Pointer(s))
	C.alertUser(s)
}
func putSecret(id, raw string) error {
	key, val := C.CString(id), C.CString(raw)
	defer C.free(unsafe.Pointer(key))
	defer C.free(unsafe.Pointer(val))
	if C.secretPut(key, val) != 0 {
		return secretError
	}
	return nil
}
func readSecret(id string) (string, error) {
	key := C.CString(id)
	defer C.free(unsafe.Pointer(key))
	val := C.secretGet(key)
	if val == nil {
		return "", secretError
	}
	defer C.free(unsafe.Pointer(val))
	return C.GoString(val), nil
}
func deleteSecret(id string) error {
	key := C.CString(id)
	defer C.free(unsafe.Pointer(key))
	if C.secretRemove(key) != 0 {
		return secretError
	}
	return nil
}
func lockInstance() (func(), error) {
	f, e := os.OpenFile(filepath.Join(dataDir, "app.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return func() { f.Close() }, nil
}
func loginState(action int) int {
	state := int(C.loginService(C.int(action)))
	home, err := os.UserHomeDir()
	if err != nil {
		return -1
	}
	path := filepath.Join(home, "Library", "LaunchAgents", loginLabel+".plist")
	if state != -2 {
		// Keep a Monterey login item visible after an OS upgrade. Retire it
		// only after the user changes the setting and the native API succeeds.
		if action < 0 && state == 0 && agentLogin(path, "", -1) == 1 {
			return 1
		}
		if action >= 0 && state == action && agentLogin(path, "", 0) != 0 {
			return -1
		}
		return state
	}
	exe, err := os.Executable()
	if err != nil {
		return -1
	}
	return agentLogin(path, filepath.Dir(filepath.Dir(filepath.Dir(exe))), action)
}

func getLogin() bool { return loginState(-1) == 1 }
func setLogin(on bool) error {
	var action int
	if on {
		action = 1
	}
	state := loginState(action)
	if state == 2 {
		return errors.New("Разрешите RouteVPN в системных настройках macOS → Основные → Объекты входа и расширения.")
	}
	if state != action {
		return loginErr
	}
	return nil
}

func systemLanguage() string {
	lang := C.uiLanguage()
	defer C.free(unsafe.Pointer(lang))
	return C.GoString(lang)
}

//export routeLabel
func routeLabel(text *C.char) *C.char {
	return C.CString(locale.T(C.GoString(text)))
}
