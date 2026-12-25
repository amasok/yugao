//go:build unix

package wire

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/storefile"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// [store] migrate = "auto" (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 2・3・5 章):
// when the setting is used, and the migration of one registered repository's store
// without git.

const storeAuto = "[store]\nmigrate = \"auto\"\n"

// autoOf is the setting as a yugao started in dir reads it.
func autoOf(t *testing.T, dir string, release bool) (bool, string) {
	t.Helper()
	cfg, _ := config.Load(tenv(t))
	return StoreAutoMigrate(ctx, dir, cfg, release, WithEnv(tenv(t)))
}

// crossOf is the view's services of a yugao started in no repository.
func crossOf(t *testing.T, e env.Env) *CrossServices {
	t.Helper()
	cs, err := OpenCross(ctx, realTemp(t), WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// backupsOf are the names in m's backups/.
func (m migRepo) backupsOf(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(m.common, "yugao", "backups"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func (m migRepo) version(t *testing.T) int {
	t.Helper()
	v, err := storeVersion(ctx, foundCommon(m.common))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStoreAutoMigrateSetting(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	dir := filepath.Join(base, "api")
	mkRepo(t, dir)
	out := filepath.Join(base, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, from := range []string{dir, out} {
		if on, why := autoOf(t, from, true); on || why != "" {
			t.Errorf("no file: %v %q", on, why)
		}
	}
	// Not set: nothing is said, whatever else the file says.
	for _, body := range []string{"[store]\nmigrate = \"ask\"\n", "[review]\nsend = \"pending\"\n"} {
		writeConfig(t, body)
		if on, why := autoOf(t, dir, true); on || why != "" {
			t.Errorf("%q: %v %q", body, on, why)
		}
		if on, why := autoOf(t, dir, false); on || why != "" {
			t.Errorf("%q, not a release: %v %q", body, on, why)
		}
	}
	writeConfig(t, storeAuto)
	for _, from := range []string{dir, out} {
		if on, why := autoOf(t, from, true); !on || why != "" {
			t.Errorf("on, from %s: %v %q", filepath.Base(from), on, why)
		}
	}
	// A dotfiles folder in no repository is fine, registered repositories or not.
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: dir})
	linkConfig(t, filepath.Join(base, "dots", "config.toml"))
	if on, why := autoOf(t, out, true); !on || why != "" {
		t.Errorf("linked: %v %q", on, why)
	}
	// A build that is no release never uses it, and says so.
	on, why := autoOf(t, out, false)
	if on || !strings.Contains(why, "[store] migrate を使いません") || !strings.Contains(why, "リリース版でないビルド") {
		t.Errorf("not a release: %v %q", on, why)
	}
}

// What a sandbox could have written never turns it on; why is said without a path, with
// the registration that it is in.
func TestAttackStoreAutoMigrateSetting(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, base, api string) (dir string)
		names   string // the registration the reason names ("": none)
	}{
		"writable by others": {func(t *testing.T, base, _ string) string {
			if err := os.Chmod(xdg.ConfigFile(tenv(t)), 0o666); err != nil {
				t.Fatal(err)
			}
			return base
		}, ""},
		"in the repository it runs in, not registered": {func(t *testing.T, _, api string) string {
			linkConfig(t, filepath.Join(api, "dots", "config.toml"))
			return api
		}, ""},
		"in that repository's .git": {func(t *testing.T, _, api string) string {
			linkConfig(t, filepath.Join(api, ".git", "config.toml"))
			return api
		}, ""},
		"in a registered repository, run outside": {func(t *testing.T, base, _ string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(web, "config.toml"))
			return base
		}, ""},
		// One registration whose places cannot be told stops it for all, and is named.
		"a registered repository's worktrees cannot be read": {func(t *testing.T, base, _ string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			if err := os.Mkdir(filepath.Join(web, ".git", "worktrees"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(base, filepath.Join(web, ".git", "worktrees", "x")); err != nil {
				t.Skip("no symlinks here")
			}
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			return base
		}, "acme/web"},
		"in a registered repository's .git": {func(t *testing.T, base, _ string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(web, ".git", "yugao", "config.toml"))
			return base
		}, ""},
		"in a linked work tree of a registered repository": {func(t *testing.T, base, _ string) string {
			web, wt := filepath.Join(base, "web"), filepath.Join(base, "wt")
			mkRepo(t, web)
			gitRun(t, web, "worktree", "add", "-q", "-b", "side", wt)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(wt, "config.toml"))
			return base
		}, ""},
		"a bad file": {func(t *testing.T, base, _ string) string {
			writeConfig(t, storeAuto+"[ui]\ntheme = \"pink\"\n")
			return base
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			api := filepath.Join(base, "api")
			mkRepo(t, api)
			writeConfig(t, storeAuto)
			dir := tc.prepare(t, base, api)
			on, why := autoOf(t, dir, true)
			if on || !strings.Contains(why, "[store] migrate を使いません") {
				t.Fatalf("on %v, why %q", on, why)
			}
			if strings.Contains(why, base) || strings.Contains(why, tget(t, "HOME")) {
				t.Errorf("the reason has a path: %q", why)
			}
			if tc.names != "" && !strings.Contains(why, tc.names) {
				t.Errorf("the reason does not name %s: %q", tc.names, why)
			}
		})
	}
}

// oldStores makes n repositories with a store of the version before, registered as
// acme/r0, acme/r1, …
func oldStores(t *testing.T, n int) []migRepo {
	t.Helper()
	var out []migRepo
	var es []workspace.Entry
	for i := range n {
		m := oldStore(t)
		out = append(out, m)
		es = append(es, workspace.Entry{GitHub: "acme/r" + string(rune('0'+i)), Path: m.dir})
	}
	registerMCP(t, es...)
	return out
}

func TestMigrateStore(t *testing.T) {
	t.Parallel()
	ms := oldStores(t, 2)
	old := StoreVersion() - 1
	cs := crossOf(t, tenv(t))
	for i, key := range []string{ms[0].dir, ms[1].dir} {
		got := cs.MigrateStore(ctx, key, old)
		if got.Result != StoreMigrated || got.Reason != "" || got.From != old || got.Detail(i18n.Ja) != "" {
			t.Fatalf("%s: %+v", key, got)
		}
		if names := ms[i].backupsOf(t); len(names) != 1 || names[0] != got.Backup {
			t.Errorf("%s: backups %v, said %q", key, names, got.Backup)
		}
		if v := ms[i].version(t); v != StoreVersion() {
			t.Errorf("%s: version %d", key, v)
		}
	}
	// Again: of this build's version, which is no failure, and no copy is made.
	got := cs.MigrateStore(ctx, ms[0].dir, old)
	if got.Result != StoreCurrent || got.Reason != "" || len(ms[0].backupsOf(t)) != 1 {
		t.Errorf("again: %+v, backups %v", got, ms[0].backupsOf(t))
	}
}

// Whatever cannot be migrated is left byte for byte, with no copy made, and the others
// are migrated.
func TestAttackMigrateStoreLeaves(t *testing.T) {
	t.Parallel()
	old := StoreVersion() - 1
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, m migRepo)
		from    int
		reason  string
		says    string
		copies  int
	}{
		"a copy of that version is there": {func(t *testing.T, m migRepo) {
			bk := filepath.Join(m.common, "yugao", "backups")
			if err := os.MkdirAll(bk, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bk, "yugao-v"+itoa(old)+"-20260101T000000Z-ab.db"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, old, MigrateBackupExists, "写し", 1},
		"a view": {func(t *testing.T, m migRepo) {
			m.sql(t, "CREATE VIEW vv AS SELECT 1")
		}, old, MigrateRefused, "", 0},
		"a trigger": {func(t *testing.T, m migRepo) {
			m.sql(t, "CREATE TRIGGER tr AFTER INSERT ON changes BEGIN SELECT 1; END")
		}, old, MigrateRefused, "", 0},
		"another version than was read": {func(*testing.T, migRepo) {}, old - 1, MigrateVersionChanged, "", 0},
		"backups is a link": {func(t *testing.T, m migRepo) {
			if err := os.Symlink(t.TempDir(), filepath.Join(m.common, "yugao", "backups")); err != nil {
				t.Skip("no symlinks here")
			}
		}, old, MigrateRefused, "", 0},
		"the store is a link": {func(t *testing.T, m migRepo) {
			away := filepath.Join(t.TempDir(), "yugao.db")
			if err := os.Rename(m.db, away); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(away, m.db); err != nil {
				t.Skip("no symlinks here")
			}
		}, old, MigrateRefused, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ms := oldStores(t, 2)
			tc.prepare(t, ms[0])
			before := sum(t, ms[0].db)
			cs := crossOf(t, tenv(t))
			got := cs.MigrateStore(ctx, ms[0].dir, tc.from)
			if got.Result != StoreNotMigrated || got.Reason != tc.reason || got.Backup != "" {
				t.Errorf("%+v, want not migrated (%s)", got, tc.reason)
			}
			why := got.Detail(i18n.Ja)
			if why == "" || !strings.Contains(why, tc.says) || strings.Contains(why, filepath.Dir(ms[0].dir)) {
				t.Errorf("detail = %q", why)
			}
			if sum(t, ms[0].db) != before {
				t.Error("the store changed")
			}
			if n := len(ms[0].backupsOf(t)); n != tc.copies {
				t.Errorf("backups/ has %d entries, want %d", n, tc.copies)
			}
			if got := cs.MigrateStore(ctx, ms[1].dir, old); got.Result != StoreMigrated {
				t.Errorf("the other: %+v", got)
			}
		})
	}
}

// One another yugao holds: left, and the other is migrated. The wait is the store's own
// (5 s, as TestAttackMigrateBusy): nothing tells when it gives up.
func TestAttackMigrateStoreBusy(t *testing.T) {
	ms := oldStores(t, 2)
	old := StoreVersion() - 1
	db, err := sql.Open("sqlite", "file:"+ms[0].db+"?_pragma=busy_timeout(5000)")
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
	cs := crossOf(t, tenv(t))
	got := cs.MigrateStore(ctx, ms[0].dir, old)
	if got.Result != StoreNotMigrated || got.Reason != MigrateBusy || !strings.Contains(got.Detail(i18n.Ja), "ほかの yugao が使っています") {
		t.Errorf("%+v: %q", got, got.Detail(i18n.Ja))
	}
	if got := cs.MigrateStore(ctx, ms[1].dir, old); got.Result != StoreMigrated {
		t.Errorf("the other: %+v", got)
	}
	tx.Rollback()
	if v := ms[0].version(t); v != old {
		t.Errorf("version %d, want %d", v, old)
	}
	ms[0].backupsAbsent(t)
}

// A bare repository's store is left: a worktree is chosen first.
func TestMigrateStoreBare(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	s, err := Open(ctx, b.Main.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	m := migRepo{dir: b.Dir, common: b.Common, db: filepath.Join(b.Common, "yugao", "yugao.db"), env: tenv(t)}
	m.sql(t, storefile.Previous(t, StoreVersion()))
	if err := os.RemoveAll(filepath.Join(b.Common, "yugao", "backups")); err != nil {
		t.Fatal(err)
	}
	registerMCP(t, workspace.Entry{GitHub: "acme/infra", Path: b.Dir})
	before := sum(t, m.db)
	got := crossOf(t, tenv(t)).MigrateStore(ctx, b.Dir, StoreVersion()-1)
	if got.Result != StoreNotMigrated || got.Reason != MigrateBare {
		t.Errorf("%+v", got)
	}
	if sum(t, m.db) != before {
		t.Error("the store changed")
	}
	m.backupsAbsent(t)
}

// What is not a registration is not migrated, whatever is at the path given.
func TestAttackMigrateStoreOnlyRegistered(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	gone := filepath.Join(filepath.Dir(m.dir), "gone")
	registerMCP(t, workspace.Entry{GitHub: "acme/gone", Path: gone})
	before := sum(t, m.db)
	cs := crossOf(t, tenv(t))
	for _, key := range []string{m.dir, "api", "acme/api", "", "../api", m.common, gone} {
		got := cs.MigrateStore(ctx, key, StoreVersion()-1)
		if got.Result != StoreNotMigrated || got.Reason != MigrateMissing {
			t.Errorf("%q: %+v", key, got)
		}
		if strings.Contains(got.Detail(i18n.Ja), filepath.Dir(m.dir)) {
			t.Errorf("%q: the detail has a path: %q", key, got.Detail(i18n.Ja))
		}
	}
	if sum(t, m.db) != before {
		t.Error("the store changed")
	}
	m.backupsAbsent(t)
}

// No git runs to migrate a store: the Env's git notes each run.
func TestAttackMigrateStoreRunsNoGit(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	e, runs := envWithGit(t)
	reg := workspace.NewRegistry(xdg.ConfigDir(e), env.Get(e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/api", Path: m.dir}, false); err != nil {
		t.Fatal(err)
	}
	cs := crossOf(t, e)
	n := gitRuns(t, runs)
	old := StoreVersion() - 1
	if got := cs.MigrateStore(ctx, m.dir, old); got.Result != StoreMigrated {
		t.Fatalf("%+v", got)
	}
	if got := cs.MigrateStore(ctx, m.dir, old); got.Result != StoreCurrent {
		t.Fatalf("again: %+v", got)
	}
	if after := gitRuns(t, runs); after != n {
		t.Errorf("git ran %d times to migrate", after-n)
	}
}
