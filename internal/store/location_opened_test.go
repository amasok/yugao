//go:build !windows

package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// yugao.db made a link to another repository's older store only for the moment SQLite
// opens it (#27): the Lstat checks before and after opening pass, and the file SQLite says
// it opened is found to be another one before anything is migrated in it.
func TestOpenInRepoRefusesFileSwappedWhileOpening(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	other := gitDirAt(t, 4)
	otherSum := sum(t, Path(other))
	db := Path(c)
	o := osOpening()
	o.open = func() {
		os.Rename(db, db+".orig")
		os.Symlink(Path(other), db)
	}
	// Put back as soon as the first connection is made, so that only the check of the file
	// SQLite opened can find it.
	o.still = func() {
		o.still = nil
		os.Remove(db)
		os.Rename(db+".orig", db)
	}
	if s, err := o.openRepoStore(bg, foundAt(c), false); !errors.Is(err, ErrSwapped) {
		if err == nil {
			s.Close()
		}
		t.Fatalf("err = %v, want ErrSwapped", err)
	}
	if sum(t, Path(other)) != otherSum {
		t.Error("the other store changed")
	}
	if _, err := os.Lstat(filepath.Join(other, DirName, BackupDir)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the other store got a copy")
	}
	// Put back, the store opens again.
	s, err := OpenInRepo(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

// The file a yugao.db made a link for the moment it is opened points to is neither made
// nor written before the check refuses it: the DSN does not make the file, and WAL is set
// only on a checked connection.
func TestOpenInRepoLeavesLinkTargetAlone(t *testing.T) {
	t.Parallel()
	// swap is an opening that makes c's yugao.db a link to target while SQLite opens it.
	swap := func(c, target string) *opening {
		db := Path(c)
		o := osOpening()
		o.open = func() {
			os.Rename(db, db+".orig")
			os.Symlink(target, db)
		}
		o.still = func() {
			o.still = nil
			os.Remove(db)
			os.Rename(db+".orig", db)
		}
		return o
	}
	t.Run("not there", func(t *testing.T) {
		c := gitDir(t, true)
		target := filepath.Join(t.TempDir(), "made.db")
		if s, err := swap(c, target).openRepoStore(bg, foundAt(c), false); err == nil {
			s.Close()
			t.Fatal("opened")
		}
		if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the link's target was made (err = %v)", err)
		}
	})
	t.Run("rollback journal", func(t *testing.T) {
		c := gitDir(t, true)
		target := filepath.Join(t.TempDir(), "app.db")
		raw, err := sql.Open("sqlite", "file:"+target)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec("CREATE TABLE t (x)"); err != nil {
			t.Fatal(err)
		}
		raw.Close()
		before := sum(t, target)
		if s, err := swap(c, target).openRepoStore(bg, foundAt(c), false); err == nil {
			s.Close()
			t.Fatal("opened")
		}
		if sum(t, target) != before {
			t.Error("the link's target changed")
		}
		if _, err := os.Lstat(target + "-wal"); !errors.Is(err, os.ErrNotExist) {
			t.Error("the link's target got a -wal")
		}
	})
}

// sameOpened, the check every opener shares, takes only the file that was checked.
func TestSameOpenedTakesOnlyTheCheckedFile(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	other := gitDir(t, true)
	fi, err := os.Lstat(Path(c))
	if err != nil {
		t.Fatal(err)
	}
	if err := sameOpened(Path(c), fi); err != nil {
		t.Errorf("the checked file: %v", err)
	}
	link := filepath.Join(t.TempDir(), "link.db")
	if err := os.Symlink(Path(c), link); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"another file": Path(other),
		"a link":       link,
		"not there":    Path(c) + ".gone",
		"no name":      "",
		"relative":     "yugao.db",
	} {
		if err := sameOpened(path, fi); !errors.Is(err, ErrSwapped) {
			t.Errorf("%s: err = %v, want ErrSwapped", name, err)
		}
	}
}
