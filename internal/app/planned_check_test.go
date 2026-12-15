package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/readmodel"
)

// The worktree of a planned branch looked at again before its review starts (#139, ADR
// 0006 の段 3 ⑤; openspec/changes/archive/2026-12-09-cross-planned design.md 4.2 の 1):
// Cross.CheckPlanned on the registration's fake. How wire reads a worktree (its HEAD
// rewritten or detached, its folder swapped for a link) and what it opens after the check
// (git's check of the branch, the store made only when shown there was none) is tested in
// wire.

// checkFolders is a registration with the worktrees of each repository, the places asked
// recorded.
type checkFolders struct {
	fakeFolders
	wts map[string]Worktrees

	mu    sync.Mutex
	asked []string // key + " " + dir
}

func (c *checkFolders) Worktrees(_ context.Context, key string, dir []string) (Worktrees, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, key+" "+strings.Join(dir, "|"))
	return c.wts[key], nil
}

// checkPeeker is headsPeeker made a Peeker too (the cross-repo view's).
type checkPeeker struct{ *headsPeeker }

func (checkPeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) {
	return readmodel.CrossRepo{Name: name, Status: readmodel.CrossNoData}, nil
}

// newCheck is repo (with a store, no change of its own) and web (no store), their
// worktrees under .worktrees.
func newCheck() (*Cross, *checkFolders) {
	f := &checkFolders{wts: map[string]Worktrees{
		"repo": {List: []Worktree{{".worktrees/add-cache", "add-cache"}, {".worktrees/x", "feat/x"}}},
		"web":  {List: []Worktree{{".worktrees/search", "feat/search"}}},
	}}
	f.reg = Registration{Worktrees: ".worktrees", Repos: []RegisteredRepo{{Name: "repo"}, {Name: "web"}}}
	h := &headsPeeker{status: map[string]string{"repo": readmodel.CrossOK, "web": readmodel.CrossNoData}}
	return NewCross(f, checkPeeker{h}, &fakeOthers{}, &fakeSyncers{}, newClock(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC))), f
}

// A worktree that still names the shown branch passes; one that names another branch,
// is no longer there, or is another worktree's folder is ErrBranchChanged.
func TestCheckPlannedBranchChanged(t *testing.T) {
	t.Parallel()
	c, f := newCheck()
	ctx := context.Background()
	if err := c.CheckPlanned(ctx, "repo", ".worktrees/add-cache", "add-cache"); err != nil {
		t.Fatalf("err = %v", err)
	}
	for _, dir := range []string{".worktrees/none", ".worktrees/x"} {
		if err := c.CheckPlanned(ctx, "repo", dir, "add-cache"); !errors.Is(err, ErrBranchChanged) {
			t.Errorf("%s: err = %v", dir, err)
		}
	}
	// Its HEAD rewritten after the confirmation.
	f.wts["repo"] = Worktrees{List: []Worktree{{".worktrees/add-cache", "other"}}}
	if err := c.CheckPlanned(ctx, "repo", ".worktrees/add-cache", "add-cache"); !errors.Is(err, ErrBranchChanged) {
		t.Errorf("rewritten: err = %v", err)
	}
	// Its HEAD detached: no branch, not in the list.
	f.wts["repo"] = Worktrees{NoBranch: 1}
	if err := c.CheckPlanned(ctx, "repo", ".worktrees/add-cache", "add-cache"); !errors.Is(err, ErrBranchChanged) {
		t.Errorf("detached: err = %v", err)
	}
}

// Arguments that are not a row of the section are refused (as it is, no folder made
// equal to another, no prefix of the branch).
func TestCheckPlannedAttackNotARow(t *testing.T) {
	t.Parallel()
	c, f := newCheck()
	ctx := context.Background()
	for _, a := range []struct{ key, dir, branch string }{
		{"web", "", "feat/search"},
		{"web", ".", "feat/search"},
		{"web", "../web/.worktrees/search", "feat/search"},
		{"web", ".worktrees/../.worktrees/search", "feat/search"},
		{"web", "/folder/web/.worktrees/search", "feat/search"},
		{"web", ".worktrees/search/", "feat/search"},
		{"web", ".worktrees/search", ""},
		{"web", ".worktrees/search", "main"},
		{"web", ".worktrees/search", "feat/search\n"},
		{"web", ".worktrees/search", "refs/heads/feat/search"},
		{"web", ".worktrees/search", "feat/"},
		{"repo", ".worktrees/search", "feat/search"},
		{"", ".worktrees/search", "feat/search"},
		{"../web", ".worktrees/search", "feat/search"},
		{"nope", ".worktrees/search", "feat/search"},
		{"WEB", ".worktrees/search", "feat/search"},
	} {
		if err := c.CheckPlanned(ctx, a.key, a.dir, a.branch); err == nil {
			t.Errorf("%+v: passed", a)
		}
	}
	for _, q := range f.asked {
		if k, _, _ := strings.Cut(q, " "); k != "web" && k != "repo" {
			t.Errorf("the worktrees of %q were looked for", k)
		}
	}
	if err := c.CheckPlanned(ctx, "web", ".worktrees/search", "feat/search"); err != nil {
		t.Errorf("the row: err = %v", err)
	}
}

// A branch over MaxPlannedBranch characters: the row's Branch is cut and its Head whole;
// only the whole one passes the check.
func TestCheckPlannedAttackLongBranch(t *testing.T) {
	t.Parallel()
	c, f := newCheck()
	ctx := context.Background()
	long := "feat/" + strings.Repeat("x", 195)
	f.wts["repo"] = Worktrees{List: []Worktree{{".worktrees/long", long}}}
	p, err := c.Planned(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var row *readmodel.PlannedRow
	for i := range p.Rows {
		if p.Rows[i].Worktree == ".worktrees/long" {
			row = &p.Rows[i]
		}
	}
	if row == nil {
		t.Fatalf("no row of the long branch: %+v", p)
	}
	if n := utf8.RuneCountInString(string(row.Branch)); n > readmodel.MaxPlannedBranch || string(row.Head) != long {
		t.Fatalf("branch has %d characters, head %q", n, row.Head)
	}
	if err := c.CheckPlanned(ctx, "repo", string(row.Worktree), string(row.Branch)); !errors.Is(err, ErrBranchChanged) {
		t.Errorf("cut branch: err = %v", err)
	}
	if err := c.CheckPlanned(ctx, "repo", string(row.Worktree), string(row.Head)); err != nil {
		t.Errorf("whole branch: err = %v", err)
	}
}

// No place, a refused registration, or a repository whose worktrees are not read (a
// duplicate, missing or bare): refused before any worktree is looked for. A repository's
// own place is the one looked under.
func TestCheckPlannedAttackNoPlace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, f := newCheck()
	f.reg.Worktrees = ""
	// (The registration's reason, as the planned branches' reading says it.)
	if err := c.CheckPlanned(ctx, "web", ".worktrees/search", "feat/search"); err == nil || err.Error() != ErrNoPlannedPlace.Error() {
		t.Errorf("no place: err = %v", err)
	}
	f.reg.Worktrees, f.reg.Refused = ".worktrees", "設定のフォルダが、開いたフォルダの中にあります"
	if err := c.CheckPlanned(ctx, "web", ".worktrees/search", "feat/search"); err == nil || err.Error() != f.reg.Refused {
		t.Errorf("refused: err = %v", err)
	}
	f.reg.Refused = ""
	for name, spoil := range map[string]func(r *RegisteredRepo){
		"duplicate": func(r *RegisteredRepo) { r.Duplicate = true },
		"missing":   func(r *RegisteredRepo) { r.Form = FormMissing },
		// form 3 (name.git) with no place of its own; forms 1 and 2 look right under it
		// (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 3 章).
		"bare name.git": func(r *RegisteredRepo) { r.Form, r.NeedsPlace = FormBare, true },
	} {
		f.reg.Repos[1] = RegisteredRepo{Name: "web"}
		spoil(&f.reg.Repos[1])
		if err := c.CheckPlanned(ctx, "web", ".worktrees/search", "feat/search"); !errors.Is(err, ErrNoPlannedPlace) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(f.asked) != 0 {
		t.Errorf("worktrees looked for: %v", f.asked)
	}
	f.reg.Repos[1] = RegisteredRepo{Name: "web", Worktrees: []string{".w"}}
	_ = c.CheckPlanned(ctx, "web", ".worktrees/search", "feat/search")
	if len(f.asked) != 1 || f.asked[0] != "web .w" {
		t.Errorf("asked = %v", f.asked)
	}
}
