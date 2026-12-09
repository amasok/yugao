package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// The errors of the registration are written in the language of whoever shows them, and
// what is kept (Refused, the file's header) in the language of now (Issue #46).
func TestTextsInEnglish(t *testing.T) {
	org := t.TempDir()
	f, err := New(filepath.Join(t.TempDir(), "yugao"), org)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(org, "plain"), 0o700); err != nil {
		t.Fatal(err)
	}
	notGit := f.CheckRepo("plain")
	var re *RepoError
	if !errors.As(notGit, &re) {
		t.Fatalf("CheckRepo = %v", notGit)
	}
	errs := []error{notGit, f.CheckRepo("a/b"), ErrMissing, errSwapped,
		f.Add([]Repo{{Name: "x", GitHub: "not a name"}})}
	for _, err := range errs {
		if err == nil {
			t.Fatal("no error")
		}
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) {
			t.Errorf("English %q (Japanese %q)", en, ja)
		}
		if !i18n.HasJapanese(ja) {
			t.Errorf("Japanese %q", ja)
		}
	}

	withLang(t, i18n.En)
	if err := f.Add([]Repo{{Name: "x"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(f.dir, FoldersFile))
	if err != nil {
		t.Fatal(err)
	}
	if i18n.HasJapanese(string(b)) || !strings.HasPrefix(string(b), "# yugao rewrites") {
		t.Errorf("folders.toml in English:\n%s", b)
	}
	// The settings' folder inside the folder: refused, in English.
	in, err := New(filepath.Join(org, "cfg"), org)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := in.Load()
	if err != nil || reg.Refused == "" || i18n.HasJapanese(reg.Refused) {
		t.Errorf("Load = %+v, %v", reg, err)
	}
}
