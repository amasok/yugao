//go:build !windows

package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every way of opening a repository's store checks the owner with the opening's uid, and
// leaves the store as it was when that is another user.
func TestOpeningUIDEveryDoorRefusesAnotherOwner(t *testing.T) {
	t.Parallel()
	doors := map[string]func(o *opening, c string) error{
		"openRepoStore": func(o *opening, c string) error {
			s, err := o.openRepoStore(bg, foundAt(c), false)
			if err == nil {
				s.Close()
			}
			return err
		},
		"openRepoStore fresh": func(o *opening, c string) error {
			s, err := o.openRepoStore(bg, foundAt(c), true)
			if err == nil {
				s.Close()
			}
			return err
		},
		"openExisting": func(o *opening, c string) error {
			s, err := o.openExisting(bg, foundAt(c))
			if err == nil {
				s.Close()
			}
			return err
		},
		"openMigrateFrom": func(o *opening, c string) error {
			s, err := o.openMigrateFrom(bg, foundAt(c), 0)
			if err == nil {
				s.Close()
			}
			return err
		},
		"openReadOnly": func(o *opening, c string) error {
			r, err := o.openReadOnly(bg, foundAt(c))
			if err == nil {
				r.Close()
			}
			return err
		},
	}
	for name, door := range doors {
		t.Run(name, func(t *testing.T) {
			c := gitDir(t, true)
			before := sum(t, Path(c))
			o := osOpening()
			o.uid++
			err := door(o, c)
			if err == nil {
				t.Fatal("opened another user's store")
			}
			if strings.Contains(name, "fresh") || name == "openRepoStore" {
				if !strings.Contains(err.Error(), "持ち主") {
					t.Errorf("err = %v, want the owner's", err)
				}
			}
			if sum(t, Path(c)) != before {
				t.Error("the other user's store was changed")
			}
			if _, err := os.Lstat(filepath.Join(c, DirName, BackupDir)); err == nil {
				t.Error("a backup was taken of the other user's store")
			}
		})
	}
}

// The same doors, with the user's own uid, are not refused for the owner.
func TestOpeningUIDOwnerIsNotRefused(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	s, err := osOpening().openExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	if s.o == nil || s.o.uid != os.Getuid() {
		t.Errorf("Store.o = %+v", s.o)
	}
	s.Close()
	r, err := osOpening().openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
}

// A Store with no opening (not made by an Open function) does not panic where a test's
// hook would have run: in the migration and in the backup.
func TestStoreWithoutOpeningDoesNotPanic(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 4)
	p, err := osOpening().checkExisting(foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	db := openChecked(p, existingParams()...)
	s := &Store{db: db, path: p.path, guard: true} // o is nil
	defer s.Close()
	if err := s.migrateFrom(bg, 4); err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, s); v != len(migrations) {
		t.Errorf("version = %d", v)
	}
	if _, err := s.backupNamed(bg, len(migrations)); err != nil {
		t.Errorf("backupNamed: %v", err)
	}
}
