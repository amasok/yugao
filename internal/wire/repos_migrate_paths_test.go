//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao repos migrate --all` (#377): what its rows say never holds a path of this
// computer, and what was not read counts as a store of an older yugao that may be left.

func writeRepos(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(xdg.ConfigDir(tenv(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A repository, or its store's folder, that cannot be looked into (registered by its own
// path, and by a path through a link): the row is left as one that may be old, and its
// detail has no path, neither the registered one nor where it leads.
func TestAttackReposMigrateDetailHasNoPath(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	for name, tc := range map[string]struct {
		linked bool
		closed func(m migRepo) string
	}{
		"the repository":                 {false, func(m migRepo) string { return m.dir }},
		"the store's folder":             {false, func(m migRepo) string { return filepath.Join(m.common, "yugao") }},
		"the store's folder, by a link":  {true, func(m migRepo) string { return filepath.Join(m.common, "yugao") }},
		"the repository's .git, by link": {true, func(m migRepo) string { return m.common }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := oldStore(t)
			path := m.dir
			if tc.linked {
				above := filepath.Join(realTemp(t), "above")
				if err := os.Symlink(filepath.Dir(m.dir), above); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(above, "api")
			}
			registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: path})
			before := sum(t, m.db)
			closed := tc.closed(m)
			if err := os.Chmod(closed, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(closed, 0o755) })
			r := reposOf(t, tenv(t))
			l, err := r.Stores(ctx)
			if err != nil || len(l.Repos) != 1 {
				t.Fatalf("%+v, %v", l, err)
			}
			row := l.Repos[0]
			if row.Result == readmodel.StoreOlder {
				row = r.MigrateStore(ctx, row)
			}
			if row.Result != StoreNotMigrated || !row.Old || row.Detail == "" {
				t.Errorf("%+v", row)
			}
			shown := string(row.Detail) + row.Scope + row.Name + row.Backup
			for _, p := range []string{filepath.Dir(m.dir), filepath.Dir(path), os.TempDir(), "/private/", "/var/", "/tmp/"} {
				if strings.Contains(shown, p) {
					t.Errorf("a path (%s) is shown: %q", p, shown)
				}
			}
			if err := os.Chmod(closed, 0o755); err != nil {
				t.Fatal(err)
			}
			if sum(t, m.db) != before {
				t.Error("the store changed")
			}
		})
	}
}

// What shownDetail keeps and what it hides.
func TestShownDetail(t *testing.T) {
	t.Parallel()
	e := workspace.Entry{GitHub: "acme/api", Path: "/home/u/src/api"}
	for in, want := range map[string]string{
		"ほかの yugao が使っています":                               "ほかの yugao が使っています",
		"読めません: lstat /home/u/src/api: permission denied": "読めません: lstat api: permission denied",
		"open /home/u/src/api/.git/yugao/yugao.db: x":     "open api/.git/yugao/yugao.db: x",
		"acme/api の .git/yugao/backups/ に写しがあります (y/n)":   "acme/api の .git/yugao/backups/ に写しがあります (y/n)",
		// Another path, one cut short, one in quotes: nothing of the reason is shown.
		"lstat /etc/other/place: no":     "",
		"open /home/u/sr":                "",
		`open "/Users/x/y": no`:          "",
		"stat (/private/var/folders/zz…": "",
		"/root":                          "",
	} {
		got := string(shownDetail(in, e))
		if want == "" {
			if strings.Contains(got, "/") && !strings.Contains(got, "yugao tui") || strings.Contains(got, "etc") || got == in {
				t.Errorf("%q is shown as %q", in, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%q is shown as %q, want %q", in, got, want)
		}
	}
}

// A repository registered twice is not read: both rows count as left (the exit code is
// not 0 while its store may be of an older yugao).
func TestAttackReposMigrateDuplicateCountsAsLeft(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	above := filepath.Join(realTemp(t), "above")
	if err := os.Symlink(filepath.Dir(m.dir), above); err != nil {
		t.Fatal(err)
	}
	writeRepos(t, "version = 1\n[[repo]]\ngithub = \"acme/api\"\npath = \""+m.dir+"\"\n[[repo]]\ngithub = \"acme/api2\"\npath = \""+filepath.Join(above, "api")+"\"\n")
	l, err := reposOf(t, tenv(t)).Stores(ctx)
	if err != nil || len(l.Repos) != 2 {
		t.Fatalf("%+v, %v", l, err)
	}
	for _, row := range l.Repos {
		if row.Result != StoreNotMigrated || row.Reason != MigrateDuplicate || !row.Old {
			t.Errorf("%+v", row)
		}
	}
}

// An entry of the registration that cannot be read is counted, not dropped without a
// word: its store was not looked at.
func TestAttackReposMigrateCountsSkippedEntries(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	before := sum(t, m.db)
	writeRepos(t, "version = 1\n[[repo]]\ngithub = \"acme/api\"\npath = \""+m.dir+"\"\nworktrees = 3\n")
	l, err := reposOf(t, tenv(t)).Stores(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if l.Skipped != 1 || len(l.Repos) != 0 {
		t.Errorf("skipped %d, rows %+v", l.Skipped, l.Repos)
	}
	if sum(t, m.db) != before {
		t.Error("the store changed")
	}
}
