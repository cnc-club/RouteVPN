package main

import (
	"regexp"
	"strings"
	"testing"

	"routevpn/internal/locale"
)

func TestWindowLanguages(t *testing.T) {
	saved := locale.Current
	defer func() { locale.Current = saved }()
	cyrillic := regexp.MustCompile("[А-Яа-яЁё]")
	for _, tag := range []string{"ru", "en", "zh", "es", "pt"} {
		locale.Current = locale.New(tag)
		page := windowHTML("1.0", "01.01.2026")
		if !strings.Contains(page, "<html lang=\""+tag+"\">") || !strings.Contains(page, locale.T("Подключить")) {
			t.Errorf("language or labels missing for %s", tag)
		}
		if strings.Contains(page, "i18n:") || strings.Contains(page, ":i18n") || strings.Contains(page, "__TOKEN__") {
			t.Errorf("unexpanded token in %s", tag)
		}
		if tag != "ru" {
			for _, line := range strings.Split(page, "\n") {
				if cyrillic.MatchString(line) {
					t.Errorf("untranslated text in %s at %.150s", tag, line)
				}
			}
		}
	}
}
