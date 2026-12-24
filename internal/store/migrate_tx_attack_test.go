//go:build !windows

package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Attacks on the one-transaction migration of the cross view's way (#86): OpenMigrateFrom
// either reaches the last version or leaves the store as it was.

// schemaDump is every statement of the schema, in a stable order, with the version.
func schemaDump(t *testing.T, c string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+Path(c))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("SELECT name, coalesce(sql,'') FROM sqlite_schema ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := itoa(v) + "\n"
	for rows.Next() {
		var n, s string
		rows.Scan(&n, &s)
		out += n + ": " + s + "\n"
	}
	return out
}

func backupNames(t *testing.T, c string) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(c, DirName, BackupDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

// fkMigs is a store of two migrations (version 2) with a parent and a child, then a
// foreign-keys-off rebuild of the parent (3), then a plain one (4) that is made to fail.
func fkMigs(last string) []string {
	return []string{
		`CREATE TABLE parent (id INTEGER PRIMARY KEY, name TEXT NOT NULL);`,
		`CREATE TABLE child (id INTEGER PRIMARY KEY, pid INTEGER NOT NULL REFERENCES parent(id));
		 INSERT INTO parent VALUES (1, 'a'); INSERT INTO child VALUES (1, 1);`,
		fkOff + `CREATE TABLE parent_v2 (id INTEGER PRIMARY KEY, name TEXT NOT NULL, extra TEXT NOT NULL DEFAULT '');
		 INSERT INTO parent_v2 (id, name) SELECT id, name FROM parent;
		 DROP TABLE parent; ALTER TABLE parent_v2 RENAME TO parent;`,
		last,
	}
}

func TestAttackMigrateFromFailureAfterFKOffRestoresEverything(t *testing.T) {
	t.Parallel()
	all := fkMigs("CREATE TABLE broken (")
	good := fkMigs("CREATE TABLE ok (id INTEGER PRIMARY KEY);")
	c := gitDir(t, false)
	s, err := under(good[:2]).openRepoStore(bg, foundAt(c), false)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	os.RemoveAll(filepath.Join(c, DirName, BackupDir))
	before := schemaDump(t, c)

	_, err = under(all).openMigrateFrom(bg, foundAt(c), 2)
	var me *MigrateError
	if !errors.As(err, &me) || me.Reached != 2 || me.Step != 4 || !strings.HasPrefix(me.Backup, "yugao-v2-") {
		t.Fatalf("err = %#v, want MigrateError{Reached 2, Step 4, Backup yugao-v2-*}", err)
	}
	if after := schemaDump(t, c); after != before {
		t.Errorf("schema changed after a failure:\nbefore %s\nafter  %s", before, after)
	}
	if got := backupNames(t, c); len(got) != 1 || got[0] != me.Backup {
		t.Errorf("backups = %v, want [%s]", got, me.Backup)
	}
	// The data is still there, and the foreign keys work for a fresh open.
	s, err = under(good[:2]).openExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM child").Scan(&n); err != nil || n != 1 {
		t.Errorf("child rows = %d, %v", n, err)
	}
	if _, err := s.db.Exec("INSERT INTO child VALUES (2, 99)"); err == nil {
		t.Error("foreign keys are off on a connection of the store after the failure")
	}
}

func TestAttackMigrateFromFKViolationRollsBack(t *testing.T) {
	t.Parallel()
	good := fkMigs("CREATE TABLE ok (id INTEGER PRIMARY KEY);")
	c := gitDir(t, false)
	s, err := under(good[:2]).openRepoStore(bg, foundAt(c), false)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	os.RemoveAll(filepath.Join(c, DirName, BackupDir))
	// A child without its parent (written with the foreign keys off): the rebuild's check
	// of the foreign keys fails.
	rawExec(t, c, "INSERT INTO child VALUES (7, 4242)")
	before := schemaDump(t, c)

	_, err = under(good).openMigrateFrom(bg, foundAt(c), 2)
	var me *MigrateError
	if !errors.As(err, &me) || me.Reached != 2 || me.Step != 3 {
		t.Fatalf("err = %#v, want MigrateError{Reached 2, Step 3}", err)
	}
	if after := schemaDump(t, c); after != before {
		t.Errorf("schema changed:\nbefore %s\nafter  %s", before, after)
	}
}

// A step that fails at each position leaves the store at the version it was, and the
// copy is the only change.
func TestAttackMigrateFromFailureAtEveryStep(t *testing.T) {
	t.Parallel()
	const n = 5
	base := make([]string, n)
	for i := range base {
		base[i] = "CREATE TABLE t" + itoa(i) + " (id INTEGER PRIMARY KEY);"
	}
	for fail := 2; fail <= n; fail++ {
		t.Run(itoa(fail), func(t *testing.T) {
			c := gitDir(t, false)
			s, err := under(base[:1]).openRepoStore(bg, foundAt(c), false)
			if err != nil {
				t.Fatal(err)
			}
			s.Close()
			os.RemoveAll(filepath.Join(c, DirName, BackupDir))
			before := schemaDump(t, c)
			migs := append([]string{}, base...)
			migs[fail-1] = "CREATE TABLE broken ("
			_, err = under(migs).openMigrateFrom(bg, foundAt(c), 1)
			var me *MigrateError
			if !errors.As(err, &me) || me.Reached != 1 || me.Step != fail {
				t.Fatalf("err = %#v", err)
			}
			if after := schemaDump(t, c); after != before {
				t.Errorf("schema changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// A copy that cannot be made leaves the store as it was: backups/ is a file.
func TestAttackMigrateFromBackupFailureChangesNothing(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 3)
	if err := os.WriteFile(filepath.Join(c, DirName, BackupDir), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := schemaDump(t, c)
	called := false
	o := osOpening()
	o.migrateStep = func(int) { called = true }
	_, err := o.openMigrateFrom(bg, foundAt(c), 3)
	if !errors.Is(err, ErrBackup) {
		t.Fatalf("err = %v, want ErrBackup", err)
	}
	if called {
		t.Error("a migration ran without the copy")
	}
	if after := schemaDump(t, c); after != before {
		t.Error("the store changed though the copy failed")
	}
}

// The context cancelled in the middle puts the store back, whichever step it is at.
func TestAttackMigrateFromCancelPutsTheStoreBack(t *testing.T) {
	t.Parallel()
	if len(migrations) < 5 {
		t.Skip("needs two migrations after version 3")
	}
	for step := 4; step <= len(migrations); step++ {
		t.Run(itoa(step), func(t *testing.T) {
			c := gitDirAt(t, 3)
			before := schemaDump(t, c)
			ctx, cancel := context.WithCancel(bg)
			defer cancel()
			o := osOpening()
			o.migrateStep = func(v int) {
				if v == step {
					cancel()
				}
			}
			s, err := o.openMigrateFrom(ctx, foundAt(c), 3)
			if err == nil {
				// Cancelled after the last statement: the commit may still win. Then the
				// store is at the last version, never in between.
				defer s.Close()
				if v := userVersion(t, s); v != Version() {
					t.Fatalf("version = %d, want %d", v, Version())
				}
				return
			}
			if after := schemaDump(t, c); after != before {
				t.Errorf("cancel left the store changed (err %v):\nbefore %s\nafter  %s", err, before, after)
			}
			// The write lock is let go: another open can take it.
			s, err = OpenMigrateFrom(bg, foundAt(c), 3)
			if err != nil {
				t.Fatalf("after the cancel: %v", err)
			}
			s.Close()
		})
	}
}

// Many processes opening the store the usual way while the cross view migrates it: every
// one sees version 3 (before) or the last, and the only copy in backups/ is of version 3.
func TestAttackMigrateFromConcurrentOpensSeeNoMiddleVersion(t *testing.T) {
	t.Parallel()
	if len(migrations) < 5 {
		t.Skip("needs two migrations after version 3")
	}
	c := gitDirAt(t, 3)
	var wg sync.WaitGroup
	versions := make(chan int, 16)
	started := make(chan struct{})
	// The other opens wait for the migration as long as the test runs, whatever the load.
	held := heldBusy(t)
	o := osOpening()
	o.migrateStep = func(v int) {
		if v != 4 {
			return
		}
		close(started)
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// A plain reader (a sandbox's, a sqlite3 shell) sees the committed state.
				db, err := sql.Open("sqlite", "file:"+Path(c)+"?_pragma=busy_timeout(10000)")
				if err != nil {
					return
				}
				defer db.Close()
				var uv int
				if err := db.QueryRow("PRAGMA user_version").Scan(&uv); err == nil {
					versions <- uv
				}
				s, err := held.openRepoStore(bg, foundAt(c), false)
				if err != nil {
					t.Errorf("open: %v", err)
				} else {
					versions <- userVersion(t, s)
					s.Close()
				}
			}()
		}
	}
	s, err := o.openMigrateFrom(bg, foundAt(c), 3)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	<-started
	wg.Wait()
	close(versions)
	for v := range versions {
		if v != 3 && v != Version() {
			t.Errorf("a reader saw version %d", v)
		}
	}
	for _, b := range backupNames(t, c) {
		if !strings.HasPrefix(b, "yugao-v3-") {
			t.Errorf("backups/ has %s", b)
		}
	}
}

// Two cross views migrating the same store at once: one wins, the other is told the
// version changed (or busy), and the store is at the last version with one copy of 3.
func TestAttackMigrateFromTwiceAtOnce(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 3)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenMigrateFrom(bg, foundAt(c), 3)
			if err == nil {
				s.Close()
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrVersionChanged), errors.Is(err, ErrBusy):
		default:
			t.Errorf("err = %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d migrations succeeded (%v), want 1", ok, errs)
	}
	s, err := OpenExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if got := backupNames(t, c); len(got) != 1 {
		t.Errorf("backups = %v, want one copy", got)
	}
}

// A view or a trigger put in by a sandbox before the migration begins is refused with
// nothing copied or migrated, and one put in while it waits for the lock too.
func TestAttackMigrateFromRefusesTriggerAddedBeforeTheLock(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 3)
	rawExec(t, c, "CREATE VIEW sneaky AS SELECT 1")
	before := schemaDump(t, c)
	if _, err := OpenMigrateFrom(bg, foundAt(c), 3); !errors.Is(err, ErrShape) {
		t.Fatalf("err = %v, want ErrShape", err)
	}
	if schemaDump(t, c) != before {
		t.Error("the store changed")
	}
	if got := backupNames(t, c); len(got) != 0 {
		t.Errorf("a copy was taken: %v", got)
	}
}
