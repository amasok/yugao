package config

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/termsafe"
)

// Values next to the valid ones are refused (case, spaces, locale names, other types), and
// the error is the same shape each time; the default stays auto when [ui] is there without
// a language or absent.
func TestLanguageAttackValues(t *testing.T) {
	for _, v := range []string{"Auto", "AUTO", "Ja", "EN", " en", "en ", "en_US", "ja_JP.UTF-8", "japanese", "zh", "fr", "\\u0000", "en\\n", "ja\\u202e", "\\u001b[31m"} {
		writeConfig(t, "[ui]\nlanguage = \""+v+"\"\n")
		_, err := Load(env.OS())
		if err == nil {
			t.Errorf("language %q: no error", v)
			continue
		}
		if !strings.HasPrefix(err.Error(), "ui.language: unknown value ") || !termsafe.Safe(err.Error()) {
			t.Errorf("language %q: %q", v, err)
		}
	}
	for _, body := range []string{"[ui]\nlanguage = true\n", "[ui]\nlanguage = [\"en\"]\n", "[ui]\nlanguage = 0\n", "[ui.language]\nx = 1\n"} {
		writeConfig(t, body)
		if _, err := Load(env.OS()); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
	for _, body := range []string{"", "[ui]\n", "[ui]\neditor = \"vi\"\n", "[review]\nsend = \"submit\"\n"} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if err != nil || cfg.UI.Language != "auto" {
			t.Errorf("%q: language %q, %v; want auto", body, cfg.UI.Language, err)
		}
	}
	// the error says the key, so a user finds it whichever other key is also wrong
	writeConfig(t, "[ui]\ntheme = \"dark\"\nlanguage = \"fr\"\n")
	if _, err := Load(env.OS()); err == nil || !strings.Contains(err.Error(), "ui.language") {
		t.Errorf("theme ok + language fr: %v", err)
	}
}
