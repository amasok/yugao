//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The store of a bare repository (.bare, name.git: openspec/changes/archive/2026-12-14-ghq-anywhere
// design-bare.md 4.2) opens like a .git's, and what is wrong with it is told with the git
// folder's own name, not ".git".
func TestOpenExistingBareNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{".bare", "proj.git"} {
		t.Run(name, func(t *testing.T) {
			c := filepath.Join(common(t), name)
			if err := os.Mkdir(c, 0o755); err != nil {
				t.Fatal(err)
			}
			// No store yet: ErrNoData, as for a .git.
			if _, err := OpenExisting(bg, foundAt(c)); !errors.Is(err, ErrNoData) {
				t.Fatalf("OpenExisting(empty) = %v", err)
			}
			s, err := OpenInRepo(bg, foundAt(c))
			if err != nil {
				t.Fatal(err)
			}
			s.Close()
			os.RemoveAll(filepath.Join(c, DirName, BackupDir))
			s, err = OpenExisting(bg, foundAt(c))
			if err != nil {
				t.Fatalf("OpenExisting = %v", err)
			}
			s.Close()

			// commondir: told as <name>/commondir.
			if err := os.WriteFile(filepath.Join(c, "commondir"), []byte("..\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var pe *PlaceError
			if _, err := OpenExisting(bg, foundAt(c)); !errors.As(err, &pe) || pe.Path != name+"/commondir" {
				t.Errorf("OpenExisting(commondir) = %v, want a PlaceError of %s/commondir", err, name)
			}
			os.Remove(filepath.Join(c, "commondir"))

			// yugao.db open to others: told as <name>/yugao/yugao.db.
			if err := os.Chmod(Path(c), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenExisting(bg, foundAt(c)); !errors.As(err, &pe) || pe.Path != name+"/"+DirName+"/"+FileName {
				t.Errorf("OpenExisting(0644) = %v, want a PlaceError of %s/%s/%s", err, name, DirName, FileName)
			}
		})
	}
	// A git folder that is missing is told by its name too.
	missing := filepath.Join(common(t), "gone.git")
	var pe *PlaceError
	if _, err := OpenExisting(bg, foundAt(missing)); !errors.As(err, &pe) || pe.Path != "gone.git" {
		t.Errorf("OpenExisting(missing) = %v", err)
	}
}
