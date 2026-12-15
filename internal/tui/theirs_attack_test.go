package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The row of another person's pull request in the cross-repo view (review-others stage 2,
// design-theirs.md 3.1): enter asks first (with nothing of the pull request unsanitized),
// y goes into the repository to start it, an open change of it is opened with no question,
// and esc asks nothing and starts nothing.

type enterCalls struct {
	names atomic.Int32
	last  atomic.Value // string
}

func crossWithStub(t *testing.T) (*CrossModel, *enterCalls) {
	t.Helper()
	cf := newCrossFolder(t)
	calls := &enterCalls{}
	opt := cf.options()
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		calls.names.Add(1)
		calls.last.Store(name)
		return cf.enter(ctx, name, migrate, from)
	}
	c := newCrossAll(context.Background(), opt)
	t.Cleanup(c.Close)
	// The registration the pull requests were read of.
	c.reg.Repos = []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}, {Name: "web", GitHub: "octo/web"}}
	return c, calls
}

// A registered repository with no GitHub owner/name: nothing to check the start against,
// so nothing is asked nor started.
func TestAttackEnterOtherOfNoGitHubIsRefused(t *testing.T) {
	t.Parallel()
	c, calls := crossWithStub(t)
	c.reg.Repos = []app.RegisteredRepo{{Name: "repo"}}
	if cmd := c.enterItem(otherRow("repo", 7, "octocat", "Fix parser")); cmd != nil || c.confirm != nil || !c.isErr {
		t.Errorf("cmd %v, confirm %v, status %q", cmd != nil, c.confirm, c.status)
	}
	if calls.names.Load() != 0 {
		t.Error("entered")
	}
}

func otherRow(repo string, n int, author, title string) crossItem {
	// Made as app makes it (readmodel.OtherPROf): the TUI draws the Texts as they are (#155 段 b).
	pr := readmodel.OtherPROf(repo, review.OtherPR{Repo: repo, Number: n, Author: author, Title: title})
	return crossItem{kind: itemOther, repo: repo, pr: &pr}
}

func runTheirsCmd(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestAttackEnterOtherAsksFirstAndNeverStartsOnItsOwn(t *testing.T) {
	t.Parallel()
	c, calls := crossWithStub(t)
	cmd := c.enterItem(otherRow("repo", 7, "al\x1b]0;x\x07ice‮", "Fix \x1b[2Jparser⁦"))
	if cmd != nil {
		t.Fatal("enter did something before the user said y")
	}
	if c.confirm == nil {
		t.Fatal("no confirmation")
	}
	for _, bad := range []string{"\x1b", "\x07", "‮", "⁦"} {
		if strings.Contains(c.confirm.text, bad) {
			t.Errorf("the confirmation holds %q: %q", bad, c.confirm.text)
		}
	}
	if !strings.Contains(c.confirm.text, "PR #7") || !strings.Contains(c.confirm.text, "チェックアウトしません") {
		t.Errorf("text = %q", c.confirm.text)
	}
	if calls.names.Load() != 0 {
		t.Error("the repository was entered before y")
	}
	// esc: nothing starts.
	c.Update(keyMsg("esc"))
	if calls.names.Load() != 0 || c.confirm != nil {
		t.Errorf("after esc: entered %d, confirm %v", calls.names.Load(), c.confirm)
	}
}

func TestAttackEnterOtherYGoesIn(t *testing.T) {
	t.Parallel()
	c, calls := crossWithStub(t)
	c.enterItem(otherRow("repo", 7, "octocat", "Fix parser"))
	if c.confirm == nil {
		t.Fatal("no confirmation")
	}
	msg := runTheirsCmd(c.confirm.yes())
	if msg == nil {
		t.Fatal("y did nothing")
	}
	if calls.names.Load() != 1 || calls.last.Load() != "repo" {
		t.Errorf("entered %d times, last %v", calls.names.Load(), calls.last.Load())
	}
	em, ok := msg.(enteredMsg)
	if !ok || em.req.pr != 7 || em.req.change != "" || em.req.expect != "octo/hello" {
		t.Fatalf("msg = %#v", msg)
	}
	if em.close != nil {
		defer em.close()
	}
}

func TestAttackEnterOtherWithAnOpenChangeAsksNothing(t *testing.T) {
	t.Parallel()
	c, calls := crossWithStub(t)
	c.repos["repo"] = readmodel.CrossRepo{Name: "repo", Theirs: map[int]string{7: "chg_01J0000000000000000000AAAA"}}
	cmd := c.enterItem(otherRow("repo", 7, "octocat", "Fix parser"))
	if c.confirm != nil {
		t.Errorf("asked: %q", c.confirm.text)
	}
	if cmd == nil {
		t.Fatal("did not open")
	}
	msg := runTheirsCmd(cmd)
	if em, ok := msg.(enteredMsg); !ok || em.req.change != "chg_01J0000000000000000000AAAA" || em.req.pr != 0 {
		t.Errorf("msg = %#v", msg)
	} else if em.close != nil {
		defer em.close()
	}
	if calls.names.Load() != 1 {
		t.Errorf("entered %d times", calls.names.Load())
	}
	// Another number of the same repository is not the open one.
	c.confirm = nil
	if cmd := c.enterItem(otherRow("repo", 8, "octocat", "Other")); cmd != nil || c.confirm == nil {
		t.Error("#8 was opened by #7's change")
	}
	// Another repository's same number is not either.
	c.confirm = nil
	if cmd := c.enterItem(otherRow("web", 7, "octocat", "Other")); cmd != nil || c.confirm == nil {
		t.Error("web #7 was opened by repo's #7 change")
	}
}
