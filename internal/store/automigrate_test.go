//go:build unix

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The copies looked at before a store is migrated unasked, and the migration that closes
// the store (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 3.1).

func entriesOf(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestMigrateFromGivesTheCopy(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 4)
	backup, err := MigrateFrom(bg, foundAt(c), 4)
	if err != nil {
		t.Fatal(err)
	}
	names := entriesOf(t, filepath.Join(c, DirName, BackupDir))
	if len(names) != 1 || names[0] != backup || !strings.HasPrefix(backup, "yugao-v4-") {
		t.Errorf("backup = %q, backups/ = %v", backup, names)
	}
	// Closed: it opens again, of this build's version.
	s, err := OpenExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	// As OpenMigrateFrom: not from another version.
	if _, err := MigrateFrom(bg, foundAt(c), 4); !errors.Is(err, ErrVersionChanged) {
		t.Errorf("again: err = %v, want ErrVersionChanged", err)
	}
}

func TestHasBackup(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 4)
	bk := filepath.Join(c, DirName, BackupDir)
	before := sum(t, Path(c))
	// None, and none is made by looking.
	if has, err := HasBackup(foundAt(c), 4); has || err != nil {
		t.Fatalf("no backups/: %v, %v", has, err)
	}
	if _, err := os.Lstat(bk); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("backups/ was made by looking")
	}
	if err := os.Mkdir(bk, 0o700); err != nil {
		t.Fatal(err)
	}
	if has, err := HasBackup(foundAt(c), 4); has || err != nil {
		t.Fatalf("empty backups/: %v, %v", has, err)
	}
	// Only a copy of that version counts: by its name, whatever is in it.
	for _, n := range []string{"yugao-v3-20260101T000000Z-aa.db", "yugao-v40-20260101T000000Z-aa.db", "notes.txt", "yugao-v4"} {
		if err := os.WriteFile(filepath.Join(bk, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if has, err := HasBackup(foundAt(c), 4); has || err != nil {
		t.Fatalf("copies of other versions: %v, %v", has, err)
	}
	if has, err := HasBackup(foundAt(c), 3); !has || err != nil {
		t.Errorf("version 3: %v, %v", has, err)
	}
	if err := os.WriteFile(filepath.Join(bk, "yugao-v4-cut-short"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if has, err := HasBackup(foundAt(c), 4); !has || err != nil {
		t.Errorf("a copy of version 4: %v, %v", has, err)
	}
	if sum(t, Path(c)) != before {
		t.Error("yugao.db changed by looking")
	}
}

// More names than are read: taken as a copy being there.
func TestHasBackupTooManyNames(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 4)
	bk := filepath.Join(c, DirName, BackupDir)
	if err := os.Mkdir(bk, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range maxBackupNames {
		if err := os.WriteFile(filepath.Join(bk, fmt.Sprintf("other-%d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if has, err := HasBackup(foundAt(c), 4); !has || err != nil {
		t.Errorf("%d names: %v, %v, want a copy", maxBackupNames, has, err)
	}
}

// What cannot be looked at is an error, not "no copy": a place that is refused, a
// backups/ that is no folder.
func TestAttackHasBackupRefuses(t *testing.T) {
	t.Parallel()
	t.Run("no store", func(t *testing.T) {
		c := gitDir(t, false)
		if _, err := HasBackup(foundAt(c), 4); !errors.Is(err, ErrNoData) {
			t.Errorf("err = %v, want ErrNoData", err)
		}
		if _, err := os.Lstat(filepath.Join(c, DirName)); !errors.Is(err, os.ErrNotExist) {
			t.Error("yugao/ was made by looking")
		}
	})
	t.Run("backups is a file", func(t *testing.T) {
		c := gitDirAt(t, 4)
		if err := os.WriteFile(filepath.Join(c, DirName, BackupDir), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if has, err := HasBackup(foundAt(c), 4); has || err == nil {
			t.Errorf("%v, %v, want an error", has, err)
		}
	})
	t.Run("backups is a link", func(t *testing.T) {
		c := gitDirAt(t, 4)
		// Elsewhere, a folder with a copy's name in it: not followed, neither as "a copy" nor
		// as "none".
		away := t.TempDir()
		if err := os.WriteFile(filepath.Join(away, "yugao-v4-x.db"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(away, filepath.Join(c, DirName, BackupDir)); err != nil {
			t.Skip("no symlinks here")
		}
		has, err := HasBackup(foundAt(c), 4)
		if has || err == nil {
			t.Errorf("%v, %v, want an error", has, err)
		}
		if err != nil && strings.Contains(err.Error(), away) {
			t.Errorf("the error names the place the link leads to: %v", err)
		}
	})
	t.Run("the store is a link", func(t *testing.T) {
		c, other := gitDirAt(t, 4), gitDirAt(t, 4)
		if err := os.Remove(Path(c)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(Path(other), Path(c)); err != nil {
			t.Skip("no symlinks here")
		}
		var pe *PlaceError
		if _, err := HasBackup(foundAt(c), 4); !errors.As(err, &pe) {
			t.Errorf("err = %v, want a PlaceError", err)
		}
	})
}
