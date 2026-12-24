package tui

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the worktree chosen without the screen for another person's pull request (#203).

func theirsStart(t *testing.T, c *CrossModel) wtListMsg {
	t.Helper()
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	if c.confirm == nil {
		t.Fatal("the start was not asked")
	}
	msg, ok := runTheirsCmd(c.confirm.yes()).(wtListMsg)
	if !ok {
		t.Fatal("the worktrees were not read")
	}
	return msg
}

func TestAttackAutoZeroWorktreesIsTheOldError(t *testing.T) {
	t.Parallel()
	for name, note := range map[string]string{"none": "", "unreadable": "boom"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var wt string
			c := bareTheirsModel(t, readmodel.RepoWorktrees{Note: termsafe.VisibleText(note)}, &wt)
			msg := theirsStart(t, c)
			if cmd := c.gotWorktrees(msg); cmd != nil {
				t.Fatal("went on with no worktree")
			}
			if c.wtPick != nil || !c.isErr || c.status == "" || wt != "" {
				t.Fatalf("pick=%v isErr=%v status=%q wt=%q", c.wtPick, c.isErr, c.status, wt)
			}
		})
	}
}

func TestAttackAutoOneWorktree(t *testing.T) {
	t.Parallel()
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: []readmodel.WorktreeRow{wtRow("only")}, Head: "other"}, &wt)
	c.lastWT["web"] = "/w/gone"
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	em := throughWorktrees(t, c, c.confirm.yes())
	if em.req.wt != "/w/only" {
		t.Fatalf("wt = %q", em.req.wt)
	}
}

func TestAttackAutoLastAndHeadMissing(t *testing.T) {
	t.Parallel()
	rows := []readmodel.WorktreeRow{wtRow("a"), wtRow("b")}
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: rows, Head: "nowhere"}, &wt)
	c.lastWT["web"] = "/w/gone"
	msg := theirsStart(t, c)
	next := c.gotWorktrees(msg)
	if c.wtPick != nil {
		t.Fatal("screen shown")
	}
	em, ok := enteredOf(runTheirsCmd(next))
	if !ok || em.req.wt != "/w/a" {
		t.Fatalf("em = %+v ok=%v", em, ok)
	}
}

// A branch that merely contains the HEAD's name, or differs in case, is not the HEAD's.
func TestAttackAutoHeadIsExact(t *testing.T) {
	t.Parallel()
	rows := []readmodel.WorktreeRow{wtRow("a"), wtRow("main2"), wtRow("Main")}
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: rows, Head: "main"}, &wt)
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	em := throughWorktrees(t, c, c.confirm.yes())
	if em.req.wt != "/w/a" {
		t.Fatalf("wt = %q, want the first", em.req.wt)
	}
}

func TestAttackAutoStoreStates(t *testing.T) {
	t.Parallel()
	rows := []readmodel.WorktreeRow{wtRow("a"), wtRow("main")}
	for name, st := range map[string]string{
		"older":   readmodel.CrossOlder,
		"nodata":  readmodel.CrossNoData,
		"newer":   readmodel.CrossNewer,
		"unknown": readmodel.CrossUnreadable,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var wt string
			c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: rows, Head: "main"}, &wt)
			msg := wtOf(c, theirsStart(t, c), func(r *wtRead) { r.list.Store.Status = st })
			cmd := c.gotWorktrees(msg)
			if c.wtPick != nil {
				t.Fatal("screen shown")
			}
			if cmd != nil || wt != "" {
				t.Fatalf("entered without the store ready (wt %q)", wt)
			}
			switch st {
			case readmodel.CrossOlder:
				if c.mig == nil || c.mig.wt != "/w/main" || c.mig.req == nil || c.mig.req.pr != 34 {
					t.Fatalf("mig = %+v", c.mig)
				}
			case readmodel.CrossNoData:
				if c.confirm == nil {
					t.Fatal("no confirmation to create the store")
				}
			default:
				if !c.isErr {
					t.Fatal("no error shown")
				}
			}
		})
	}
}

// Another person's pull request of a started-in (here) or non-bare repository is not routed
// through the worktrees.
func TestAttackNonBareNotRouted(t *testing.T) {
	t.Parallel()
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{}, &wt)
	cr := c.repos["web"]
	cr.Bare = false
	c.repos["web"] = cr
	cmd := c.enterVia(enterReq{name: "web", change: "c-1"})
	if _, ok := runTheirsCmd(cmd).(wtListMsg); ok {
		t.Fatal("a non-bare repository read its worktrees")
	}
}

// One's own change (branch given) and one's own pull request (mine) still show the screen
// when no worktree matches.
func TestAttackOwnStillShowsScreen(t *testing.T) {
	t.Parallel()
	rows := []readmodel.WorktreeRow{wtRow("a"), wtRow("main")}
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: rows, Head: "main"}, &wt)
	cmd := c.toWorktree("web", wtFollow{branch: "feat/x", mine: &mineAsk{}})
	msg := runTheirsCmd(cmd).(wtListMsg)
	if readOf(msg.Reply).follow.auto {
		t.Fatal("mine is auto")
	}
	c.gotWorktrees(msg)
	if c.wtPick == nil || c.mineAsk != nil {
		t.Fatalf("pick=%v mineAsk=%v", c.wtPick, c.mineAsk)
	}
}

func TestAttackAutoStaleGenIgnored(t *testing.T) {
	t.Parallel()
	rows := []readmodel.WorktreeRow{wtRow("a"), wtRow("main")}
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{Rows: rows, Head: "main"}, &wt)
	msg := theirsStart(t, c)
	c.gen++
	if cmd := c.gotWorktrees(msg); cmd != nil || c.wtPick != nil || wt != "" {
		t.Fatal("a stale list was used")
	}
}

func TestAttackAutoReadError(t *testing.T) {
	t.Parallel()
	var wt string
	c := bareTheirsModel(t, readmodel.RepoWorktrees{}, &wt)
	msg := wtOf(c, theirsStart(t, c), func(r *wtRead) { r.err = errors.New("read failed") })
	if cmd := c.gotWorktrees(msg); cmd != nil || c.wtPick != nil || !c.isErr {
		t.Fatal("error not shown")
	}
}
