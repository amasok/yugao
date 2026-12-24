//go:build !windows

package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on an absolute place crowded with what is not this repository's worktrees
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3 章 の 5).

func writeMk(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// crowd fills place with 150 other repositories (.git a folder), 60 worktrees of another
// bare repository and 60 fake gitfiles naming a record of b that does not exist.
func crowd(t *testing.T, place string, b *gitfixture.Bare, fakePrefix string) {
	t.Helper()
	for i := range 150 {
		if err := os.MkdirAll(filepath.Join(place, fmt.Sprintf("m-repo%03d", i), ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 60 {
		other := filepath.Join(place, fmt.Sprintf("n-other%03d", i))
		writeMk(t, filepath.Join(other, ".git"), "gitdir: /elsewhere/proj/.git/worktrees/x"+fmt.Sprint(i)+"\n")
	}
	for i := range 60 {
		id := fmt.Sprintf("fake%03d", i)
		writeMk(t, filepath.Join(place, fakePrefix+id, ".git"), "gitdir: "+filepath.Join(b.Common, "worktrees", id)+"\n")
	}
}

func findAbs(t *testing.T, b *gitfixture.Bare, place string) Worktrees {
	t.Helper()
	// The count bound is what is checked here: a long budget keeps a loaded machine
	// (go test -race ./...) from turning the rest into More by time.
	pr := osProbe()
	pr.budget = time.Minute
	w, err := pr.findWorktrees(b.Dir, Places{place}, os.Getenv("HOME"), xdg.ConfigDir(env.OS()), "")
	err = worktreesErr(err)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func addReal(t *testing.T, b *gitfixture.Bare, place string, n int, prefix string) {
	t.Helper()
	b.WorktreeDir = place
	for i := range n {
		b.AddWorktree(fmt.Sprintf("%s%d", prefix, i), fmt.Sprintf("br-%s%d", prefix, i), true)
	}
	b.WorktreeDir = b.Dir
}

// Others are neither listed nor counted; the fakes are Excluded; the 50 bound makes the
// rest More. Real worktrees sort before the fakes here.
func TestWorktreesPlacesCrowdedRealFirst(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	place := filepath.Join(filepath.Dir(b.Dir), "crowd")
	addReal(t, b, place, 3, "a-real")
	crowd(t, place, b, "z-fake")
	w := findAbs(t, b, place)
	// main and feat first (P), 3 real, then fakes up to 50 in all.
	if len(w.List) != 5 || w.Excluded != 45 || w.NoBranch != 0 || w.More != 15 {
		t.Errorf("List %d Excluded %d NoBranch %d More %d, want 5 45 0 15", len(w.List), w.Excluded, w.NoBranch, w.More)
	}
	for _, x := range w.List {
		if strings.Contains(x.Dir, "m-repo") || strings.Contains(x.Dir, "n-other") || strings.Contains(x.Dir, "fake") {
			t.Errorf("listed %q", x.Dir)
		}
	}
}

// The fakes sort first: they use the bound up and the real ones are More, not Excluded.
func TestWorktreesPlacesCrowdedFakesFirst(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	place := filepath.Join(filepath.Dir(b.Dir), "crowd")
	addReal(t, b, place, 3, "z-real")
	crowd(t, place, b, "a-fake")
	w := findAbs(t, b, place)
	if len(w.List) != 2 || w.Excluded != 48 || w.More != 15 {
		t.Errorf("List %d Excluded %d More %d, want 2 48 15", len(w.List), w.Excluded, w.More)
	}
	if w.Unusable != 0 {
		t.Errorf("Unusable %d", w.Unusable)
	}
}

// Worktrees of the other bare repository, a gitfile naming the other's record and a
// folder named like a candidate are not this repository's.
func TestWorktreesPlacesOtherBareNotCounted(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	o := gitfixture.NewBare(t, gitfixture.FormDotGit)
	place := filepath.Join(filepath.Dir(b.Dir), "shared")
	o.WorktreeDir = place
	for i := range 60 {
		o.AddWorktree(fmt.Sprintf("o%02d", i), fmt.Sprintf("o-%d", i), true)
	}
	w := findAbs(t, b, place)
	if len(w.List) != 2 || w.Excluded != 0 || w.More != 0 || w.NoBranch != 0 {
		t.Errorf("%+v", w)
	}
}

// A child of the place that is a link (to a real worktree of this repository, or to a
// folder that does not exist) is neither listed, counted, nor followed.
func TestWorktreesPlacesChildLinkNotFollowed(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	place := filepath.Join(filepath.Dir(b.Dir), "linky")
	addReal(t, b, place, 1, "r")
	if err := os.Symlink(filepath.Join(place, "r0"), filepath.Join(place, "ln-real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(place, "nowhere"), filepath.Join(place, "ln-dead")); err != nil {
		t.Fatal(err)
	}
	// A link whose target is a folder holding a gitfile naming this repository.
	outside := filepath.Join(t.TempDir(), "out")
	writeMk(t, filepath.Join(outside, ".git"), "gitdir: "+filepath.Join(b.Common, "worktrees", "r0")+"\n")
	if err := os.Symlink(outside, filepath.Join(place, "ln-out")); err != nil {
		t.Fatal(err)
	}
	// A link in place of a worktree's .git.
	bad := filepath.Join(place, "bad")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(place, "r0", ".git"), filepath.Join(bad, ".git")); err != nil {
		t.Fatal(err)
	}
	w := findAbs(t, b, place)
	if got := len(w.List); got != 3 { // main, feat, r0
		t.Errorf("List %d: %+v", got, w.List)
	}
	if w.Excluded != 0 || w.More != 0 || w.NoBranch != 0 {
		t.Errorf("counted: %+v", w)
	}
	for _, x := range w.List {
		if strings.Contains(x.Dir, "ln-") || strings.Contains(x.Dir, "bad") {
			t.Errorf("listed %q", x.Dir)
		}
	}
}

// A place that others can write (0777) is still the user's: its worktrees are found.
func TestWorktreesPlacesWritableByOthers(t *testing.T) {
	t.Parallel()
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	place := filepath.Join(filepath.Dir(b.Dir), "open")
	addReal(t, b, place, 2, "w")
	if err := os.Chmod(place, 0o777); err != nil {
		t.Fatal(err)
	}
	w := findAbs(t, b, place)
	if len(w.List) != 4 || w.Excluded != 0 || w.Unusable != 0 {
		t.Errorf("0777 place: %+v", w)
	}
}

// The more than 8 places are refused whatever the form; an unreadable place is left out
// and counted while the rest is looked in.
func TestWorktreesPlacesUnreadableLeftOut(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	good := filepath.Join(filepath.Dir(b.Dir), "good")
	addReal(t, b, good, 1, "g")
	closed := filepath.Join(filepath.Dir(b.Dir), "closed")
	if err := os.MkdirAll(closed, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o755) })
	w, err := repoWorktrees(b.Dir, Places{closed, good}, os.Getenv("HOME"), xdg.ConfigDir(env.OS()))
	if err != nil {
		t.Fatal(err)
	}
	if w.Unusable != 1 || len(w.List) != 3 {
		t.Errorf("%+v", w)
	}
	nine := make(Places, 9)
	for i := range nine {
		nine[i] = filepath.Join(good, fmt.Sprint(i))
	}
	if _, err := repoWorktrees(b.Dir, nine, os.Getenv("HOME"), ""); err == nil {
		t.Error("nine places looked in")
	}
}
