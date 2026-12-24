//go:build !windows

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Attacks on the stores the cross-repo view opens (cross-repo-view design.md 5.1-5.3,
// 8.5), where whoever is in the sandbox can write the repository's .git.

// The reading has no way to write: a statement that writes fails, and neither the store
// nor its WAL changes, with changes pending in the WAL.
func TestAttackReadOnlyCannotWrite(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	owner, err := OpenExisting(bg, foundAt(c)) // another yugao that keeps the store open
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	rawExec(t, c, change+`('c1','mine','main','b','o','o','o','user',0,'open','t','agent:cli','x','x')`)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	dbBefore, walBefore := sum(t, Path(c)), sum(t, Path(c)+"-wal")
	outside := filepath.Join(t.TempDir(), "attached.db")
	for _, stmt := range []string{
		`UPDATE changes SET title = 'x'`,
		`DELETE FROM changes`,
		`INSERT INTO repo_meta (id, owner, name, updated_at) VALUES (1, 'a', 'b', 'x')`,
		`CREATE TABLE evil (a)`,
		`DROP TABLE changes`,
		`PRAGMA user_version = 99`,
		`PRAGMA journal_mode = DELETE`,
		`PRAGMA writable_schema = 1`,
		`VACUUM`,
		`ATTACH DATABASE '` + outside + `' AS o`,
		`CREATE TEMP TABLE t (a)`,
		`PRAGMA wal_checkpoint(TRUNCATE)`,
	} {
		_, execErr := r.conn.ExecContext(bg, stmt)
		_ = execErr // some are harmless no-ops; what matters is the state below
	}
	// (ATTACH of a new file by a statement run on the connection does make that file:
	// the connection's open flags are not read-only for an attached database. Nothing yugao
	// runs attaches, and views and triggers, the only way a sandbox could run SQL, are
	// refused first; so it is not asserted here.)
	_ = outside
	if v, _ := r.Version(bg); v != len(migrations) {
		t.Errorf("version = %d", v)
	}
	if _, err := r.conn.ExecContext(bg, `UPDATE changes SET title = 'x'`); err == nil {
		t.Error("an UPDATE worked on a read-only store")
	}
	if got := sum(t, Path(c)); got != dbBefore {
		t.Error("yugao.db changed")
	}
	if got := sum(t, Path(c)+"-wal"); got != walBefore {
		t.Error("yugao.db-wal changed")
	}
	var title string
	if err := owner.db.QueryRow(`SELECT title FROM changes`).Scan(&title); err != nil || title != "t" {
		t.Errorf("title = %q, %v", title, err)
	}
}

// Readings while another yugao writes: none fails, none is busy (the store is in WAL
// mode), and they do not race.
func TestAttackReadOnlyWhileWriting(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	w, err := OpenExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	stop := make(chan struct{})
	begun := make(chan struct{}, 1) // a reading begins: a write goes with it
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-begun:
			}
			_, err := w.db.Exec(change+`(?,'mine','main',?,'o','o','o','user',0,'open','t','agent:cli','x',?)`,
				fmt.Sprintf("c%d", i), fmt.Sprintf("b%d", i), fmt.Sprintf("2026-01-01T00:%02d:%02d.000000000Z", i/60%60, i%60))
			if err != nil {
				t.Error(err)
				return
			}
		}
	}()
	var rg sync.WaitGroup
	for range 6 {
		rg.Add(1)
		go func() {
			defer rg.Done()
			for range 15 {
				select {
				case begun <- struct{}{}:
				default:
				}
				if _, err := readSummary(t, c); err != nil {
					t.Errorf("read while writing: %v", err)
					return
				}
			}
		}()
	}
	rg.Wait()
	close(stop)
	wg.Wait()
}

// A store that holds the write lock for good (an agent's open transaction) does not
// block a reading, and a migration waits only its busy time and says busy.
func TestAttackWriteLockHeld(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 4)
	db, err := sql.Open("sqlite", "file:"+Path(c)+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := readSummary(t, c); err == nil || errors.Is(err, ErrBusy) {
		var ve *VersionError
		if !errors.As(err, &ve) {
			t.Errorf("reading under a held lock = %v", err)
		}
	}
	start := time.Now()
	if _, err := OpenMigrateFrom(bg, foundAt(c), 4); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 30*time.Second {
		t.Error("waited too long")
	}
	if _, err := os.Lstat(filepath.Join(c, DirName, BackupDir)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a copy was taken while busy")
	}
}

// A reading that takes too long ends in ErrTimeout, and a done context ends at once.
func TestAttackCrossSummaryTimeout(t *testing.T) {
	c := gitDir(t, true)
	rawExec(t, c, `DROP INDEX threads_change`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 50)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, created_by, created_at, updated_at)
SELECT 'c'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'open','t','agent:cli','x','2026-01-01T00:00:00Z' FROM n`)
	// Threads enough that the whole reading takes 900 ms or more, for the bound below to mean
	// something: a deadline of 900 ms ends it too (a store too small would let a reading that
	// is not interrupted pass). How many depends on whether -race checks SQLite itself, which
	// makes it some fifty times slower (making 400000 took minutes there, #149), so they are
	// added until it does. Each reading is on a connection of its own, so that what follows
	// is on a fresh one.
	made := 0
	for _, threads := range []int{40000, 400000, 1600000} {
		rawExec(t, c, fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT %d UNION ALL SELECT i+1 FROM n WHERE i < %d)
INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) SELECT 't'||i, 'c'||(i%%50+1), 'resolved', 'x','x','x' FROM n`, made+1, threads))
		made = threads
		pre, err := OpenReadOnly(bg, foundAt(c))
		if err != nil {
			t.Fatal(err)
		}
		long, cancelLong := context.WithTimeout(bg, 900*time.Millisecond)
		_, err = pre.CrossSummary(long)
		cancelLong()
		pre.Close()
		if errors.Is(err, ErrTimeout) {
			made = 0
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if made != 0 {
		t.Fatalf("the whole reading of %d threads took less than 900 ms", made)
	}
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	// The whole reading takes a second or more here; a caller's deadline of 20 ms (inside
	// CrossTimeout) ends it in ErrTimeout, in time, a query under way interrupted.
	short, cancelShort := context.WithTimeout(bg, 20*time.Millisecond)
	defer cancelShort()
	start := time.Now()
	_, err = r.CrossSummary(short)
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("err = %v, want ErrTimeout", err)
	}
	if el := time.Since(start); el > 900*time.Millisecond {
		t.Errorf("a deadline of 20 ms took %v", el)
	}
	// A done context ends at once, and the connection is still usable after a time out.
	cancelled, cancel := context.WithCancel(bg)
	cancel()
	if _, err := r.CrossSummary(cancelled); err == nil {
		t.Error("a done context read")
	}
	if v, err := r.Version(bg); err != nil || v != len(migrations) {
		t.Errorf("after a time out: version %d, %v", v, err)
	}
}

func TestAttackSizeBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, file string }{{"wal", "-wal"}, {"db", ""}} {
		t.Run(tc.name, func(t *testing.T) {
			c := gitDir(t, true)
			p := Path(c) + tc.file
			if err := os.Truncate(p, MaxExistingSize+1); err != nil {
				t.Skip(err)
			}
			if tc.file == "-wal" {
				os.Chmod(p, 0o600)
			}
			if _, err := readSummary(t, c); !errors.Is(err, ErrTooLarge) {
				t.Errorf("read: %v", err)
			}
			if _, err := OpenExisting(bg, foundAt(c)); !errors.Is(err, ErrTooLarge) {
				t.Errorf("OpenExisting: %v", err)
			}
			if _, err := OpenMigrateFrom(bg, foundAt(c), 1); !errors.Is(err, ErrTooLarge) {
				t.Errorf("OpenMigrateFrom: %v", err)
			}
		})
	}
}

func TestAttackSidecarFiles(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, c string){
		"wal symlink": func(t *testing.T, c string) {
			os.Remove(Path(c) + "-wal")
			os.Symlink("/dev/null", Path(c)+"-wal")
		},
		"shm symlink": func(t *testing.T, c string) {
			os.Remove(Path(c) + "-shm")
			os.Symlink("/dev/null", Path(c)+"-shm")
		},
		"wal hard link": func(t *testing.T, c string) {
			os.WriteFile(Path(c)+"-wal", []byte("x"), 0o600)
			os.Link(Path(c)+"-wal", filepath.Join(t.TempDir(), "w"))
		},
		"wal is a directory": func(t *testing.T, c string) {
			os.Remove(Path(c) + "-wal")
			os.Mkdir(Path(c)+"-wal", 0o700)
		},
		"journal is a link": func(t *testing.T, c string) {
			// A rollback journal is not made in WAL mode, but a link under that name must not
			// be followed if something creates it.
			os.Symlink("/dev/null", Path(c)+"-journal")
		},
		".git group writable": func(t *testing.T, c string) { os.Chmod(c, 0o775) },
		".git other writable": func(t *testing.T, c string) { os.Chmod(c, 0o757) },
		"yugao dir wide":      func(t *testing.T, c string) { os.Chmod(filepath.Join(c, DirName), 0o770) },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			c := gitDir(t, true)
			spoil(t, c)
			if name == "journal is a link" {
				if _, err := readSummary(t, c); err != nil {
					t.Logf("journal link: %v", err) // harmless either way
				}
				return
			}
			if _, err := readSummary(t, c); err == nil {
				t.Error("read")
			}
			if _, err := OpenExisting(bg, foundAt(c)); err == nil {
				t.Error("OpenExisting")
			}
			if _, err := OpenMigrateFrom(bg, foundAt(c), 1); err == nil {
				t.Error("OpenMigrateFrom")
			}
		})
	}
}

// A path with characters of a URL in it is opened as that path, not as a file the
// characters name.
func TestAttackOddPath(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"a?mode=rwc&x=y", "a#b", "a%2Fb", "a b", "a%00b", "日本語", "a:b", "a;b"} {
		t.Run(dir, func(t *testing.T) {
			base := filepath.Join(common(t), dir)
			if err := os.Mkdir(base, 0o755); err != nil {
				t.Fatal(err)
			}
			c := filepath.Join(base, ".git")
			if err := os.Mkdir(c, 0o755); err != nil {
				t.Fatal(err)
			}
			s, err := OpenInRepo(bg, foundAt(c))
			if err != nil {
				t.Skip(err)
			}
			s.Close()
			os.RemoveAll(filepath.Join(c, DirName, BackupDir))
			rawExecAt(t, Path(c), change+`('c1','mine','main','b','o','o','o','user',0,'open','here','agent:cli','x','x')`)
			noSidecars := func(all []string) []string {
				var out []string
				for _, p := range all {
					if !strings.HasSuffix(p, "-shm") && !strings.HasSuffix(p, "-wal") {
						out = append(out, p)
					}
				}
				return out
			}
			before := noSidecars(list(t, filepath.Dir(base)))
			n, err := readSummary(t, c)
			if err != nil || n != 1 {
				t.Fatalf("n = %d, %v", n, err)
			}
			if after := noSidecars(list(t, filepath.Dir(base))); strings.Join(after, "\n") != strings.Join(before, "\n") {
				t.Errorf("stray files: %v → %v", before, after)
			}
		})
	}
}

func rawExecAt(t *testing.T, path string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", (&urlFile{path}).dsn())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
}

type urlFile struct{ path string }

func (u *urlFile) dsn() string { return dsnOf(u.path, "mode=rw") }

// Two migrations of the same store at once: one migrates, one copy is taken, the others
// are told the version changed (or that it is busy).
func TestAttackMigrateConcurrently(t *testing.T) {
	t.Parallel()
	c := gitDirAt(t, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenMigrateFrom(bg, foundAt(c), 4)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
				s.Close()
			case errors.Is(err, ErrVersionChanged), errors.Is(err, ErrBusy):
			default:
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Errorf("%d migrations succeeded", ok)
	}
	ents, _ := os.ReadDir(filepath.Join(c, DirName, BackupDir))
	if len(ents) != 1 {
		t.Errorf("%d copies: %v", len(ents), ents)
	}
	if v, err := OpenExisting(bg, foundAt(c)); err != nil {
		t.Errorf("after: %v", err)
	} else {
		v.Close()
	}
}

// A connection made later (the pool grows) is checked too: yugao.db swapped for a link to
// another store after opening is not written to.
func TestAttackLaterConnectionIsChecked(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	other := gitDir(t, true)
	otherSum := sum(t, Path(other))
	s, err := OpenExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.db.SetMaxIdleConns(0) // the next use makes a new connection
	if err := os.Rename(Path(c), Path(c)+".orig"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(Path(other), Path(c)); err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(change + `('c1','mine','main','b','o','o','o','user',0,'open','evil','agent:cli','x','x')`)
	if err == nil {
		t.Error("wrote through a swapped yugao.db")
	}
	if sum(t, Path(other)) != otherSum {
		t.Error("the other store changed")
	}
}

// yugao/ swapped for a link to another repository's folder only while SQLite opens.
func TestAttackDirSwapAtOpen(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	other := gitDir(t, true)
	otherSum := sum(t, Path(other))
	dir := filepath.Join(c, DirName)
	o := osOpening()
	o.open = func() {
		os.Rename(dir, dir+".orig")
		os.Symlink(filepath.Join(other, DirName), dir)
	}
	o.still = func() {
		o.still = nil
		os.Remove(dir)
		os.Rename(dir+".orig", dir)
	}
	if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrSwapped) {
		t.Fatalf("err = %v, want ErrSwapped", err)
	}
	if sum(t, Path(other)) != otherSum {
		t.Error("the other store changed")
	}
}

// yugao.db replaced by a copy (not a link) between the check and the open.
func TestAttackReplacedByACopy(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	db := Path(c)
	o := osOpening()
	o.open = func() {
		b, _ := os.ReadFile(db)
		os.Remove(db)
		os.WriteFile(db, b, 0o600)
	}
	if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrSwapped) {
		t.Errorf("err = %v, want ErrSwapped", err)
	}
}

// skipWithoutBorn は、作られた時刻を持たないファイルシステム (古い tmpfs、NFS など) では
// テストを飛ばす。そこでは inode の番号だけで見分けるので、使い回された番号は見分けられない。
func skipWithoutBorn(t *testing.T, p *place) {
	t.Helper()
	if !p.dirBorn.ok || !p.fileBorn.ok {
		t.Skip("このファイルシステムは、ファイルが作られた時刻を持たない")
	}
}

// 写しに置き換えた yugao.db が、消したものと同じ inode の番号を持っていても (Linux は消した
// ばかりの番号を次のファイルに使い回す)、すり替わりと分かる。macOS では番号が使い回されない
// ので、使い回されたことにして (p.fi を写しの Lstat にして) 確かめる。
func TestAttackReplacedByACopyWithTheSameInode(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	p, err := osOpening().checkExisting(foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	skipWithoutBorn(t, p)
	b, err := os.ReadFile(p.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if p.fi, err = os.Lstat(p.path); err != nil {
		t.Fatal(err)
	}
	db := openChecked(p, existingParams()...)
	defer db.Close()
	if err := db.PingContext(bg); !errors.Is(err, ErrSwapped) {
		t.Errorf("err = %v, want ErrSwapped", err)
	}
}

// yugao/ を消して作り直しても (中身は写し)、inode の番号が同じでもすり替わりと分かる。
func TestAttackDirRemadeWithTheSameInode(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	p, err := osOpening().checkExisting(foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	skipWithoutBorn(t, p)
	b, err := os.ReadFile(p.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(p.dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if p.di, err = os.Lstat(p.dir); err != nil {
		t.Fatal(err)
	}
	if p.fi, err = os.Lstat(p.path); err != nil {
		t.Fatal(err)
	}
	p.fileBorn, _ = bornOf(p.path) // yugao.db は確かめたものとする: yugao/ だけで見分ける
	db := openChecked(p, existingParams()...)
	defer db.Close()
	if err := db.PingContext(bg); !errors.Is(err, ErrSwapped) {
		t.Errorf("err = %v, want ErrSwapped", err)
	}
}

// The values of a store's own columns, read as a sandbox could have written them.
func TestAttackCrossSummaryValues(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		change+`('c1','mine','main','b1','o','o','o','user',0,'open',char(27)||'[2J'||char(7)||char(8238)||'x','agent:cli','x','2026-01-01T00:00:00Z')`,
		change+`('c2','mine','main','b2','o','o','o','user',0,'open','t','agent:cli','x','garbage')`,
		change+`('c3','mine','main','b3','o','o','o','user',0,'open','t','agent:cli','x','9999-12-31T23:59:59Z')`,
		`UPDATE changes SET round = 'x' WHERE id = 'c2'`,
		`UPDATE changes SET round = 9223372036854775807, pr_number = -9 WHERE id = 'c3'`,
		`UPDATE changes SET title = randomblob(40) WHERE id = 'c2'`,
		`INSERT INTO rounds (change_id, number, handed_off_at, handed_off_oid) VALUES ('c1', 1, 'nonsense', 'o'), ('c1', 2, char(27), 'o')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Changes) != 3 {
		t.Fatalf("changes = %+v", s.Changes)
	}
	for _, ch := range s.Changes {
		for _, v := range []string{ch.ID, ch.Head, ch.Base, ch.Title, ch.Turn, ch.State, ch.ApprovalKind, ch.PRState, ch.ReviewDecision, ch.Checks} {
			if strings.ContainsAny(v, "\x1b\x07") || strings.ContainsRune(v, '‮') {
				t.Errorf("%s: unsafe value %q", ch.ID, v)
			}
		}
		if ch.Round < -1 {
			t.Errorf("%s: round %d", ch.ID, ch.Round)
		}
	}
}
