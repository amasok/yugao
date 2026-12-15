package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// p on a bare repository's row takes several places separated by , (openspec/changes/
// mcp-repos-bare design-mcp.md 4.1); the screen to choose a worktree then shows the
// worktrees of every place (design.md 3.1).
func TestCrossPlacesBareSeveral(t *testing.T) {
	t.Parallel()
	v := newBareView(t, gitfixture.FormDotGit)
	v.withStore(t)
	parent := filepath.Dir(v.b.Dir)
	v.b.WorktreeDir = parent
	v.b.AddWorktree("proj-wt-side", "side", true)
	v.b.WorktreeDir = v.b.Dir
	r := startCross(t, v.options())
	r.waitFor("gone/x → main")

	r.key("home", "p")
	r.waitFor("の直下はいつも探します")
	// Unchanged: nothing written.
	r.key("enter")
	r.waitFor("置き場所は変わっていません")

	r.key("p")
	r.waitFor("の直下はいつも探します")
	r.typeText(".,,x")
	r.key("enter")
	r.waitFor("空の置き場所があります")
	r.key("backspace", "backspace", "backspace", "backspace")
	r.typeText(". , " + parent)
	r.waitFor("古い yugao")
	r.key("enter")
	r.waitFor("PR 予定の場所を")
	b, err := os.ReadFile(v.cs.ConfigFile())
	if err != nil || !strings.Contains(string(b), "worktrees = [") || !strings.Contains(string(b), parent) {
		t.Fatalf("repos.toml = %s, %v", b, err)
	}

	r.firstRowEnter(v.b.Dir)
	r.waitFor("worktree を選ぶ")
	r.waitFor("proj-wt-side")
	screen := r.screen()
	for _, want := range []string{"main", "feat/x", "side"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}
	r.key("esc")
	r.waitFor("yugao ─ 横断")

	// The initial value is the places joined with ", ".
	r.key("home", "p")
	r.waitFor("> ., " + parent)
	r.key("esc")
}

// A place holding , cannot be given back by p: it is left to the CLI.
func TestCrossPlacesCommaLeftToCLI(t *testing.T) {
	t.Parallel()
	v := newBareView(t, gitfixture.FormNameGit)
	odd := filepath.Join(filepath.Dir(v.b.Dir), "a,b")
	if err := os.MkdirAll(odd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := v.cs.Cross.SetRepoWorktrees(t.Context(), me, v.b.Dir, []string{odd}); err != nil {
		t.Fatal(err)
	}
	r := startCross(t, v.options())
	r.waitFor(filepath.Base(v.b.Dir))
	r.key("home", "p")
	r.waitFor("CLI で直してください")
}
