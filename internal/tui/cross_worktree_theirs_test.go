package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Another person's pull request of a bare repository with several worktrees (#203): its
// review needs only the head and base fetched into the common directory, so no screen to
// choose a worktree is shown. The worktree gone in by is the one opened before, else the
// one on the bare repository's HEAD, else the first. One's own changes still choose.

func wtRow(name string) readmodel.WorktreeRow {
	return readmodel.WorktreeRow{Dir: termsafe.VisibleText(name), Branch: termsafe.VisibleText(name),
		Open: termsafe.VisibleText("/w/" + name)}
}

// bareTheirsModel is a model with the bare repository "web" registered (its store OK), its
// worktrees list, and the worktree gone in by recorded in *wt.
func bareTheirsModel(t *testing.T, list readmodel.RepoWorktrees, wt *string) *CrossModel {
	t.Helper()
	list.Store = readmodel.CrossRepo{Status: readmodel.CrossOK}
	c := newCrossAll(context.Background(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1,
		Worktrees: func(context.Context, string) (readmodel.RepoWorktrees, error) { return list, nil },
		EnterWorktree: func(_ context.Context, _, w string, _ WorktreeEnter) (Options, func() error, error) {
			*wt = w
			return Options{Poll: -1, SyncPoll: -1}, nil, nil
		}})
	t.Cleanup(c.Close)
	c.reg.Repos = []app.RegisteredRepo{{Key: "web", Name: "web", GitHub: "octo/web"}}
	c.repos["web"] = readmodel.CrossRepo{Key: "web", Name: "web", Status: readmodel.CrossOK, Bare: true}
	return c
}

// throughWorktrees runs cmd (the worktrees read), hands its message to the model, and runs
// what follows; it fails when the screen to choose is shown.
func throughWorktrees(t *testing.T, c *CrossModel, cmd tea.Cmd) enteredMsg {
	t.Helper()
	msg, ok := runTheirsCmd(cmd).(wtListMsg)
	if !ok {
		t.Fatalf("the worktrees were not read: %#v", msg)
	}
	next := c.gotWorktrees(msg)
	if c.wtPick != nil {
		t.Fatal("the screen to choose a worktree was shown")
	}
	em, ok := runTheirsCmd(next).(enteredMsg)
	if !ok {
		t.Fatalf("not gone in (status %q)", c.status)
	}
	return em
}

func TestBareTheirsChoosesTheWorktreeItself(t *testing.T) {
	t.Parallel()
	rows := []readmodel.WorktreeRow{wtRow("a"), wtRow("main"), wtRow("z")}
	for name, tc := range map[string]struct {
		head, last, want string
	}{
		"the one opened before": {head: "main", last: "/w/z", want: "/w/z"},
		"the bare HEAD's":       {head: "main", want: "/w/main"},
		"the first":             {want: "/w/a"},
		"before gone, HEAD's":   {head: "main", last: "/w/gone", want: "/w/main"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var wt string
			c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: rows, Head: termsafe.VisibleText(tc.head)}, &wt)
			if tc.last != "" {
				c.lastWT["web"] = tc.last
			}
			c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
			if c.confirm == nil {
				t.Fatal("the start was not asked")
			}
			em := throughWorktrees(t, c, c.confirm.yes())
			if em.req.wt != tc.want || wt != tc.want {
				t.Fatalf("wt = %q (entered %q), want %q", em.req.wt, wt, tc.want)
			}
			if em.req.pr != 34 || em.req.expect != "octo/web" || em.req.name != "web" {
				t.Fatalf("req = %+v", em.req)
			}
		})
	}
}

// Its open change (from GitHub's list, or the theirs row) is gone into the same way.
func TestBareTheirsOpenChangeChoosesItself(t *testing.T) {
	t.Parallel()
	list := readmodel.RepoWorktrees{Rows: []readmodel.WorktreeRow{wtRow("a"), wtRow("main")}, Head: termsafe.VisibleText("main")}
	var wt string
	c := bareTheirsModel(t, list, &wt)
	cr := c.repos["web"]
	cr.Theirs = map[int]string{34: "c-34"}
	c.repos["web"] = cr
	em := throughWorktrees(t, c, c.enterItem(otherRow("web", 34, "octocat", "Fix parser")))
	if em.req.change != "c-34" || em.req.wt != "/w/main" {
		t.Fatalf("req = %+v", em.req)
	}
	th := &readmodel.TheirsRow{ChangeID: "c-35"}
	em = throughWorktrees(t, c, c.enterItem(crossItem{kind: itemTheirs, repo: "web", th: th}))
	if em.req.change != "c-35" || em.req.wt != "/w/main" {
		t.Fatalf("theirs row: req = %+v", em.req)
	}
}

// Fetched as a bare repository first (not here before), then started: no screen either.
func TestBareTheirsAfterFetchChoosesItself(t *testing.T) {
	t.Parallel()
	list := readmodel.RepoWorktrees{Rows: []readmodel.WorktreeRow{wtRow("a"), wtRow("main")}, Head: termsafe.VisibleText("main")}
	var wt string
	c := bareTheirsModel(t, list, &wt)
	peek := fetchPeekMsg{key: "web", repo: readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNoData, Bare: true},
		follow: &fetchFollow{pr: 34, label: "PR #34", expect: "octo/web"}}
	c.gotFetchPeek(peek)
	if c.confirm == nil {
		t.Fatal("the start was not asked")
	}
	em := throughWorktrees(t, c, c.confirm.yes())
	if em.req.pr != 34 || em.req.wt != "/w/main" {
		t.Fatalf("req = %+v", em.req)
	}
}

// One's own change whose branch has no worktree still shows the screen, its cursor on
// the default.
func TestBareOwnChangeStillChooses(t *testing.T) {
	t.Parallel()
	list := readmodel.RepoWorktrees{Rows: []readmodel.WorktreeRow{wtRow("a"), wtRow("main")}, Head: termsafe.VisibleText("main")}
	var wt string
	c := bareTheirsModel(t, list, &wt)
	row := &readmodel.CrossRow{ChangeID: "c-1", Head: termsafe.VisibleText("feat/x")}
	msg, ok := runTheirsCmd(c.enterItem(crossItem{kind: itemChange, repo: "web", row: row})).(wtListMsg)
	if !ok {
		t.Fatal("the worktrees were not read")
	}
	if cmd := c.gotWorktrees(msg); cmd != nil {
		t.Fatal("went in without the screen")
	}
	if c.wtPick == nil || c.wtPick.cursor != 1 {
		t.Fatalf("wtPick = %+v", c.wtPick)
	}
}
