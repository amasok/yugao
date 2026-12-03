package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/storefile"
)

// newFile writes at path (which must not exist) the store Open makes of an empty path,
// copied from one made once for the migrations as they are now. A test of how a new store
// is made or migrated calls Open on an empty path instead.
func newFile(tb testing.TB, path string) {
	tb.Helper()
	sum := sha256.Sum256([]byte(strings.Join(migrations, "\x00")))
	storefile.Copy(tb, "store:"+hex.EncodeToString(sum[:]), path, func(path string) error {
		s, err := Open(context.Background(), path)
		if err != nil {
			return err
		}
		return s.Close()
	})
}

// openNew opens a new store at path (which must not exist) made by newFile. The store is
// closed when the test ends.
func openNew(tb testing.TB, path string) *Store {
	tb.Helper()
	newFile(tb, path)
	s, err := Open(context.Background(), path)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { s.Close() })
	return s
}

// A store copied by storefile opens at the same version as one Open makes.
func TestOpenNewFromTemplate(t *testing.T) {
	withMigrations(t, sample)
	dir := t.TempDir()
	a := openNew(t, filepath.Join(dir, "a.db"))
	b := openNew(t, filepath.Join(dir, "b.db"))
	if userVersion(t, a) != len(sample) || userVersion(t, b) != len(sample) {
		t.Errorf("versions = %d, %d", userVersion(t, a), userVersion(t, b))
	}
	if _, err := a.db.Exec("INSERT INTO notes(body) VALUES ('only in a')"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := b.db.QueryRow("SELECT count(*) FROM notes").Scan(&n); err != nil || n != 0 {
		t.Errorf("b sees %d rows of a, %v", n, err)
	}
}
