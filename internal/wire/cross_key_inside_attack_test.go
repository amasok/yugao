package wire

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/ghsync"
)

// #130: the cross view's two Opens do not use an approval key that lies inside the
// repository's work tree, its git folder, or the folder holding it (a sandbox can write
// those): the link is not checked out, while the same key outside works.
func TestCrossOpensRefuseKeyInsideTheRepository(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(filepath.Join(cs.configDir, approvalkey.FileName))
	if err != nil {
		t.Fatal(err)
	}
	top := f.repo.Dir
	folder := filepath.Dir(top)
	o := newOptions(append([]Option{WithEnv(tenv(t)), f.client()}, f.opts...))
	reader := ghsync.NewImporter(ghsync.ImportWith(o.newClient()))
	snap, err := cs.cache.snapshot()
	if err != nil || len(snap.byKey) == 0 {
		t.Fatalf("registry: %v (%d)", err, len(snap.byKey))
	}
	var entryKey string
	for k := range snap.byKey {
		entryKey = k
	}
	fo := registration(t, folder)

	// open the repository with the key at keyPath, through each Open, and sync its change.
	try := func(t *testing.T, keyPath string) map[string]error {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyPath, good, 0o600); err != nil {
			t.Fatal(err)
		}
		out := map[string]error{}
		for name, o := range map[string]struct {
			s    app.Syncers
			name string
		}{
			"registry": {registrySyncers{cache: cs.cache, key: keyPath, reader: reader}, entryKey},
			"folder":   {syncers{f: fo, key: keyPath, reader: reader}, filepath.Base(top)},
		} {
			s, closeFn, err := o.s.Open(ctx, o.name, "")
			if err != nil {
				t.Fatalf("%s open: %v", name, err)
			}
			_, out[name] = s.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true})
			closeFn()
		}
		return out
	}
	for name, err := range try(t, filepath.Join(t.TempDir(), approvalkey.FileName)) {
		if err != nil {
			t.Fatalf("a key outside (%s): %v", name, err)
		}
	}
	for place, p := range map[string]string{
		"top":    filepath.Join(top, "sub", approvalkey.FileName),
		"common": filepath.Join(top, ".git", approvalkey.FileName),
		"folder": filepath.Join(folder, "cfg", approvalkey.FileName),
	} {
		t.Run(place, func(t *testing.T) {
			for open, err := range try(t, p) {
				// The registry's Open has no containing folder (a registered repository
				// is anywhere): only the work tree and the git folder keep the key out.
				if place == "folder" && open == "registry" {
					continue
				}
				if err == nil {
					t.Errorf("%s Open used a key inside the %s", open, place)
				}
			}
		})
	}
}
