//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/storefile"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao repos migrate --all` (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 6 章)
// on stores: what Stores reads of a registration, and MigrateStore of its rows.

func reposOf(t *testing.T, e env.Env) *ReposServices {
	t.Helper()
	r, err := OpenRepos(ctx, WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// rowOf is the row of the repository named name.
func rowOf(t *testing.T, l readmodel.StoreMigrations, name string) readmodel.StoreMigration {
	t.Helper()
	for _, m := range l.Repos {
		if m.Name == name || m.Scope == name {
			return m
		}
	}
	t.Fatalf("no row of %s in %+v", name, l.Repos)
	return readmodel.StoreMigration{}
}

// A registration of every kind: Stores only reads (no file changes, no copy is made), and
// says which stores are to be migrated; MigrateStore migrates those, each with a copy.
func TestReposStoresAndMigrate(t *testing.T) {
	t.Parallel()
	old := StoreVersion() - 1
	a, b := oldStore(t), oldStore(t)
	// One of this build's version, one without a store, one that is not here.
	base := realTemp(t)
	now, empty := filepath.Join(base, "now"), filepath.Join(base, "empty")
	mkRepo(t, now)
	mkRepo(t, empty)
	s, err := Open(ctx, now, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	// A bare repository with a store of the version before.
	bare := gitfixture.NewBare(t, gitfixture.FormDotBare)
	s, err = Open(ctx, bare.Main.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	bm := migRepo{dir: bare.Dir, common: bare.Common, db: filepath.Join(bare.Common, "yugao", "yugao.db"), env: tenv(t)}
	bm.sql(t, storefile.Previous(t, StoreVersion()))
	if err := os.RemoveAll(filepath.Join(bare.Common, "yugao", "backups")); err != nil {
		t.Fatal(err)
	}
	registerMCP(t,
		workspace.Entry{GitHub: "acme/a", Path: a.dir},
		workspace.Entry{GitHub: "acme/now", Path: now},
		workspace.Entry{GitHub: "acme/b", Path: b.dir},
		workspace.Entry{GitHub: "acme/empty", Path: empty},
		workspace.Entry{GitHub: "acme/gone", Path: filepath.Join(base, "gone")},
		workspace.Entry{GitHub: "acme/infra", Path: bare.Dir})
	before := map[string]string{a.db: sum(t, a.db), b.db: sum(t, b.db), bm.db: sum(t, bm.db)}

	r := reposOf(t, tenv(t))
	l, err := r.Stores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l.SchemaVersion != 1 || l.Version != StoreVersion() || len(l.Repos) != 6 {
		t.Fatalf("%+v", l)
	}
	for i, want := range []readmodel.StoreMigration{
		{Scope: "acme/a", Name: "a", Result: readmodel.StoreOlder, From: old, Old: true},
		{Scope: "acme/now", Name: "now", Result: StoreCurrent},
		{Scope: "acme/b", Name: "b", Result: readmodel.StoreOlder, From: old, Old: true},
		{Scope: "acme/empty", Name: "empty", Result: StoreNotMigrated, Reason: MigrateNoStore},
		{Scope: "acme/gone", Name: "gone", Result: StoreNotMigrated, Reason: MigrateMissing},
		{Scope: "acme/infra", Name: "infra", Result: StoreNotMigrated, From: old, Reason: MigrateBare, Old: true},
	} {
		got := l.Repos[i]
		if got.Result == StoreNotMigrated && got.Detail == "" {
			t.Errorf("%s: no detail", want.Scope)
		}
		if strings.Contains(string(got.Detail)+got.Scope+got.Name, filepath.Dir(base)) || strings.Contains(got.Name, string(filepath.Separator)) {
			t.Errorf("%s: a path is shown: %+v", want.Scope, got)
		}
		got.Key, got.Detail = "", ""
		if got != want {
			t.Errorf("row %d = %+v, want %+v", i, got, want)
		}
	}
	for p, was := range before {
		if sum(t, p) != was {
			t.Errorf("reading changed %s", p)
		}
	}
	a.backupsAbsent(t)
	b.backupsAbsent(t)

	for i, m := range []migRepo{a, b} {
		got := r.MigrateStore(ctx, rowOf(t, l, []string{"acme/a", "acme/b"}[i]))
		if got.Result != StoreMigrated || got.Old || got.From != old || got.Reason != "" || got.Detail != "" {
			t.Fatalf("%+v", got)
		}
		if names := m.backupsOf(t); len(names) != 1 || names[0] != got.Backup {
			t.Errorf("backups %v, said %q", names, got.Backup)
		}
		if v := m.version(t); v != StoreVersion() {
			t.Errorf("version %d", v)
		}
	}
	// The bare repository's row is not one to migrate; asked all the same, it is left.
	got := r.MigrateStore(ctx, rowOf(t, l, "acme/infra"))
	if got.Result != StoreNotMigrated || got.Reason != MigrateBare || !got.Old || sum(t, bm.db) != before[bm.db] {
		t.Errorf("bare: %+v", got)
	}
	bm.backupsAbsent(t)
	// Read again: current, and a row read before (older) asked again is current too, with
	// no second copy.
	l2, err := r.Stores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := rowOf(t, l2, "acme/a"); got.Result != StoreCurrent || got.Old || got.From != 0 {
		t.Errorf("read again: %+v", got)
	}
	if got := r.MigrateStore(ctx, rowOf(t, l, "acme/a")); got.Result != StoreCurrent || got.Old || got.From != 0 || len(a.backupsOf(t)) != 1 {
		t.Errorf("asked again: %+v, backups %v", got, a.backupsOf(t))
	}
}

// What is left counts as a store of an older yugao still there: one with a copy of that
// version already, and one that cannot be read (a view). Neither changes.
func TestAttackReposMigrateLeaves(t *testing.T) {
	t.Parallel()
	old := StoreVersion() - 1
	ms := oldStores(t, 2)
	bk := filepath.Join(ms[0].common, "yugao", "backups")
	if err := os.MkdirAll(bk, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bk, "yugao-v"+itoa(old)+"-20260101T000000Z-ab.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ms[1].sql(t, "CREATE VIEW vv AS SELECT 1")
	before := []string{sum(t, ms[0].db), sum(t, ms[1].db)}
	r := reposOf(t, tenv(t))
	l, err := r.Stores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, reason := range []string{MigrateBackupExists, MigrateRefused} {
		row := l.Repos[i]
		if row.Result == readmodel.StoreOlder {
			row = r.MigrateStore(ctx, row)
		}
		if row.Result != StoreNotMigrated || row.Reason != reason || !row.Old || row.Detail == "" {
			t.Errorf("r%d: %+v", i, row)
		}
		if strings.Contains(string(row.Detail), filepath.Dir(ms[i].dir)) {
			t.Errorf("r%d: the detail has a path: %q", i, row.Detail)
		}
		if sum(t, ms[i].db) != before[i] {
			t.Errorf("r%d: the store changed", i)
		}
	}
	if n := len(ms[0].backupsOf(t)); n != 1 {
		t.Errorf("%d copies", n)
	}
	ms[1].backupsAbsent(t)
}

// Two registrations of one repository (one by a link to it) are not migrated.
func TestAttackReposMigrateDuplicate(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	// (the folder above it is the link: the repository's own folder may not be one)
	above := filepath.Join(realTemp(t), "above")
	if err := os.Symlink(filepath.Dir(m.dir), above); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(above, "api")
	body := "version = 1\n[[repo]]\ngithub = \"acme/api\"\npath = \"" + m.dir + "\"\n[[repo]]\ngithub = \"acme/api2\"\npath = \"" + link + "\"\n"
	if err := os.MkdirAll(xdg.ConfigDir(tenv(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	before := sum(t, m.db)
	r := reposOf(t, tenv(t))
	l, err := r.Stores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range l.Repos {
		if row.Result == readmodel.StoreOlder {
			row = r.MigrateStore(ctx, row)
		}
		if row.Result != StoreNotMigrated || row.Reason != MigrateDuplicate || row.Detail == "" {
			t.Errorf("%+v", row)
		}
	}
	if len(l.Repos) != 2 || sum(t, m.db) != before {
		t.Errorf("%d rows; the store changed: %v", len(l.Repos), sum(t, m.db) != before)
	}
	m.backupsAbsent(t)
}

// No git runs to read the stores and migrate them: the Env's git notes each run.
func TestAttackReposMigrateRunsNoGit(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	e, runs := envWithGit(t)
	reg := workspace.NewRegistry(xdg.ConfigDir(e), env.Get(e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/api", Path: m.dir}, false); err != nil {
		t.Fatal(err)
	}
	n := gitRuns(t, runs)
	r := reposOf(t, e)
	l, err := r.Stores(ctx)
	if err != nil || len(l.Repos) != 1 || l.Repos[0].Result != readmodel.StoreOlder {
		t.Fatalf("%+v, %v", l, err)
	}
	if got := r.MigrateStore(ctx, l.Repos[0]); got.Result != StoreMigrated {
		t.Fatalf("%+v", got)
	}
	if after := gitRuns(t, runs); after != n {
		t.Errorf("git ran %d times", after-n)
	}
}
