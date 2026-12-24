package locale

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

func TestCatalog(t *testing.T) {
	var rows [][]string
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatal(err)
	}
	formats := regexp.MustCompile("%[sd@]")
	seen := make(map[string]bool)
	for i, row := range rows {
		if len(row) != len(codes) {
			t.Fatalf("row %d has %d translations", i, len(row))
		}
		if seen[row[0]] {
			t.Fatalf("duplicate key %q", row[0])
		}
		seen[row[0]] = true
		arguments := strings.Join(formats.FindAllString(row[0], -1), " ")
		for n, value := range row {
			if strings.TrimSpace(value) == "" || arguments != strings.Join(formats.FindAllString(value, -1), " ") {
				t.Errorf("empty or invalid format in %s for %q", codes[n], row[0])
			}
		}
	}
}

func TestLanguages(t *testing.T) {
	for source, tag := range map[string]string{"ru_RU.UTF-8": "ru", "ru.UTF-8": "ru", "pt:en": "pt", "en-GB": "en", "zh-Hans-CN": "zh", "es-419": "es", "pt_BR": "pt", "fr": "en", "": "en"} {
		c := New(source)
		if c.Tag != tag {
			t.Errorf("%q selected %q", source, c.Tag)
		}
		if got := c.Text("example.org"); got != "example.org" {
			t.Errorf("unknown text became %q", got)
		}
	}
}

func TestMessages(t *testing.T) {
	c := New("en")
	for source, want := range map[string]string{
		"проверка.рф\nIPv4 → через RouteVPN\nIPv6 → отключён в RouteVPN": "проверка.рф\nIPv4 → via RouteVPN\nIPv6 → disabled in RouteVPN",
		"Профили.рф → напрямую по правилу «Профили.рф».":                 "Профили.рф → direct by rule «Профили.рф».",
		"Профили.рф": "Профили.рф",
		"За два круга подключиться не удалось. VPN выключен. Проверьте параметры профиля.": c.Text("За два круга подключиться не удалось. VPN выключен.") + " " + c.Text("Проверьте параметры профиля."),
		"Строка 9. Проверьте ссылку VLESS и режим «Только IPv4».":                          "Line 9. " + c.Text("Проверьте ссылку VLESS и режим «Только IPv4»."),
		"TCP 22 · через VPN\nСервер ответил по SSH за 17 мс. Вход не выполнялся.":          "TCP 22 · via VPN\nSSH response in 17 ms. No login attempted.",
		"пример.рф → напрямую по правилу «пример.рф».":                                     "пример.рф → direct by rule «пример.рф».",
	} {
		if got := c.Message(source); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := c.UI("[[i18n:Подключить:i18n]]"); got != "Connect" {
		t.Error(got)
	}
	c.words["Подключить"] = "<script>"
	if got := c.UI("[[i18n:Подключить:i18n]]"); got != "Подключить" {
		t.Error(got)
	}
}
