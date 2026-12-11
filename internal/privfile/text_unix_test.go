//go:build unix

package privfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The refusals of the shared folder are pairs, with the caller's name and advice in the
// same language (Issue #46).
func TestRefusalsInEnglish(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	git := outDir(t)
	if err := os.Mkdir(filepath.Join(git, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	var errs []error
	for _, p := range []string{file, "/", git, filepath.Join(t.TempDir(), "none")} {
		_, err := OpenDirAs(p, nil, exCalled, os.Getenv("HOME"))
		errs = append(errs, err)
	}
	errs = append(errs, ErrMoved)
	for _, err := range errs {
		if err == nil {
			t.Fatal("no error")
		}
		en, ja := i18n.Message(i18n.En, err), i18n.Message(i18n.Ja, err)
		if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
			t.Errorf("English %q, Japanese %q", en, ja)
		}
	}
	if got := i18n.Message(i18n.En, errs[1]); got != "the exchange folder cannot be /. make a folder only for it" {
		t.Errorf("English / = %q", got)
	}
	if !errors.Is(errs[3], os.ErrNotExist) {
		t.Errorf("a missing folder does not wrap its cause: %v", errs[3])
	}
}
