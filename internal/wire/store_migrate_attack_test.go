//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on [store] migrate = "auto" (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md
// 3・5 章): what a registered repository can be turned into after it was registered, a
// migration that fails, and the places the setting must not be taken from.

// A registration changed on disk after it was made leads to no store: neither its own nor
// another repository's is migrated, and nothing says a path.
func TestAttackMigrateStoreSwappedRepository(t *testing.T) {
	t.Parallel()
	old := StoreVersion() - 1
	for name, swap := range map[string]func(t *testing.T, m, other migRepo){
		"the folder is a link to another": func(t *testing.T, m, other migRepo) {
			mustRename(t, m.dir, m.dir+".was")
			mustLink(t, other.dir, m.dir)
		},
		".git is a link to another's": func(t *testing.T, m, other migRepo) {
			mustRename(t, m.common, m.common+".was")
			mustLink(t, other.common, m.common)
		},
		".git is a gitfile naming another's": func(t *testing.T, m, other migRepo) {
			mustRename(t, m.common, m.common+".was")
			mustWrite(t, m.common, "gitdir: "+other.common+"\n")
		},
		".git is a gitfile naming another's, relative": func(t *testing.T, m, other migRepo) {
			mustRename(t, m.common, m.common+".was")
			rel, err := filepath.Rel(m.dir, other.common)
			if err != nil {
				t.Fatal(err)
			}
			mustWrite(t, m.common, "gitdir: "+rel+"\n")
		},
		"commondir names another's": func(t *testing.T, m, other migRepo) {
			mustWrite(t, filepath.Join(m.common, "commondir"), other.common+"\n")
		},
		"yugao/ is a link to another's": func(t *testing.T, m, other migRepo) {
			mustRename(t, filepath.Join(m.common, "yugao"), filepath.Join(m.common, "yugao.was"))
			mustLink(t, filepath.Join(other.common, "yugao"), filepath.Join(m.common, "yugao"))
		},
		"yugao.db is a hard link to another's": func(t *testing.T, m, other migRepo) {
			if err := os.Remove(m.db); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(other.db, m.db); err != nil {
				t.Skip("no hard links here")
			}
		},
		"others may write yugao/": func(t *testing.T, m, _ migRepo) {
			if err := os.Chmod(filepath.Join(m.common, "yugao"), 0o777); err != nil {
				t.Fatal(err)
			}
		},
		"others may write .git": func(t *testing.T, m, _ migRepo) {
			if err := os.Chmod(m.common, 0o777); err != nil {
				t.Fatal(err)
			}
		},
		"the store is not a database": func(t *testing.T, m, _ migRepo) {
			mustWrite(t, m.db, strings.Repeat("not a database ", 1000))
		},
		"the store is empty": func(t *testing.T, m, _ migRepo) { mustWrite(t, m.db, "") },
		"the store is gone": func(t *testing.T, m, _ migRepo) {
			if err := os.Remove(m.db); err != nil {
				t.Fatal(err)
			}
		},
		"a store of a newer yugao": func(t *testing.T, m, _ migRepo) {
			m.sql(t, "PRAGMA user_version = 100000")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := oldStores(t, 1)[0]
			other := oldStore(t) // (not registered)
			cs := crossOf(t, tenv(t))
			before := sum(t, other.db)
			swap(t, m, other)
			got := cs.MigrateStore(ctx, m.dir, old)
			if got.Result != StoreNotMigrated || got.Backup != "" || got.Reason == "" {
				t.Errorf("%+v, want not migrated", got)
			}
			why := got.Detail(i18n.Ja)
			if why == "" || strings.Contains(why, filepath.Dir(m.dir)) || strings.Contains(why, filepath.Dir(other.dir)) {
				t.Errorf("detail = %q", why)
			}
			if sum(t, other.db) != before {
				t.Error("the other repository's store changed")
			}
			other.backupsAbsent(t)
		})
	}
}

// A migration that fails leaves the one copy it took and the store as it was, and the next
// opening makes no second copy (design.md 3.1).
func TestAttackMigrateStoreFailsOnce(t *testing.T) {
	t.Parallel()
	m := oldStores(t, 1)[0]
	old := StoreVersion() - 1
	// The newest migration adds this column: it is there already. (A migration added after
	// it has to name what that one makes here.)
	m.sql(t, "ALTER TABLE changes ADD COLUMN under_oid TEXT")
	cs := crossOf(t, tenv(t))
	got := cs.MigrateStore(ctx, m.dir, old)
	names := m.backupsOf(t)
	if got.Result != StoreNotMigrated || got.Reason != MigrateFailed || len(names) != 1 || got.Backup != names[0] {
		t.Fatalf("%+v, backups %v", got, names)
	}
	why := got.Detail(i18n.Ja)
	if !strings.Contains(why, names[0]) || strings.Contains(why, filepath.Dir(m.dir)) {
		t.Errorf("detail = %q", why)
	}
	if v := m.version(t); v != old {
		t.Errorf("version %d, want %d", v, old)
	}
	for range 3 {
		got := crossOf(t, tenv(t)).MigrateStore(ctx, m.dir, old)
		if got.Result != StoreNotMigrated || got.Reason != MigrateBackupExists || got.Backup != "" {
			t.Errorf("again: %+v", got)
		}
	}
	if n := len(m.backupsOf(t)); n != 1 {
		t.Errorf("backups/ has %d copies, want 1", n)
	}
}

// The setting stays off with what else a sandbox can do to the places looked at.
func TestAttackStoreAutoMigrateSettingPlaces(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(t *testing.T, base string) (dir string){
		"run in a subfolder, linked into the repository": func(t *testing.T, base string) string {
			api := filepath.Join(base, "api")
			mkRepo(t, api)
			sub := filepath.Join(api, "a", "b")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			linkConfig(t, filepath.Join(api, "c", "config.toml"))
			return sub
		},
		"linked into a registered bare repository's work tree": func(t *testing.T, base string) string {
			b := gitfixture.NewBare(t, gitfixture.FormDotBare)
			registerMCP(t, workspace.Entry{GitHub: "acme/infra", Path: b.Dir})
			linkConfig(t, filepath.Join(b.Main.Dir, "config.toml"))
			return base
		},
		"linked into a registered bare repository": func(t *testing.T, base string) string {
			b := gitfixture.NewBare(t, gitfixture.FormDotBare)
			registerMCP(t, workspace.Entry{GitHub: "acme/infra", Path: b.Dir})
			linkConfig(t, filepath.Join(b.Common, "yugao", "config.toml"))
			return base
		},
		"run in a bare repository's work tree, linked into the bare one": func(t *testing.T, _ string) string {
			b := gitfixture.NewBare(t, gitfixture.FormDotBare)
			linkConfig(t, filepath.Join(b.Common, "config.toml.d", "config.toml"))
			return b.Main.Dir
		},
		"run in the .git of a repository, linked into it": func(t *testing.T, base string) string {
			api := filepath.Join(base, "api")
			mkRepo(t, api)
			linkConfig(t, filepath.Join(api, "dots", "config.toml"))
			return filepath.Join(api, ".git")
		},
		"the folder of config.toml is a link into a registered repository": func(t *testing.T, base string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			conf := filepath.Dir(xdg.ConfigFile(tenv(t)))
			inside := filepath.Join(web, "conf")
			mustRename(t, conf, inside)
			mustLink(t, inside, conf)
			return base
		},
		"the registration cannot be read": func(t *testing.T, base string) string {
			mustWrite(t, filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), "version = [\n")
			return base
		},
		"run in a folder that is not there": func(t *testing.T, base string) string {
			return filepath.Join(base, "gone")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			writeConfig(t, storeAuto)
			dir := prepare(t, base)
			on, why := autoOf(t, dir, true)
			if on || !strings.Contains(why, "[store] migrate を使いません") {
				t.Fatalf("on %v, why %q", on, why)
			}
			if strings.Contains(why, base) || strings.Contains(why, tget(t, "HOME")) {
				t.Errorf("the reason has a path: %q", why)
			}
		})
	}
}

func mustRename(t *testing.T, from, to string) {
	t.Helper()
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
}

func mustLink(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Skip("no symlinks here")
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
