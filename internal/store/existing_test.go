//go:build !windows

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// The stores the cross-repo view opens without making them
// (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.1-5.3, 8.5).

var bg = context.Background()

// gitDir is a stand-in for a plain clone's .git (common's checks), with a store of the
// current version made by OpenInRepo when withStore.
func gitDir(t testing.TB, withStore bool) string {
	t.Helper()
	c := filepath.Join(common(t), ".git")
	if err := os.Mkdir(c, 0o755); err != nil {
		t.Fatal(err)
	}
	if withStore {
		s, err := OpenInRepo(bg, foundAt(c))
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
		os.RemoveAll(filepath.Join(c, DirName, BackupDir))
	}
	return c
}

// gitDirAt is gitDir with a store of version v (the first v migrations).
func gitDirAt(t *testing.T, v int) string {
	t.Helper()
	all := migrations
	c := gitDir(t, false)
	migrations = all[:min(v, len(all))]
	s, err := OpenInRepo(bg, foundAt(c))
	migrations = all
	if err != nil {
		t.Fatal(err)
	}
	if v > len(all) {
		if _, err := s.db.Exec("PRAGMA user_version = " + itoa(v)); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	// The copies taken while it was made are not the test's.
	if err := os.RemoveAll(filepath.Join(c, DirName, BackupDir)); err != nil {
		t.Fatal(err)
	}
	return c
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// rawExec runs stmts on the store at common through a plain connection (a sandbox's
// writes).
func rawExec(t testing.TB, c string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", rawDSN(c))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// rawDSN is the store at common for a plain connection that waits when the store is busy:
// the test's own readers open and close it at the same time, and one that recovers the WAL
// locks it (SQLITE_BUSY_RECOVERY, #127).
func rawDSN(c string) string { return "file:" + Path(c) + "?_pragma=busy_timeout(60000)" }

// busyCallback is SQLite's wait for a lock another holds (busy_timeout), for await.Blocked.
// By its name, not its state: it sleeps in Go on macOS, in a system call on Linux.
const busyCallback = "_sqliteDefaultBusyCallback("

// rawExec waits for a lock another connection holds, instead of failing.
func TestRawExecWaitsWhenBusy(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	db, err := sql.Open("sqlite", rawDSN(c)+"&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		await.Poll(func() bool { return await.Blocked(busyCallback, "store.rawExec(", "store.TestRawExecWaitsWhenBusy(") })
		tx.Rollback()
	}()
	rawExec(t, c, `CREATE TABLE waited (x)`)
	rawExecOne(t, c, `INSERT INTO waited VALUES (1)`)
}

func sum(t *testing.T, path string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

func list(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.Walk(dir, func(p string, _ os.FileInfo, err error) error {
		if err == nil {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func readSummary(t *testing.T, c string) (int, error) {
	t.Helper()
	return readSummaryWith(t, heldDeadline(t), c)
}

// heldDeadline is osOpening with a deadline of the readings that does not end on the
// machine's clock (it ends with the test's context): a test of what is read, not of the
// deadline, does not fail with ErrTimeout when the machine is loaded (#149). The deadline
// asked must still be CrossTimeout. TestCrossSummaryDeadline tests the deadline itself.
func heldDeadline(t *testing.T) *opening {
	o := osOpening()
	o.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		if d != CrossTimeout {
			t.Errorf("deadline asked = %v, want %v", d, CrossTimeout)
		}
		return context.WithCancel(ctx)
	}
	return o
}

// readSummaryWith is readSummary, the store opened with o (a test's hooks).
func readSummaryWith(t *testing.T, o *opening, c string) (int, error) {
	t.Helper()
	r, err := o.openReadOnly(bg, foundAt(c))
	if err != nil {
		return 0, err
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	return len(s.Changes), err
}

const change = `INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  created_by, created_at, updated_at) VALUES `

func TestReadOnlyNoDataMakesNothing(t *testing.T) {
	t.Parallel()
	c := gitDir(t, false)
	before := list(t, c)
	if _, err := readSummary(t, c); !errors.Is(err, ErrNoData) {
		t.Fatalf("err = %v, want ErrNoData", err)
	}
	if _, err := OpenExisting(bg, foundAt(c)); !errors.Is(err, ErrNoData) {
		t.Fatalf("OpenExisting = %v, want ErrNoData", err)
	}
	if after := list(t, c); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf(".git changed: %v → %v", before, after)
	}
	// yugao/ without yugao.db: no data either, and no file is made.
	if err := os.Mkdir(filepath.Join(c, DirName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := readSummary(t, c); !errors.Is(err, ErrNoData) {
		t.Fatalf("err = %v, want ErrNoData", err)
	}
	if _, err := os.Lstat(Path(c)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("yugao.db was made: %v", err)
	}
}

func TestReadOnlyOtherVersionsAreNotMigrated(t *testing.T) {
	for _, v := range []int{4, len(migrations) + 1} {
		c := gitDirAt(t, v)
		before := sum(t, Path(c))
		_, err := readSummary(t, c)
		var ve *VersionError
		if !errors.As(err, &ve) || ve.Have != v || ve.Older() != (v < len(migrations)) {
			t.Fatalf("v%d: err = %v", v, err)
		}
		if _, err := OpenExisting(bg, foundAt(c)); !errors.As(err, &ve) {
			t.Fatalf("v%d: OpenExisting = %v", v, err)
		}
		if sum(t, Path(c)) != before {
			t.Errorf("v%d: yugao.db changed", v)
		}
		if _, err := os.Lstat(filepath.Join(c, DirName, BackupDir)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("v%d: backups/ was made", v)
		}
	}
}

func TestCrossSummaryReadsTheLiveChanges(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return fmtTime(now.Add(d)) }
	rawExec(t, c,
		change+`('c1','mine','main','feat/a','o','o','o','user',2,'open','\x1b[2J● あなたの番','agent:cli','`+at(-time.Hour)+`','`+at(-time.Hour)+`')`,
		change+`('c2','mine','main','feat/b','o','o','o','agent',1,'published','B','agent:cli','`+at(-time.Minute)+`','`+at(-time.Minute)+`')`,
		change+`('c3','mine','main','feat/c','o','o','o','user',1,'closed','C','agent:cli','`+at(0)+`','`+at(0)+`')`,
		`UPDATE changes SET pr_number = 7 WHERE id = 'c2'`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES
  ('t1','c1','open','user:tui','x','x'), ('t2','c1','addressed','user:tui','x','x'), ('t3','c1','resolved','user:tui','x','x')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_awaiting, hold) VALUES
  ('g1','c2','open','github:a','x','x','github',1,'auto'), ('g2','c2','open','github:a','x','x','github',1,'hold'),
  ('g3','c2','open','github:a','x','x','github',1,'give')`,
		`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('c2',7,'PR_1','OPEN',0,'o','main','CHANGES_REQUESTED',NULL,NULL,'[]',
  '{"state":"FAILURE","items":[]}','[]','U','me',1,'`+at(-2*time.Minute)+`','`+at(-2*time.Minute)+`','')`,
		`INSERT INTO rounds (change_id, number, handed_off_at, handed_off_oid) VALUES ('c2',1,'`+at(-5*time.Minute)+`','o')`,
		`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES
  ('o1','c1','a1','publish_pr',1,'push_branch','{}','d','user:tui','x','U','me','failed','1','1'),
  ('o2','c1','a2','respond_pr',1,'push_branch','{}','d','user:tui','x','U','me','held','2','2'),
  ('o3','c1','a2','respond_pr',2,'reply_thread','{}','d','user:tui','x','U','me','pending','2','2')`,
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
	if len(s.Changes) != 2 || s.More != 0 || s.Changes[0].ID != "c2" || s.Changes[1].ID != "c1" {
		t.Fatalf("summary = %+v", s)
	}
	b, a := s.Changes[0], s.Changes[1]
	if b.PRNumber != 7 || b.Awaiting != 2 || b.PRState != "OPEN" || b.ReviewDecision != "CHANGES_REQUESTED" || b.Checks != "FAILURE" ||
		b.SyncedAt.IsZero() || b.HandedOffAt.IsZero() || b.Turn != "agent" || b.State != "published" {
		t.Errorf("c2 = %+v", b)
	}
	// The latest approval only (a2): its held and pending operations, not a1's failure.
	if a.Unresolved != 2 || a.ApprovalKind != "respond_pr" || a.OpsHeld != 1 || a.OpsPending != 1 || a.OpsFailed != 0 ||
		a.Round != 2 || a.Head != "feat/a" {
		t.Errorf("c1 = %+v", a)
	}
	if strings.Contains(a.Title, "\x1b") {
		t.Errorf("title = %q", a.Title)
	}
	// Nothing was written.
	if v, _ := r.Version(bg); v != len(migrations) {
		t.Errorf("version = %d", v)
	}
}

func TestCrossSummaryBoundsTheChanges(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	long := strings.Repeat("あ", 1000)
	rawExec(t, c, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 60)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  created_by, created_at, updated_at)
SELECT 'c'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'open','`+long+`','agent:cli','x', printf('2026-01-01T00:00:%02d.000000000Z', i) FROM n`)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Changes) != 50 || s.More != 10 || s.Changes[0].ID != "c60" {
		t.Fatalf("changes = %d, more = %d, first %s", len(s.Changes), s.More, s.Changes[0].ID)
	}
	if n := len([]rune(s.Changes[0].Title)); n != maxCrossText {
		t.Errorf("title = %d characters", n)
	}
}

func TestCrossSummaryLinkedPRs(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		change+`('c1','mine','main','feat/a','o','o','o','user',1,'published','A','agent:cli','1','1')`,
		change+`('c2','mine','main','feat/b','o','o','o','user',1,'closed','B','agent:cli','1','1')`,
		change+`('c3','theirs','main','feat/c','o','o','o','user',1,'open','C','agent:cli','1','1')`,
		`UPDATE changes SET pr_number = 10 WHERE id = 'c1'`,
		`UPDATE changes SET pr_number = 20 WHERE id = 'c2'`,
		`UPDATE changes SET pr_number = 30 WHERE id = 'c3'`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.CrossSummary(bg)
	r.Close()
	if err != nil {
		t.Fatal(err)
	}
	if s.LinkedFull || !s.Linked[10] || s.Linked[20] || !s.Linked[30] || len(s.Linked) != 2 {
		t.Fatalf("linked = %+v, full = %v", s.Linked, s.LinkedFull)
	}

	// 1000 distinct unclosed PR numbers stays not full; 1001 sets LinkedFull.
	c1000 := gitDir(t, true)
	rawExec(t, c1000, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 1000)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  pr_number, created_by, created_at, updated_at)
SELECT 'c'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'published','t', i, 'agent:cli','x','x' FROM n`)
	r1, err := heldDeadline(t).openReadOnly(bg, foundAt(c1000))
	if err != nil {
		t.Fatal(err)
	}
	s1, err := r1.CrossSummary(bg)
	r1.Close()
	if err != nil || s1.LinkedFull || len(s1.Linked) != 1000 {
		t.Fatalf("1000: len=%d full=%v err=%v", len(s1.Linked), s1.LinkedFull, err)
	}
	rawExec(t, c1000, change+`('c1001','mine','main','b1001','o','o','o','user',0,'published','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 1001 WHERE id = 'c1001'`)
	r2, err := heldDeadline(t).openReadOnly(bg, foundAt(c1000))
	if err != nil {
		t.Fatal(err)
	}
	s2, err := r2.CrossSummary(bg)
	r2.Close()
	if err != nil || !s2.LinkedFull {
		t.Fatalf("1001: full=%v err=%v", s2.LinkedFull, err)
	}
}

func TestReadOnlyRefusesSwappedOrWidePlaces(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, c string){
		"symlinked db": func(t *testing.T, c string) {
			other := gitDir(t, true)
			os.Remove(Path(c))
			if err := os.Symlink(Path(other), Path(c)); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked dir": func(t *testing.T, c string) {
			other := gitDir(t, true)
			os.RemoveAll(filepath.Join(c, DirName))
			if err := os.Symlink(filepath.Join(other, DirName), filepath.Join(c, DirName)); err != nil {
				t.Fatal(err)
			}
		},
		"wide db": func(t *testing.T, c string) {
			if err := os.Chmod(Path(c), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"hard link": func(t *testing.T, c string) {
			if err := os.Link(Path(c), filepath.Join(t.TempDir(), "other.db")); err != nil {
				t.Fatal(err)
			}
		},
		"commondir": func(t *testing.T, c string) {
			if err := os.WriteFile(filepath.Join(c, "commondir"), []byte("../elsewhere\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"view": func(t *testing.T, c string) {
			rawExec(t, c, `CREATE VIEW v AS SELECT 1`)
		},
		"trigger": func(t *testing.T, c string) {
			rawExec(t, c, `CREATE TRIGGER tr AFTER INSERT ON changes BEGIN DELETE FROM changes; END`)
		},
		"table as view": func(t *testing.T, c string) {
			rawExec(t, c, `DROP TABLE rounds`, `CREATE VIEW rounds AS SELECT 'x' change_id, 1 number, 'x' handed_off_at, NULL closed_by`)
		},
		"not a database": func(t *testing.T, c string) {
			os.Remove(Path(c) + "-wal")
			os.Remove(Path(c) + "-shm")
			if err := os.WriteFile(Path(c), []byte(strings.Repeat("garbage!", 1024)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			c := gitDir(t, true)
			spoil(t, c)
			mode, _ := os.Lstat(Path(c))
			if _, err := readSummary(t, c); err == nil {
				t.Fatal("read a spoiled store")
			}
			if _, err := OpenExisting(bg, foundAt(c)); err == nil {
				t.Fatal("OpenExisting opened a spoiled store")
			}
			if after, _ := os.Lstat(Path(c)); mode != nil && after != nil && after.Mode() != mode.Mode() {
				t.Errorf("mode changed: %v → %v", mode.Mode(), after.Mode())
			}
		})
	}
}

// A value over the connection's length limit is refused, not read whole.
func TestReadOnlyRefusesAHugeValue(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, change+`('c1','mine','main','b','o','o','o','user',0,'open', printf('%.*c', 3000000, 'x'),'agent:cli','x','x')`)
	if _, err := readSummary(t, c); !errors.Is(err, ErrTooBigValue) {
		t.Fatalf("err = %v, want ErrTooBigValue", err)
	}
}

// The read-only connection attaches no database (ATTACH would make the file).
func TestReadOnlyAttachesNothing(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	ro, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	made := filepath.Join(t.TempDir(), "made.db")
	if _, err := ro.conn.ExecContext(bg, "ATTACH DATABASE ? AS x", made); err == nil {
		t.Error("attached")
	}
	if _, err := os.Lstat(made); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("made %s: %v", made, err)
	}
}

func TestOpenExistingWritesAndChecksTriggersAgain(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	s, err := OpenExisting(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(bg, func(tx *Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	rawExec(t, c, `CREATE TRIGGER tr AFTER UPDATE ON changes BEGIN SELECT 1; END`)
	if err := s.Update(bg, func(tx *Tx) error { return nil }); !errors.Is(err, ErrShape) {
		t.Errorf("Update after a trigger was added = %v, want ErrShape", err)
	}
}

func TestOpenExistingRefusesARollbackJournal(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, `PRAGMA journal_mode = DELETE`)
	before := sum(t, Path(c))
	if _, err := OpenExisting(bg, foundAt(c)); !errors.Is(err, ErrShape) {
		t.Fatalf("err = %v, want ErrShape", err)
	}
	if sum(t, Path(c)) != before {
		t.Error("yugao.db changed")
	}
}

func TestOpenMigrateFrom(t *testing.T) {
	c := gitDirAt(t, 4)
	s, err := OpenMigrateFrom(bg, foundAt(c), 4)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != len(migrations) {
		t.Errorf("version = %d", v)
	}
	ents, _ := os.ReadDir(filepath.Join(c, DirName, BackupDir))
	if len(ents) != 1 || !strings.HasPrefix(ents[0].Name(), "yugao-v4-") {
		t.Errorf("backups = %v", ents)
	}
}

func TestOpenMigrateFromRefuses(t *testing.T) {
	t.Run("another version", func(t *testing.T) {
		c := gitDirAt(t, 3)
		before := sum(t, Path(c))
		if _, err := OpenMigrateFrom(bg, foundAt(c), 4); !errors.Is(err, ErrVersionChanged) {
			t.Fatalf("err = %v", err)
		}
		if sum(t, Path(c)) != before {
			t.Error("yugao.db changed")
		}
	})
	t.Run("already migrated", func(t *testing.T) {
		c := gitDir(t, true)
		if _, err := OpenMigrateFrom(bg, foundAt(c), 4); !errors.Is(err, ErrVersionChanged) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("trigger", func(t *testing.T) {
		c := gitDirAt(t, 4)
		rawExec(t, c, `CREATE TRIGGER tr AFTER INSERT ON changes BEGIN SELECT 1; END`)
		before := sum(t, Path(c))
		if _, err := OpenMigrateFrom(bg, foundAt(c), 4); !errors.Is(err, ErrShape) {
			t.Fatalf("err = %v", err)
		}
		if sum(t, Path(c)) != before {
			t.Error("yugao.db changed")
		}
		if _, err := os.Lstat(filepath.Join(c, DirName, BackupDir)); !errors.Is(err, os.ErrNotExist) {
			t.Error("backups/ was made")
		}
	})
	t.Run("no copy", func(t *testing.T) {
		c := gitDirAt(t, 4)
		if err := os.WriteFile(filepath.Join(c, DirName, BackupDir), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenMigrateFrom(bg, foundAt(c), 4); err == nil {
			t.Fatal("migrated without a copy")
		}
		r, err := OpenReadOnly(bg, foundAt(c))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		if v, _ := r.Version(bg); v != 4 {
			t.Errorf("version = %d", v)
		}
	})
	t.Run("busy", func(t *testing.T) {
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
		if _, err := OpenMigrateFrom(bg, foundAt(c), 4); !errors.Is(err, ErrBusy) {
			t.Fatalf("err = %v, want ErrBusy", err)
		}
	})
}

// yugao.db made a link to another store only for the moment SQLite opens it: the Lstat
// checks before and after pass, and SQLite's own name of the file it opened finds it.
func TestOpenedFileIsTheCheckedOne(t *testing.T) {
	forSwaps(t, func(t *testing.T, way string, at commonMaker, open swapOpener) {
		c := gitDirAt(t, 4)
		if way != "migrate" {
			c = gitDir(t, true)
		}
		other := gitDirAt(t, 4)
		otherSum := sum(t, Path(other))
		rc := at(t, c)
		db := Path(c)
		o := osOpening()
		o.open = func() {
			os.Rename(db, db+".orig")
			os.Symlink(Path(other), db)
		}
		o.still = func() {
			o.still = nil
			os.Remove(db)
			os.Rename(db+".orig", db)
		}
		if err := open(o, rc); !errors.Is(err, ErrSwapped) {
			t.Fatalf("err = %v, want ErrSwapped", err)
		}
		if sum(t, Path(other)) != otherSum {
			t.Error("the other store changed")
		}
		if _, err := os.Lstat(filepath.Join(other, DirName, BackupDir)); !errors.Is(err, os.ErrNotExist) {
			t.Error("the other store got a copy")
		}
	})
}

// commonMaker makes the Common of the git folder c, as one of the two production ways
// does: workspace's FoundCommon (links not resolved) or gitrepo's ResolveCommon.
type commonMaker func(t *testing.T, c string) repopath.Common

// swapOpener opens the store at c by one of the three ways the store is opened.
type swapOpener func(o *opening, c repopath.Common) error

// forSwaps runs swap as a subtest for each way of making the Common (found, resolved)
// and each way of opening (read only, existing, migrate from version 4): the swap checks
// must hold on the path gitrepo's resolved Common takes in production too (#154 段 c).
func forSwaps(t *testing.T, swap func(t *testing.T, way string, at commonMaker, open swapOpener)) {
	t.Helper()
	makers := map[string]commonMaker{
		"found":    func(_ *testing.T, c string) repopath.Common { return foundAt(c) },
		"resolved": resolvedAt,
	}
	openers := map[string]swapOpener{
		"read only": func(o *opening, c repopath.Common) error {
			r, err := o.openReadOnly(bg, c)
			if err != nil {
				return err
			}
			defer r.Close()
			_, err = r.CrossSummary(bg)
			return err
		},
		"existing": func(o *opening, c repopath.Common) error {
			s, err := o.openExisting(bg, c)
			if err == nil {
				s.Close()
			}
			return err
		},
		"migrate": func(o *opening, c repopath.Common) error {
			s, err := o.openMigrateFrom(bg, c, 4)
			if err == nil {
				s.Close()
			}
			return err
		},
	}
	for mn, at := range makers {
		for way, open := range openers {
			t.Run(mn+"/"+way, func(t *testing.T) { swap(t, way, at, open) })
		}
	}
}

// .git made a link to another repository's .git for the moment it is opened (after the
// checks, put back before the checks after opening) is found too: the path SQLite says it
// opened is compared with the checked names, not with their links resolved.
func TestOpenedGitFolderIsTheCheckedOne(t *testing.T) {
	// Not parallel: gitDirAt swaps the package's migrations while it makes a store.
	forSwaps(t, func(t *testing.T, way string, at commonMaker, open swapOpener) {
		c := gitDir(t, true)
		if way == "migrate" {
			c = gitDirAt(t, 4)
		}
		other := gitDirAt(t, 4)
		otherSum := sum(t, Path(other))
		rc := at(t, c)
		o := osOpening()
		o.place = func() {
			os.Rename(c, c+".orig")
			os.Symlink(other, c)
		}
		o.still = func() {
			o.still = nil
			os.Remove(c)
			os.Rename(c+".orig", c)
		}
		if err := open(o, rc); !errors.Is(err, ErrSwapped) {
			t.Fatalf("err = %v, want ErrSwapped", err)
		}
		if sum(t, Path(other)) != otherSum {
			t.Error("the other store changed")
		}
		if _, err := os.Lstat(filepath.Join(other, DirName, BackupDir)); !errors.Is(err, os.ErrNotExist) {
			t.Error("the other store got a copy")
		}
	})
}

func TestOpenMigrateFromReportsAFailedStep(t *testing.T) {
	c := gitDirAt(t, 3)
	all := migrations
	withMigrations(t, append(append([]string{}, all[:4]...), "CREATE TABLE broken (", "SELECT 1"))
	_, err := OpenMigrateFrom(bg, foundAt(c), 3)
	var me *MigrateError
	if !errors.As(err, &me) || me.Reached != 3 || me.Step != 5 || !strings.HasPrefix(me.Backup, "yugao-v3-") {
		t.Fatalf("err = %#v", err)
	}
	// The migrations are one transaction (#86): migration 4, applied before 5 failed, is
	// not kept either, and the store is at version 3 as it was.
	withMigrations(t, all)
	var ve *VersionError
	if _, err := OpenExisting(bg, foundAt(c)); !errors.As(err, &ve) || ve.Have != 3 {
		t.Fatalf("after the failure: err = %v, want the store at version 3", err)
	}
}

// Another process opening the store while the cross view migrates it never sees a version
// between the one migrated from and the last (#86): a read sees the version it had, and
// the default way of opening takes no copy of an in-between version.
func TestOpenMigrateFromIsOneTransaction(t *testing.T) {
	if len(migrations) < 5 {
		t.Skip("needs two migrations after version 3")
	}
	c := gitDirAt(t, 3)
	type opened struct {
		s   *Store
		err error
	}
	other := make(chan opened, 1)
	seen := []int{}
	o := osOpening()
	o.migrateStep = func(v int) {
		if v != 4 {
			return
		}
		var ve *VersionError
		if s, err := OpenExisting(bg, foundAt(c)); err == nil {
			s.Close()
			seen = append(seen, Version())
		} else if errors.As(err, &ve) {
			seen = append(seen, ve.Have)
		} else {
			t.Errorf("read during the migration: %v", err)
		}
		go func() {
			s, err := OpenInRepo(bg, foundAt(c))
			other <- opened{s, err}
		}()
		// The other open waits for the write lock (or was told that it is busy).
		await.Until(t, "the other open waiting", func() bool {
			return len(other) > 0 || await.Blocked(busyCallback, "store.OpenInRepo(", "store.TestOpenMigrateFromIsOneTransaction")
		})
	}
	s, err := o.openMigrateFrom(bg, foundAt(c), 3)
	if err != nil {
		t.Fatalf("OpenMigrateFrom: %v", err)
	}
	defer s.Close()
	if len(seen) != 1 || seen[0] != 3 {
		t.Errorf("a read during the migration saw versions %v, want [3]", seen)
	}
	if o := <-other; o.err == nil {
		o.s.Close()
	} else if !errors.Is(o.err, ErrBusy) {
		t.Errorf("the other open: %v", o.err)
	}
	if v := userVersion(t, s); v != Version() {
		t.Errorf("version = %d, want %d", v, Version())
	}
	entries, err := os.ReadDir(filepath.Join(c, DirName, BackupDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "yugao-v3-") {
			t.Errorf("backups/ has %s, a copy of a version in between", e.Name())
		}
	}
	if len(entries) != 1 {
		t.Errorf("backups/ has %d copies, want 1", len(entries))
	}
}
