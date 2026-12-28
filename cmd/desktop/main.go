package main

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"routevpn/internal/control"
	"routevpn/internal/locale"
	"routevpn/internal/tunnel"
)

//go:embed ui.html
var ui string
var nonce = control.Token()
var app App

// Set by the desktop build scripts. Never use the launch or installation date.
var appVersion = "dev"
var buildDate string

func windowHTML(version, date string) string {
	return strings.NewReplacer(
		"__TOKEN__", nonce,
		"__APP_VERSION__", html.EscapeString(version),
		"__BUILD_DATE__", html.EscapeString(date),
	).Replace(locale.Current.UI(strings.Replace(ui, `lang="ru"`, `lang="`+locale.Current.Tag+`"`, 1)))
}

type Profile struct {
	ID, Name, Kind, Server string
	Disabled               bool `json:",omitempty"`
}
type Settings struct {
	Profiles  []Profile
	Selected  string
	Rules     []string
	Auto      bool
	AllowIPv6 bool
}
type State struct {
	Settings
	Status, Message, Attempt string
	Since                    int64
	Pending                  bool
	UpdatingRules            bool
	Refreshing               bool
	RefreshMessage           string
	RetryRules               bool
	Login                    bool
	Monitoring               bool
	ProfileTest              bool
	WindowsModule            string
	Report                   string
}
type App struct {
	sync.Mutex
	State
	cancelCheck context.CancelFunc
	file        string
	blocked     bool
	session     *session
}
type session struct {
	profile   tunnel.Profile
	cancel    context.CancelFunc
	conn      net.Conn
	done      chan struct{}
	rules     []string
	sentRules []string
	allowIPv6 bool
	stopping  bool
}
type request struct {
	Token, Action, Value, Name, ID string
	Rules                          []string
	Port                           int
}
type reply struct {
	State       State
	Error       string
	ErrorLine   int
	ProfileText string   `json:",omitempty"`
	Extracted   []string `json:",omitempty"`
}

var loginErr = errors.New("Система не разрешила запуск при входе. Проверьте настройки автозапуска.")
var busy = errors.New("Сначала отключите VPN для смены профиля.")
var saveError = errors.New("Не удалось записать настройки RouteVPN.")
var secretError = errors.New("Не удалось открыть хранилище ключей. Разрешите доступ к профилю или добавьте его заново.")
var dataDir string

func main() {
	// Allow the packager to check the actual binary without opening the
	// window, acquiring the instance lock or touching the user's profiles.
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(strings.TrimSpace("RouteVPN " + appVersion + " " + buildDate))
		return
	}
	runtime.LockOSThread()
	lang := os.Getenv("ROUTEVPN_LANG")
	if lang == "" {
		lang = systemLanguage()
	}
	locale.Current = locale.New(lang)
	if len(os.Args) == 2 && serviceCommand(os.Args[1]) {
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "--enable-login" || os.Args[1] == "--login-status") {
		if os.Args[1] == "--enable-login" {
			if err := setLogin(true); err != nil {
				println(locale.Current.Message(err.Error()))
				os.Exit(1)
			}
		}
		if !getLogin() {
			println("Login item disabled")
			os.Exit(2)
		}
		println("Login item enabled")
		return
	}
	base, e := os.UserConfigDir()
	if e != nil {
		alert("Не удалось открыть папку настроек.")
		return
	}
	dataDir = filepath.Join(base, "RouteVPN")
	if os.MkdirAll(dataDir, 0700) != nil {
		alert(saveError.Error())
		return
	}
	unlock, e := lockInstance()
	if e != nil {
		alert("RouteVPN уже открыт или папка настроек недоступна.")
		return
	}
	defer unlock()
	app.load(filepath.Join(dataDir, "settings.json"))
	app.Login = getLogin()
	if app.Auto && !app.blocked && !slices.Contains(os.Args[1:], "--no-connect") {
		go func() {
			app.Lock()
			defer app.Unlock()
			if e := app.connect(); e != nil {
				app.Message = e.Error()
			}
		}()
	}
	runWindow(windowHTML(appVersion, buildDate))
	app.Lock()
	s := app.session
	if app.cancelCheck != nil {
		app.cancelCheck()
	}
	app.disconnect()
	app.Unlock()
	if s != nil {
		select {
		case <-s.done:
		case <-time.After(6 * time.Second):
		}
	}
}

func (a *App) load(file string) {
	a.file = file
	a.ProfileTest = runtime.GOOS == "windows"
	a.WindowsModule = windowsModuleState()
	a.Status = "off"
	b, e := os.ReadFile(file)
	if os.IsNotExist(e) {
		return
	}
	var settings Settings
	if e == nil {
		e = json.Unmarshal(b, &settings)
	}
	if e == nil {
		settings.Rules, e = tunnel.Rules(settings.Rules)
	}
	for _, p := range settings.Profiles {
		if len(p.ID) != 48 || strings.Trim(p.ID, "0123456789abcdef") != "" {
			e = saveError
		}
	}
	if e != nil {
		a.blocked = true
		a.Message = "Файл settings.json повреждён. Сохраните его копию и переименуйте перед новым запуском."
		return
	}
	a.Settings = settings
}

func (a *App) save(next Settings) error {
	if a.blocked {
		return saveError
	}
	b, e := json.MarshalIndent(next, "", "  ")
	if e != nil {
		return saveError
	}
	f, e := os.CreateTemp(filepath.Dir(a.file), "settings-*.tmp")
	if e != nil {
		return saveError
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if f.Close() != nil || e != nil || os.Rename(f.Name(), a.file) != nil {
		return saveError
	}
	a.Settings = next
	if a.session != nil {
		a.updatePending()
	}
	return nil
}

func (a *App) updatePending() {
	s := a.session
	a.Pending = s != nil && (a.UpdatingRules || !slices.Equal(a.Rules, s.rules) || a.AllowIPv6 != s.allowIPv6)
}

// Keep one update in flight. Further edits are folded into the next one.
// The agent receives the active address family even if a different one
// is pending. Changing the family still requires an explicit restart.
func (a *App) syncRules() error {
	s := a.session
	if s == nil || s.conn == nil || s.stopping || a.Attempt != "" || a.UpdatingRules {
		return nil
	}
	if slices.Equal(a.Rules, s.rules) && !a.RetryRules {
		return nil
	}
	if a.cancelCheck != nil {
		a.cancelCheck()
	}
	s.sentRules = slices.Clone(a.Rules)
	s.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	err := json.NewEncoder(s.conn).Encode(tunnel.Request{Update: true, Rules: s.sentRules, AllowIPv6: s.allowIPv6})
	a.UpdatingRules, a.RetryRules = err == nil, err != nil
	a.updatePending()
	if err != nil {
		return errors.New("Список сохранён. Не удалось передать изменения сетевому модулю.")
	}
	return nil
}

func (a *App) rulesResult(ok bool) {
	s := a.session
	a.UpdatingRules, a.RetryRules = false, !ok
	if ok {
		s.rules = s.sentRules
	}
	s.sentRules = nil
	a.updatePending()
	if ok {
		_ = a.syncRules()
	}
}
func (a *App) profile(id string) int {
	return slices.IndexFunc(a.Profiles, func(p Profile) bool { return p.ID == id })
}
func (a *App) action(q request) error {
	next := a.Settings
	switch q.Action {
	case "state":
		a.Login = getLogin()
		return nil
	case "moduleStatus", "installModule", "removeModule":
		if runtime.GOOS != "windows" {
			return control.Denied
		}
		if q.Action == "moduleStatus" {
			if state := windowsModuleState(); state != "ready" || a.WindowsModule != "failed" {
				a.WindowsModule = state
			}
			return nil
		}
		if a.session != nil || a.Monitoring {
			return errors.New("Сначала отключите VPN и завершите проверку профиля.")
		}
		remove := q.Action == "removeModule"
		err := changeWindowsModule(remove)
		a.WindowsModule = windowsModuleState()
		if err != nil {
			if !remove && a.WindowsModule == "ready" {
				a.WindowsModule = "failed"
			}
			return err
		}
		if (remove && a.WindowsModule != "absent") || (!remove && a.WindowsModule != "ready") {
			return errors.New("Проверьте состояние службы RouteVPN и повторите попытку.")
		}
		a.Message = ""
		return nil
	case "inspect", "ssh", "testProfile":
		if a.Monitoring {
			return nil
		}
		running := a.session
		selected := a.Selected
		if q.Action == "testProfile" {
			i := a.profile(selected)
			if !a.ProfileTest || running != nil || i < 0 || a.Profiles[i].Kind != "VLESS" {
				return errors.New("Выберите профиль VLESS при отключённом VPN.")
			}
		}
		rules := a.Rules
		allowIPv6 := a.AllowIPv6
		live := running != nil && !running.stopping && (a.Status == "online" || a.Status == "conflict" || a.Status == "offline")
		if q.Action == "ssh" && !live {
			a.Report = "Сначала подключите RouteVPN."
			return nil
		}
		if live {
			rules = running.rules
			allowIPv6 = running.allowIPv6
		}
		ctx, cancel := context.WithCancel(context.Background())
		a.cancelCheck = cancel
		a.Monitoring = true
		a.Report = ""
		go func() {
			defer cancel()
			var result string
			if q.Action == "testProfile" {
				result = runProfileCheck(ctx, selected, allowIPv6)
			} else if q.Action == "ssh" {
				result = tunnel.CheckSSH(ctx, q.Value, q.Port, rules, allowIPv6)
			} else {
				result = tunnel.Inspect(q.Value, rules, live, allowIPv6)
			}
			a.Lock()
			defer a.Unlock()
			a.cancelCheck = nil
			a.Monitoring = false
			if a.session != running || ctx.Err() != nil || q.Action == "testProfile" && (a.Selected != selected || a.AllowIPv6 != allowIPv6) {
				a.Report = "Состояние VPN изменилось. Проверьте ещё раз."
			} else {
				a.Report = result
			}
		}()
		return nil
	case "cancelCheck":
		if a.cancelCheck != nil {
			a.cancelCheck()
		}
		return nil
	case "add", "edit":
		index := -1
		if q.Action == "edit" {
			index = a.profile(q.ID)
			if index < 0 || q.ID != a.Selected {
				return errors.New("Выберите профиль заново.")
			}
			if q.Value == "" {
				name := tunnel.Name(q.Name)
				if name == "" {
					return errors.New("Введите название профиля.")
				}
				next.Profiles = slices.Clone(next.Profiles)
				next.Profiles[index].Name = name
				return a.save(next)
			}
		}
		if a.session != nil || a.Monitoring {
			return busy
		}
		if len(q.Value) > 65536 || strings.ContainsRune(q.Value, 0) {
			return errors.New("Проверьте содержимое профиля. Максимальный размер 64 КБ.")
		}
		p, e := tunnel.Parse(q.Value)
		if e != nil {
			return e
		}
		name := tunnel.Name(q.Name)
		if name == "" {
			name = p.Name
		}
		id := control.Token()
		if e := putSecret(id, q.Value); e != nil {
			return secretError
		}
		item := Profile{ID: id, Name: name, Kind: p.Kind, Server: p.Server}
		next.Profiles = slices.Clone(next.Profiles)
		if index < 0 {
			next.Profiles = append(next.Profiles, item)
		} else {
			item.Disabled = next.Profiles[index].Disabled
			next.Profiles[index] = item
		}
		old := a.Settings
		next.Selected = id
		if e := a.save(next); e != nil {
			deleteSecret(id)
			return e
		}
		if index >= 0 && deleteSecret(q.ID) != nil {
			if a.save(old) == nil {
				_ = deleteSecret(id)
			}
			return secretError
		}
		a.Message = ""
		return nil
	case "active":
		if a.session != nil {
			return busy
		}
		i := a.profile(q.ID)
		if i < 0 || q.ID != a.Selected || (q.Value != "yes" && q.Value != "no") {
			return errors.New("Выберите профиль заново.")
		}
		next.Profiles = slices.Clone(a.Profiles)
		next.Profiles[i].Disabled = q.Value == "no"
		if err := a.save(next); err != nil {
			return err
		}
		a.Message = ""
		return nil
	case "remove", "select":
		if a.session != nil {
			return busy
		}
		i := a.profile(q.Value)
		if i < 0 {
			return errors.New("Профиль не найден.")
		}
		if q.Action == "select" {
			next.Selected = q.Value
		} else {
			next.Profiles = slices.Delete(slices.Clone(a.Profiles), i, i+1)
			if len(next.Profiles) == 0 {
				next.Auto = false
				next.Selected = ""
			} else if q.Value == a.Selected {
				next.Selected = next.Profiles[0].ID
			}
		}
		old := a.Settings
		if e := a.save(next); e != nil {
			return e
		}
		if q.Action == "remove" && deleteSecret(q.Value) != nil {
			a.save(old)
			return secretError
		}
		a.Message = ""
		return nil
	case "login":
		err := setLogin(q.Value == "yes")
		a.Login = getLogin()
		return err
	case "ipv4":
		next.AllowIPv6 = q.Value == "no"
	case "auto":
		next.Auto = q.Value == "yes" && len(next.Profiles) > 0
	case "rules":
		a.RefreshMessage = ""
		values, e := tunnel.Rules(q.Rules)
		if e != nil {
			return e
		}
		next.Rules = values
		if err := a.save(next); err != nil {
			return err
		}
		return a.syncRules()
	case "refresh":
		s := a.session
		if s == nil || s.conn == nil || s.stopping || a.Status != "online" || a.UpdatingRules || a.RetryRules || a.Refreshing {
			return busy
		}
		s.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
		if err := json.NewEncoder(s.conn).Encode(tunnel.Request{Refresh: true}); err != nil {
			return errors.New("Не удалось обновить маршруты")
		}
		a.Refreshing = true
		a.RefreshMessage = ""
		return nil
	case "connect":
		return a.connect()
	case "stop":
		a.disconnect()
		return nil
	case "apply":
		if a.session == nil || a.session.conn == nil || a.session.stopping || a.Attempt != "" {
			return busy
		}
		if a.UpdatingRules {
			return nil
		}
		if a.RetryRules || a.AllowIPv6 == a.session.allowIPv6 {
			return a.syncRules()
		}
		if e := a.session.profile.ValidateMode(a.AllowIPv6); e != nil {
			return e
		}
		if a.cancelCheck != nil {
			a.cancelCheck()
		}
		if e := a.session.send("", a.Rules, a.AllowIPv6, false); e != nil {
			a.disconnect()
			return control.Denied
		}
		a.Pending = false
		a.Status = "starting"
		a.Message = ""
		a.Since = 0
		return nil
	case "account":
		openAccount()
		return nil
	default:
		return errors.New("Команда недоступна.")
	}
	return a.save(next)
}

func dispatch(input string) string {
	var q request
	if len(input) > 2048*1024 || json.Unmarshal([]byte(input), &q) != nil || q.Token != nonce {
		return "{}"
	}
	app.Lock()
	defer app.Unlock()
	var r reply
	if q.Action == "extractRules" {
		values, err := tunnel.ExtractRules(q.Value)
		if err != nil {
			r.Error = err.Error()
		} else {
			r.Extracted = values
		}
	} else if q.Action == "profileText" {
		// Never include key material in State or in polling responses.
		if app.session != nil || app.Monitoring || q.ID != app.Selected || app.profile(q.ID) < 0 {
			r.Error = busy.Error()
		} else if value, e := readSecret(q.ID); e != nil {
			r.Error = secretError.Error()
		} else {
			r.ProfileText = value
		}
	} else if e := app.action(q); e != nil {
		r.Error = e.Error()
		var problem *tunnel.RuleError
		if errors.As(e, &problem) {
			r.ErrorLine = problem.Line
		}
	}
	r.State = app.State
	// Only translate the outgoing copy, never saved settings, keys or profile names.
	r.Error = locale.Current.Message(r.Error)
	r.State.Report = locale.Current.Message(r.State.Report)
	r.State.Message = locale.Current.Message(r.State.Message)
	r.State.RefreshMessage = locale.Current.Message(r.State.RefreshMessage)
	b, _ := json.Marshal(r)
	return string(b)
}

func (s *session) send(raw string, rules []string, allowIPv6, next bool) error {
	s.allowIPv6 = allowIPv6
	s.rules = slices.Clone(rules)
	s.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return json.NewEncoder(s.conn).Encode(tunnel.Request{Profile: raw, Rules: rules, AllowIPv6: allowIPv6, Update: raw == "", Next: next})
}

func (a *App) activeProfiles() []Profile {
	var candidates []Profile
	if start := a.profile(a.Selected); start >= 0 {
		for i := range a.Profiles {
			p := a.Profiles[(start+i)%len(a.Profiles)]
			if !p.Disabled {
				candidates = append(candidates, p)
			}
		}
	}
	return candidates
}

func (a *App) connect() error {
	if a.session != nil {
		return nil
	}
	if a.cancelCheck != nil {
		a.cancelCheck()
	}
	if a.profile(a.Selected) < 0 {
		return errors.New("Сначала добавьте профиль.")
	}
	candidates := a.activeProfiles()
	if len(candidates) == 0 {
		return errors.New("Включите хотя бы один профиль.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{cancel: cancel, done: make(chan struct{}), rules: slices.Clone(a.Rules), allowIPv6: a.AllowIPv6}
	a.session = s
	a.Status = "authorizing"
	a.Message = ""
	a.Since = 0
	go a.run(ctx, s, candidates)
	return nil
}
func (a *App) disconnect() {
	s := a.session
	if s == nil || s.stopping {
		return
	}
	s.stopping = true
	if a.cancelCheck != nil {
		a.cancelCheck()
	}
	a.Status = "stopping"
	a.Attempt = ""
	a.Message = ""
	s.cancel()
	if s.conn != nil {
		s.conn.SetDeadline(time.Now().Add(7 * time.Second))
		if _, e := s.conn.Write([]byte("{}\n")); e != nil {
			s.conn.Close()
		}
	}
}

func (a *App) run(ctx context.Context, s *session, candidates []Profile) {
	message := "Сетевой модуль завершил работу. Подключитесь заново."
	defer func() {
		s.cancel()
		a.Lock()
		defer a.Unlock()
		if s.conn != nil {
			s.conn.Close()
		}
		if a.cancelCheck != nil {
			a.cancelCheck()
		}
		a.session = nil
		a.UpdatingRules, a.RetryRules = false, false
		a.Refreshing, a.RefreshMessage = false, ""
		a.Pending = false
		a.Since = 0
		a.Status = "off"
		a.Attempt = ""
		if !s.stopping {
			a.Message = message
		}
		close(s.done)
	}()
	if tunnel.OtherTunnel() {
		message = "Другой VPN уже управляет маршрутами. Отключите его перед запуском RouteVPN."
		return
	}
	message = a.runProfiles(ctx, s, candidates, readSecret, control.Open)
}

const exhausted = "За два круга подключиться не удалось. VPN выключен."

// Candidates contain only metadata. Open secrets per attempt and keep one
// authenticated agent connection until the user disconnects or all tries fail.
func (a *App) runProfiles(ctx context.Context, s *session, candidates []Profile,
	secret func(string) (string, error), open func(context.Context) (net.Conn, error)) string {
	const lost = "Сетевой модуль завершил работу. Подключитесь заново."
	var sc *bufio.Scanner
	var last string
	unreadable := make(map[string]bool)
attempts:
	for i := 0; i < 2*len(candidates); i++ {
		p := candidates[i%len(candidates)]
		a.Lock()
		if s.stopping || ctx.Err() != nil {
			a.Unlock()
			return ""
		}
		a.Attempt = fmt.Sprintf(locale.T("Круг %d/2 · %d из %d · %s"), i/len(candidates)+1, i%len(candidates)+1, len(candidates), p.Name)
		allow := s.allowIPv6
		a.Unlock()

		// A denied Keychain prompt should not reappear in the second round.
		if unreadable[p.ID] {
			last = secretError.Error()
			continue
		}
		raw, err := secret(p.ID)
		if err != nil {
			unreadable[p.ID] = true
			last = secretError.Error()
			continue
		}
		parsed, err := tunnel.Parse(raw)
		if err == nil {
			err = parsed.ValidateMode(allow)
		}
		if err != nil {
			last = err.Error()
			continue
		}
		if ctx.Err() != nil {
			return ""
		}
		next := sc != nil
		if !next {
			conn, err := open(ctx)
			if err != nil {
				return err.Error()
			}
			a.Lock()
			s.conn = conn
			a.Unlock()
			sc = bufio.NewScanner(conn)
		}
		a.Lock()
		if s.stopping || ctx.Err() != nil {
			a.Unlock()
			return ""
		}
		s.profile = tunnel.Profile{Server: parsed.Server}
		err = s.send(raw, a.Rules, allow, next)
		a.updatePending()
		a.Unlock()
		if err != nil {
			return lost
		}

		accepted := false
		for sc.Scan() {
			code := sc.Text()
			a.Lock()
			if s.stopping {
				a.Unlock()
				continue
			}
			if !accepted && strings.HasPrefix(code, "next-") {
				a.Unlock()
				switch code {
				case "next-conflict":
					last = "Проверьте системные маршруты и другие VPN."
				case "next-invalid":
					last = "Проверьте параметры профиля."
				case "next-failed":
					last = "Сетевой модуль не смог запустить туннель."
				default:
					last = "Нет ответа от example.org через VPN."
				}
				continue attempts
			}
			if code == "online" && !accepted {
				accepted = true
				a.Attempt = ""
				if a.Selected != p.ID {
					settings := a.Settings
					settings.Selected = p.ID
					if err := a.save(settings); err != nil {
						a.Unlock()
						return err.Error()
					}
				}
				_ = a.syncRules()
			}
			if strings.HasPrefix(code, "refresh-") {
				a.Refreshing = false
				a.RefreshMessage = refreshMessage(code)
			} else if code == "rules-ok" || code == "rules-error" {
				a.rulesResult(code == "rules-ok")
			} else if !a.connectionStatus(code) {
				a.Unlock()
				switch code {
				case "other":
					return "Обнаружен другой VPN. Отключите его и попробуйте снова."
				case "damaged":
					return control.Damaged.Error()
				case "dns-error":
					return "Не удалось настроить DNS для исключений. Подключитесь заново."
				case "invalid":
					return "Ядро отклонило параметры подключения. Проверьте профиль VPN."
				case "failed":
					return "Туннель не запустился. Отключите другие VPN и повторите подключение."
				default:
					return lost
				}
			}
			a.Unlock()
		}
		return lost
	}
	return strings.TrimSpace(exhausted + " " + last)
}

func profileReport(code string) string {
	switch code {
	case "online":
		return "VLESS-OK · Профиль работает без виртуального адаптера. Если после подключения возникает VPN-02, связь теряется при включении туннеля Windows. Сейчас VPN выключен."
	case "invalid":
		return "Проверьте ссылку VLESS и режим «Только IPv4»."
	}
	if message, ok := probeMessages[code]; ok {
		return "Проверка без виртуального адаптера. " + message
	}
	return "Не удалось проверить профиль. VPN выключен."
}

var probeMessages = map[string]string{
	"offline-local":      "VPN-01 · Сетевой модуль ещё не отвечает на этом компьютере. Если ошибка повторяется, перезапустите RouteVPN.",
	"offline-timeout":    "VPN-02 · Сетевой модуль не успел открыть соединение через VPN.",
	"offline-closed":     "VPN-03 · Сетевой модуль не открыл соединение через VPN. Ответ от контрольных сайтов не получен.",
	"offline-cert":       "VPN-04 · Не удалось проверить сертификат контрольного сайта. Проверьте дату и время на компьютере.",
	"offline-names":      "VPN-05 · Через VPN есть ответ по IP, но оба контрольных сайта недоступны по имени. Возможна проблема с DNS.",
	"offline-http":       "VPN-06 · Контрольный сайт ответил иначе, чем ожидалось. Соединение через VPN пока не подтверждено.",
	"offline-reality":    "VPN-07 · Проверка REALITY не прошла. Проверьте время на компьютере и актуальность ссылки VLESS.",
	"offline-forwarding": "VPN-08 · Ядро обнаружило пересылку IPv4 в Windows. Проверьте, включены ли мобильный хот-спот или общий доступ к интернету.",
	"offline-server":     "VPN-09 · Ядро не смогло установить TCP-соединение с сервером VLESS.",
	"offline-handshake":  "VPN-10 · Канал открыт, но не удалось завершить TLS с контрольным сайтом.",
	"offline-response":   "VPN-11 · TLS с контрольным сайтом установлен, но ответ HTTP не получен.",
}

// Only display locally defined messages. Clear the diagnostic on recovery,
// and keep the original start time when a successful check is repeated.
func refreshMessage(code string) string {
	switch code {
	case "refresh-1":
		return "Маршруты обновлены"
	case "refresh-2":
		return "Часть доменов не ответила"
	case "refresh-4":
		return "Поддомены обновятся при обращении"
	case "refresh-5":
		return "В списке нет доменов"
	case "refresh-6":
		return "Обновление отменено"
	default:
		return "Не удалось обновить маршруты"
	}
}

func (a *App) connectionStatus(code string) bool {
	if code == "starting" || code == "retrying" {
		a.Refreshing, a.RefreshMessage = false, ""
	}
	message, known := probeMessages[code]
	if known {
		code = "offline"
	}
	switch code {
	case "online":
		if a.Since == 0 {
			a.Since = time.Now().Unix()
		}
	case "starting", "retrying", "offline", "conflict":
		a.Since = 0
	default:
		return false
	}
	a.Status, a.Message = code, message
	return true
}
