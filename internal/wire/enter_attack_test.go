package wire

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/store"
)

// The migration done by the way into a repository (design.md 8.5) refuses what it was not
// shown, and changes nothing when it refuses.

type migRepo struct {
	dir, common, db string
	env             env.Env // the test's (tenv)
}

// oldStore makes a repository "api" under a fresh folder with a store of the version
// before this build's.
func oldStore(t *testing.T) migRepo {
	t.Helper()
	folder, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(folder, "api")
	mkRepo(t, dir)
	s, err := Open(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	common, err := filepath.EvalSymlinks(filepath.Join(dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	m := migRepo{dir: dir, common: common, db: filepath.Join(common, "yugao", "yugao.db"), env: tenv(t)}
	// The last migration is taken out too, so that migrating it again would succeed: a
	// test that the store is not migrated cannot pass by an error of SQL (change-refs
	// design.md 9.2).
	if v := StoreVersion(); v != 32 {
		t.Fatalf("the store's migrations are %d, oldStore knows 32: take out the last one again", v)
	}
	// 32: the threads about the title and body, and the proposals of rewriting them (#253).
	m.sql(t, `ALTER TABLE threads DROP COLUMN about;
ALTER TABLE threads DROP COLUMN about_quote;
DROP TABLE body_texts;
ALTER TABLE thread_plans DROP COLUMN new_title;
ALTER TABLE thread_plans DROP COLUMN new_body;
ALTER TABLE thread_plans DROP COLUMN base_digest;
ALTER TABLE proposal_versions DROP COLUMN new_title;
ALTER TABLE proposal_versions DROP COLUMN new_body;`)
	m.sql(t, fmt.Sprintf("PRAGMA user_version = %d", StoreVersion()-1))
	if err := os.RemoveAll(filepath.Join(common, "yugao", "backups")); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m migRepo) sql(t *testing.T, q string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+m.db+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q); err != nil {
		t.Fatal(err)
	}
}

func sum(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func (m migRepo) backupsAbsent(t *testing.T) {
	t.Helper()
	if es, err := os.ReadDir(filepath.Join(m.common, "yugao", "backups")); err == nil && len(es) > 0 {
		t.Errorf("backups/ has %d entries", len(es))
	}
}

func (m migRepo) migrate(from int) (*Services, error) {
	return Open(ctx, m.dir, WithEnv(m.env), WithCommonDir(foundCommon(m.common)), WithMigrateFrom(from))
}

func TestAttackMigrateRefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	old := StoreVersion() - 1
	cases := map[string]func(t *testing.T, m migRepo){
		"trigger added": func(t *testing.T, m migRepo) {
			m.sql(t, "CREATE TRIGGER evil AFTER INSERT ON changes BEGIN SELECT 1; END")
		},
		"mode 0644": func(t *testing.T, m migRepo) {
			if err := os.Chmod(m.db, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"version moved to now": func(t *testing.T, m migRepo) {
			m.sql(t, fmt.Sprintf("PRAGMA user_version = %d", StoreVersion()))
		},
		"version moved to older": func(t *testing.T, m migRepo) {
			m.sql(t, fmt.Sprintf("PRAGMA user_version = %d", old-1))
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			m := oldStore(t)
			mutate(t, m)
			before := sum(t, m.db)
			if s, err := m.migrate(old); err == nil {
				s.Close()
				t.Fatal("migrated")
			}
			if sum(t, m.db) != before {
				t.Error("the store changed")
			}
			m.backupsAbsent(t)
		})
	}
}

func TestAttackMigrateSymlinkedStore(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	other := oldStore(t)
	before := sum(t, other.db)
	if err := os.Remove(m.db); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other.db, m.db); err != nil {
		t.Fatal(err)
	}
	if s, err := m.migrate(StoreVersion() - 1); err == nil {
		s.Close()
		t.Fatal("migrated through a link")
	}
	if sum(t, other.db) != before {
		t.Error("the other store changed")
	}
	other.backupsAbsent(t)
	m.backupsAbsent(t)
}

func TestAttackMigrateBackupsIsAFile(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	bk := filepath.Join(m.common, "yugao", "backups")
	if err := os.WriteFile(bk, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := sum(t, m.db)
	if s, err := m.migrate(StoreVersion() - 1); err == nil {
		s.Close()
		t.Fatal("migrated without a copy")
	}
	if sum(t, m.db) != before {
		t.Error("the store changed")
	}
	if b, err := os.ReadFile(bk); err != nil || string(b) != "mine" {
		t.Errorf("backups = %q, %v", b, err)
	}
}

func TestAttackMigrateBusy(t *testing.T) {
	m := oldStore(t)
	db, err := sql.Open("sqlite", "file:"+m.db+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS zz(x)"); err != nil { // takes the write lock
		t.Fatal(err)
	}
	before := sum(t, m.db)
	s, err := m.migrate(StoreVersion() - 1)
	if err == nil {
		s.Close()
		t.Fatal("migrated while another holds the lock")
	}
	if !errors.Is(err, store.ErrBusy) {
		t.Logf("err = %v (not ErrBusy)", err)
	}
	cs, cerr := OpenCross(ctx, filepath.Dir(m.dir), WithEnv(tenv(t)))
	if cerr != nil {
		t.Fatal(cerr)
	}
	if got := cs.EnterError("api", true, err); !strings.Contains(got, "ほかの yugao が使っています") {
		t.Errorf("EnterError = %q", got)
	}
	tx.Rollback()
	if sum(t, m.db) != before {
		t.Error("the store changed")
	}
	m.backupsAbsent(t)
}

func TestAttackEnterErrorHasNoAbsolutePath(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	cs, err := OpenCross(ctx, filepath.Dir(m.dir), WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(m.dir)
	errs := []error{
		fmt.Errorf("open %s: denied", m.db),
		&store.MigrateError{Reached: 1, Step: 2, Backup: "x.db", Err: fmt.Errorf("write %s: full", m.db)},
		fmt.Errorf("%w: copy %s: full", store.ErrBackup, filepath.Join(m.common, "yugao", "backups", "x")),
	}
	for _, e := range errs {
		for _, mig := range []bool{false, true} {
			if got := cs.EnterError("api", mig, e); strings.Contains(got, root) {
				t.Errorf("EnterError(%v, %v) = %q has the absolute path", e, mig, got)
			}
		}
	}
}

// A .git/commondir written, or .git taken away, does not make the way in open another
// store, nor make one above.
func TestAttackEnterSwapped(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	m.sql(t, fmt.Sprintf("PRAGMA user_version = %d", StoreVersion()))
	t.Cleanup(func() { removeReposTOML(t) })
	cs, err := OpenCross(ctx, filepath.Dir(m.dir), WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Key: m.dir, Name: "api", Path: m.dir}}); err != nil {
		t.Fatal(err)
	}
	other := oldStore(t)
	if err := os.WriteFile(filepath.Join(m.dir, ".git", "commondir"), []byte(other.common+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cs.Repo(m.dir); err == nil {
		t.Error("Repo accepted a .git with commondir")
	}
	before := sum(t, other.db)
	if s, err := Open(ctx, m.dir, WithEnv(tenv(t)), WithCommonDir(foundCommon(m.common)), WithoutMigrate()); err == nil {
		s.Close()
		t.Error("opened after commondir was written")
	}
	if sum(t, other.db) != before {
		t.Error("the other store changed")
	}
	if err := os.Remove(filepath.Join(m.dir, ".git", "commondir")); err != nil {
		t.Fatal(err)
	}
	// The store deleted after it was read: not made again.
	if err := os.RemoveAll(filepath.Join(m.common, "yugao")); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(ctx, m.dir, WithEnv(tenv(t)), WithCommonDir(foundCommon(m.common)), WithoutMigrate()); err == nil {
		s.Close()
		t.Error("opened a deleted store")
	}
	if _, err := os.Lstat(filepath.Join(m.common, "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao made: %v", err)
	}
}
