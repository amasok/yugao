//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// `yugao repos migrate --all` (#377): what is put in the place of a registered store
// between the reading and the migration (while the question waits for y) is not followed
// out of the registration.

// The repository, its git folder, the store's folder, the store or backups/ made a link
// after Stores read them: nothing is migrated, and nothing outside the registered
// repository is written.
func TestAttackReposMigrateSwappedAfterReading(t *testing.T) {
	t.Parallel()
	for name, rel := range map[string]string{
		"the repository": "",
		"its git folder": ".git",
		"the folder":     filepath.Join(".git", "yugao"),
		"the store":      filepath.Join(".git", "yugao", "yugao.db"),
		"backups":        filepath.Join(".git", "yugao", "backups"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in, outside := oldStore(t), oldStore(t)
			registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: in.dir})
			r := reposOf(t, tenv(t))
			l, err := r.Stores(ctx)
			if err != nil || len(l.Repos) != 1 || l.Repos[0].Result != readmodel.StoreOlder {
				t.Fatalf("%+v, %v", l, err)
			}

			before := sum(t, outside.db)
			at, to := filepath.Join(in.dir, rel), filepath.Join(outside.dir, rel)
			var emptyDir string
			if name == "backups" {
				emptyDir = realTemp(t)
				to = emptyDir
			} else if err := os.Rename(at, at+".was"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, at); err != nil {
				t.Fatal(err)
			}

			got := r.MigrateStore(ctx, l.Repos[0])
			if got.Result != StoreNotMigrated || got.Reason == "" || !got.Old || got.Backup != "" {
				t.Errorf("%+v", got)
			}
			if sum(t, outside.db) != before {
				t.Error("the store outside the registration changed")
			}
			outside.backupsAbsent(t)
			if emptyDir != "" {
				if es, err := os.ReadDir(emptyDir); err != nil || len(es) != 0 {
					t.Errorf("written through backups/: %v, %v", es, err)
				}
				if v := in.version(t); v != StoreVersion()-1 {
					t.Errorf("migrated without a copy: version %d", v)
				}
			}
		})
	}
}

// The registration changed after the reading: the row's key is asked of the registration
// as it is now, so a repository taken out of it is left.
func TestAttackReposMigrateUnregisteredAfterReading(t *testing.T) {
	t.Parallel()
	m := oldStore(t)
	cfg := xdg.ConfigDir(tenv(t))
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: m.dir})
	r := reposOf(t, tenv(t))
	l, err := r.Stores(ctx)
	if err != nil || len(l.Repos) != 1 {
		t.Fatalf("%+v, %v", l, err)
	}
	if err := os.WriteFile(filepath.Join(cfg, workspace.ReposFile), []byte("version = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := sum(t, m.db)
	got := r.MigrateStore(ctx, l.Repos[0])
	if got.Result != StoreNotMigrated || got.Reason != MigrateMissing || sum(t, m.db) != before {
		t.Errorf("%+v", got)
	}
	m.backupsAbsent(t)
}
