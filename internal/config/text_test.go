package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// Why a setting is not taken is written in the language of now when the file is read: in
// English, no Japanese (Issue #46).
func TestTextsInEnglish(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[agent]\ncommand = [\"claude\", \"-p\"]\nauto_request = \"reply\"\n[ui]\neditor = \"vi\"\n[web_approval]\nenabled = true\n"), 0o600); err != nil {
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
	for _, s := range []string{cfg.AgentKeysUnused, cfg.AutoRequestRefused, cfg.EditorRefused, cfg.WebApprovalRefused} {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("not taken, in English: %q", s)
		}
	}
}
