package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// Refused is written when the registration is loaded and keeps that language; the error of
// a repository that cannot be read keeps its type, and Japanese is as before.
func TestAttackRefusedAndRepoErrorLanguage(t *testing.T) {
	org := t.TempDir()
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	i18n.SetDefault(i18n.En)
	in, err := New(filepath.Join(org, "cfg"), org)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := in.Load()
	if err != nil {
		t.Fatal(err)
	}
	i18n.SetDefault(i18n.Ja)
	if reg.Refused == "" || i18n.HasJapanese(reg.Refused) {
		t.Errorf("Refused changed with the language: %q", reg.Refused)
	}
	reg2, err := in.Load()
	if err != nil || !i18n.HasJapanese(reg2.Refused) || !strings.Contains(reg2.Refused, "設定のフォルダ") {
		t.Errorf("Japanese Refused = %q, %v", reg2.Refused, err)
	}

	f, err := New(filepath.Join(t.TempDir(), "yugao"), org)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(org, "plain"), 0o700); err != nil {
		t.Fatal(err)
	}
	err = f.CheckRepo("plain")
	var re *RepoError
	if !errors.As(err, &re) {
		t.Fatalf("CheckRepo = %v", err)
	}
	if got := i18n.Message(i18n.Ja, err); !strings.Contains(got, "git のリポジトリではありません") {
		t.Errorf("Japanese = %q", got)
	}
	if got := i18n.Message(i18n.En, err); !strings.Contains(got, "not a git repository") {
		t.Errorf("English = %q", got)
	}
	if !errors.Is(f.CheckRepo("nothere"), ErrMissing) {
		t.Error("a missing repository is not ErrMissing")
	}
}
