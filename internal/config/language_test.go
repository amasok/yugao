package config

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/termsafe"
)

// [ui] language is auto by default, takes auto, ja, en and "" (openspec/changes/archive/2026-12-20-i18n/
// design-mechanism.md 2 章), and any other value is an error that names the key and the
// values it wants, terminal-safe.
func TestLoadUILanguage(t *testing.T) {
	writeConfig(t, "[ui]\ntheme = \"dark\"\n")
	cfg, err := Load(env.OS())
	if err != nil || cfg.UI.Language != "auto" {
		t.Fatalf("without language: %q, %v; want auto", cfg.UI.Language, err)
	}
	for _, v := range []string{"auto", "ja", "en", ""} {
		writeConfig(t, "[ui]\nlanguage = \""+v+"\"\n")
		cfg, err := Load(env.OS())
		if err != nil || cfg.UI.Language != v {
			t.Errorf("language %q: got %q, %v", v, cfg.UI.Language, err)
		}
	}
	for _, v := range []string{"fr", "JA", "ja_JP", "english", `fr\u001b]52;c;x\u0007`} { // (TOML's escapes: the value has the control characters)
		writeConfig(t, "[ui]\nlanguage = \""+v+"\"\n")
		_, err := Load(env.OS())
		if err == nil {
			t.Errorf("language %q: no error", v)
			continue
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "ui.language: unknown value ") || !strings.HasSuffix(msg, "(want auto, ja or en)") {
			t.Errorf("language %q: error %q", v, msg)
		}
		if !termsafe.Safe(msg) {
			t.Errorf("language %q: error is not terminal-safe: %q", v, msg)
		}
	}
	writeConfig(t, "[ui]\nlanguage = 1\n")
	if _, err := Load(env.OS()); err == nil {
		t.Error("language = 1: no error")
	}
}
