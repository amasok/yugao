package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// heldBusy is osOpening with a wait for the write lock that lasts until the test's
// deadline: a test of what opens at the same moment do (each migrated once, none
// refused), not of how long they wait, does not fail as busy when the machine's load
// makes one migration outlast busyTimeout (#149). TestAttackWriteLockHeld and
// TestBusyWait test busyTimeout itself.
func heldBusy(tb testing.TB) *opening {
	o := osOpening()
	o.busy = time.Hour
	if t, ok := tb.(interface{ Deadline() (time.Time, bool) }); ok {
		if dl, ok := t.Deadline(); ok {
			o.busy = max(time.Until(dl), busyTimeout)
		}
	}
	return o
}

// The wait for the write lock: busyTimeout, in the DSN and after a migration, unless a
// test set another (heldBusy).
func TestBusyWait(t *testing.T) {
	withMigrations(t, sample)
	if d := osOpening().busyWait(); d != busyTimeout {
		t.Errorf("busyWait = %v, want %v", d, busyTimeout)
	}
	if d := (*opening)(nil).busyWait(); d != busyTimeout {
		t.Errorf("busyWait of no opening = %v, want %v", d, busyTimeout)
	}
	held := osOpening()
	held.busy = 7 * time.Second
	for o, want := range map[*opening]int{osOpening(): int(busyTimeout / time.Millisecond), held: 7000} {
		s, err := o.openPath(context.Background(), filepath.Join(t.TempDir(), "s.db"))
		if err != nil {
			t.Fatal(err)
		}
		// Two connections at once: the one migrateWithin set back and a new one from the DSN.
		ctx := context.Background()
		c1, err := s.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		c2, err := s.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []*sql.Conn{c1, c2} {
			var got int
			if err := c.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&got); err != nil || got != want {
				t.Errorf("busy_timeout = %d (%v), want %d", got, err, want)
			}
		}
		c1.Close()
		c2.Close()
		s.Close()
	}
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
