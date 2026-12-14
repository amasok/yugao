//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// A store folder made a symbolic link is refused in English as in Japanese, with the reason
// told (#46: placeErr no longer reads the Japanese text of checkDir).
func TestSymlinkFolderRefusedInEnglish(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	c := gitDir(t, false)
	real := t.TempDir()
	if err := os.Symlink(real, filepath.Join(c, DirName)); err != nil {
		t.Fatal(err)
	}
	_, err := OpenExisting(bg, foundAt(c))
	var pe *PlaceError
	if !errors.As(err, &pe) || pe.why != tWhySymlink {
		t.Fatalf("OpenExisting = %v, want a PlaceError of a symbolic link", err)
	}
	noJapanese(t, "error", err.Error())
	if _, err := OpenInRepo(bg, foundAt(c)); err == nil {
		t.Fatal("OpenInRepo opened a linked folder")
	} else {
		noJapanese(t, "OpenInRepo", err.Error())
	}
}
