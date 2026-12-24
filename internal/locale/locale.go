// Package locale translates display strings only. Russian source strings remain
// stable identifiers. Network data, settings, secrets and protocol values do not
// pass through the translation layer.
package locale

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

//go:embed catalog.json
var data []byte

var codes = []string{"ru", "en", "zh", "es", "pt"}

type Catalog struct {
	Tag   string
	words map[string]string
}

// Default to the original language before the desktop entry point selects the
// user's locale. Headless helpers have no need to load UI resources.
var Current = Catalog{Tag: "ru"}

func T(text string) string { return Current.Text(text) }

func New(preferred string) Catalog {
	lang := strings.ToLower(strings.TrimSpace(preferred))
	if end := strings.IndexAny(lang, "-_.:@"); end >= 0 {
		lang = lang[:end]
	}
	index := 1
	for i, tag := range codes {
		if lang == tag {
			index = i
			break
		}
	}
	c := Catalog{Tag: codes[index], words: make(map[string]string)}
	var rows [][]string
	if err := json.Unmarshal(data, &rows); err != nil {
		panic(err)
	}
	for _, row := range rows {
		c.words[row[0]] = row[index]
	}
	return c
}

func (c Catalog) Text(key string) string {
	if value, ok := c.words[key]; ok {
		return value
	}
	return key
}

// Only static literals in the bundled UI are rendered here. Substitution runs
// before the nonce and version are inserted. No user HTML is evaluated.
var literal = regexp.MustCompile(`\[\[i18n:([^\]\n]+):i18n\]\]`)

func (c Catalog) UI(source string) string {
	return literal.ReplaceAllStringFunc(source, func(match string) string {
		key := strings.TrimSuffix(strings.TrimPrefix(match, "[[i18n:"), ":i18n]]")
		value := c.Text(key)
		if strings.ContainsAny(value, "<>\"'&\\\r\n") {
			return key
		}
		return value
	})
}

var line = regexp.MustCompile("^Строка ([0-9]+)\\. (.+)$")
var timing = regexp.MustCompile("^Сервер ответил по SSH за ([0-9]+) мс\\. Вход не выполнялся\\.$")
var ruleMatch = regexp.MustCompile("^([^ ]+) → напрямую по правилу «(.+)»\\.$")

// Message renders known diagnostic formats only. Dynamic values such as a
// domain or an interface name must never be run through a find-and-replace.
func (c Catalog) Message(text string) string {
	if text == "" || c.Tag == "ru" {
		return text
	}
	if s, ok := c.words[text]; ok {
		return s
	}
	if m := line.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		return fmt.Sprintf(c.Text("Строка %d. %s"), n, c.Text(m[2]))
	}
	if m := ruleMatch.FindStringSubmatch(text); m != nil {
		return fmt.Sprintf(c.Text("%s → напрямую по правилу «%s»."), m[1], m[2])
	}
	for _, prefix := range []string{"Проверка без виртуального адаптера.", "За два круга подключиться не удалось. VPN выключен."} {
		if rest, ok := strings.CutPrefix(text, prefix+" "); ok {
			return c.Text(prefix) + " " + c.Text(rest)
		}
	}
	if host, msg, ok := strings.Cut(text, " → "); ok && !strings.Contains(host, "\n") {
		return host + " " + c.Text("→ "+msg)
	}
	head, body, multi := strings.Cut(text, "\n")
	if !multi {
		return text
	}
	if port, route, ok := strings.Cut(head, " · "); ok && strings.HasPrefix(port, "TCP ") {
		if m := timing.FindStringSubmatch(body); m != nil {
			n, _ := strconv.Atoi(m[1])
			body = fmt.Sprintf(c.Text("Сервер ответил по SSH за %d мс. Вход не выполнялся."), n)
		} else {
			body = c.Text(body)
		}
		return port + " · " + c.Text(route) + "\n" + body
	}
	lines := strings.Split(body, "\n")
	for i, value := range lines {
		family, result, ok := strings.Cut(value, " → ")
		if !ok || (family != "IPv4" && family != "IPv6") {
			continue
		}
		translated := c.Text(result)
		for _, prefix := range []string{"напрямую по правилу «", "в обход RouteVPN через"} {
			if tail, ok := strings.CutPrefix(result, prefix); ok {
				translated = c.Text(prefix) + tail
			}
		}
		lines[i] = family + " → " + translated
	}
	return head + "\n" + strings.Join(lines, "\n")
}
