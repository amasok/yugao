package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
)

// The *Refused texts are written when the file is read: a later switch of the language
// does not change them, and Japanese is as before.
func TestAttackRefusedFixedAtRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	body := "[agent]\nauto_request = \"reply\"\n[ui]\neditor = \"vi\"\n[web_approval]\nenabled = true\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	ja, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if ja.AutoRequestRefused != "設定ファイルをほかの人が書けるので [agent] auto_request を使いません" ||
		ja.EditorRefused != "設定ファイルをほかの人が書けるので [ui] editor を使いません ($VISUAL・$EDITOR を使います)" ||
		ja.WebApprovalRefused != "設定ファイルをほかの人が書けるので [web_approval] enabled を使いません" {
		t.Errorf("Japanese refused texts changed: %q %q %q", ja.AutoRequestRefused, ja.EditorRefused, ja.WebApprovalRefused)
	}
	i18n.SetDefault(i18n.En)
	en, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	i18n.SetDefault(i18n.Ja)
	for _, s := range []string{en.AutoRequestRefused, en.EditorRefused, en.WebApprovalRefused} {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("English refused text %q", s)
		}
	}
	if en.Agent.AutoRequestMode() != settings.AutoRequestOff || en.UI.Editor != "" || en.WebApproval.Enabled {
		t.Errorf("refused settings were taken: %+v", en)
	}
}
