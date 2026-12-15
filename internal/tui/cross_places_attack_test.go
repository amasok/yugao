package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// From the screen to choose a worktree, enter on the worktree beside an absolute place
// opens that worktree (through wire, store and git).
func TestCrossPlacesPickBesideAbsolute(t *testing.T) {
	t.Parallel()
	v := newBareView(t, gitfixture.FormDotGit)
	v.withStore(t)
	parent := filepath.Dir(v.b.Dir)
	v.b.WorktreeDir = parent
	side := v.b.AddWorktree("proj-wt-side", "side", true)
	v.b.WorktreeDir = v.b.Dir
	if err := v.cs.Cross.SetRepoWorktrees(t.Context(), me, v.b.Dir, []string{".", parent}); err != nil {
		t.Fatal(err)
	}
	r := startCross(t, v.options())
	r.waitFor("gone/x → main")
	r.firstRowEnter(v.b.Dir)
	r.waitFor("worktree を選ぶ")
	r.waitFor("proj-wt-side")
	// Move down until the cursor row is the side worktree.
	r.key("down", "down", "down")
	r.waitFor("▶ proj-wt-side")
	r.key("enter")
	r.inRepo(v.cs.Folder)
	if len(v.enters) != 1 || v.enters[0] != side.Dir {
		t.Errorf("opened %v, want %q", v.enters, side.Dir)
	}
}

// A normal repository takes one place: a line with , is not saved.
func TestCrossPlacesNormalCommaNotSaved(t *testing.T) {
	t.Parallel()
	cf, opt := plannedFolder(t)
	r := startCross(t, opt)
	r.waitFor("feat/x → main")
	before, _ := os.ReadFile(cf.cs.ConfigFile())
	r.key("home", "p")
	r.typeText(".a, .b")
	r.key("enter")
	r.waitFor("ふつうの形の置き場所は 1 か所です")
	after, _ := os.ReadFile(cf.cs.ConfigFile())
	if string(before) != string(after) {
		t.Errorf("repos.toml changed:\n%s\nwas:\n%s", after, before)
	}
	if strings.Contains(string(after), ".a") {
		t.Errorf("saved: %s", after)
	}
}
