//go:build !windows

package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

// When worktrees are read, a place written by hand that holds or is inside the settings'
// or the state's folder is left out and counted as unusable (openspec/changes/
// mcp-repos-bare design.md 2・3 章), as CheckPlaces refuses it when written.
func TestWorktreesPlacesRefusedFoldersWhenRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, cfg, state string }{
		{"state", "", "st"},
		{"settings", "cfg", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			x := newPlaces(t)
			in := filepath.Join(x.parent, "plain", "inner")
			cfg := t.TempDir()
			if c.cfg != "" {
				cfg = filepath.Join(x.parent, "plain")
			}
			r := NewRegistry(cfg, os.Getenv("HOME"))
			if c.state != "" {
				r = r.WithStateDir(filepath.Join(x.parent, "plain"))
			}
			if err := os.MkdirAll(in, 0o755); err != nil {
				t.Fatal(err)
			}
			// x.parent holds plain (and the worktree proj-wt-side); plain/inner is inside it.
			w, err := r.RepoWorktrees(x.b.Dir, Places{x.parent, in})
			if err != nil {
				t.Fatal(err)
			}
			if got := branches(w); got != "feat=feat/x,main=main" {
				t.Errorf("rows %q: a refused place was looked in", got)
			}
			if w.Unusable != 2 {
				t.Errorf("Unusable = %d, want 2", w.Unusable)
			}
		})
	}
}
