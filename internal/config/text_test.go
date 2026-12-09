package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
)

// The Japanese checks of [agent] are pairs (Issue #46): in English, no Japanese. Why a
// setting is not taken is written in the language of now when the file is read.
func TestTextsInEnglish(t *testing.T) {
	bad := []settings.AgentConfig{
		{Command: []string{"x"}, ExchangeDir: "/tmp/x"},
		{ExchangeDir: "rel"},
		{Command: []string{"x"}, Timeout: "soon"},
		{Command: []string{"x"}, Timeout: "1h1000m"},
		{Command: []string{}},
		{Command: []string{"a/b"}},
		{Command: []string{"sbx", "exec", "-t", "x"}},
		{Command: []string{"sbx", "exec", "x"}},
	}
	for _, a := range bad {
		err := validateAgent(a)
		if err == nil {
			t.Fatalf("%+v: no error", a)
		}
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) {
			t.Errorf("%+v: English %q (Japanese %q)", a, en, ja)
		}
		if !i18n.HasJapanese(ja) {
			t.Errorf("%+v: Japanese %q", a, ja)
		}
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[agent]\ncommand = [\"claude\", \"-p\"]\n[ui]\neditor = \"vi\"\n[web_approval]\nenabled = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{cfg.AgentRefused, cfg.EditorRefused, cfg.WebApprovalRefused} {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("refused in English: %q", s)
		}
	}
}
