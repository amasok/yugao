package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the dashboard after a merge (#258): keys, late answers, small screens and
// strings that drive a terminal.

// Only y removes: every other key drops the question.
func TestAttackDashCleanOnlyY(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"n", "N", "enter", "esc", "space", "X", "j", "1", "q", "?", "ctrl+y"} {
		cl := &fakeCleaner{retry: retryPlan()}
		c := leftModel(t, cl)
		c.Update(pressMsg(t, c, "X"))
		cl.log = nil
		_, cmd := c.Update(keyMsg(k))
		runAll(c, cmd)
		if c.after.busy || c.confirm != nil || strings.Contains(cl.said(), "retry") {
			t.Errorf("%s: busy %v, %q", k, c.after.busy, cl.said())
		}
		rpress(c, "y")
		if strings.Contains(cl.said(), "retry") {
			t.Errorf("%s then y: %q", k, cl.said())
		}
	}
}

// y twice removes once, and X while it runs asks nothing.
func TestAttackDashCleanDoubleY(t *testing.T) {
	t.Parallel()
	cl := &fakeCleaner{retry: retryPlan()}
	c := leftModel(t, cl)
	c.Update(pressMsg(t, c, "X"))
	cl.log = nil
	msg := pressMsg(t, c, "y")
	_, cmd := c.Update(keyMsg("y"))
	runAll(c, cmd)
	if _, cmd = c.Update(keyMsg("X")); cmd != nil {
		t.Error("X while it runs does something")
		runAll(c, cmd)
	}
	c.Update(msg)
	if n := strings.Count(cl.said(), "retry:"); n != 1 {
		t.Errorf("%d runs: %q", n, cl.said())
	}
}

// An answer that comes after the user moved on asks nothing.
func TestAttackDashCleanLateAnswer(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{
		"another row":     {"k"},
		"there and back":  {"k", "j"},
		"another section": {"1"},
		"and back":        {"1", "2"},
		"the help":        {"?"},
		"the filter":      {"/"},
	} {
		cl := &fakeCleaner{retry: retryPlan()}
		c := leftModel(t, cl)
		msg := pressMsg(t, c, "X")
		rpress(c, keys...)
		c.Update(msg)
		if c.confirm != nil {
			t.Errorf("%s: asked %q", name, c.confirm.text)
		}
		cl.log = nil
		rpress(c, "y")
		if strings.Contains(cl.said(), "retry") {
			t.Errorf("%s: %q", name, cl.said())
		}
	}
	// The first X's answer after a second X is dropped too.
	cl := &fakeCleaner{retry: retryPlan()}
	c := leftModel(t, cl)
	first := pressMsg(t, c, "X")
	second := pressMsg(t, c, "X")
	c.Update(first)
	if c.confirm != nil {
		t.Error("the first answer asked")
	}
	c.Update(second)
	if c.confirm == nil {
		t.Error("the second did not")
	}
}

// However small the screen, a question on it keeps its (y/N).
func TestAttackDashCleanSmallScreen(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 24, 40, 60} {
		for _, h := range []int{6, 10, 14} {
			cl := &fakeCleaner{retry: retryPlan()}
			c := leftModel(t, cl)
			c.width, c.height = w, h
			c.Update(pressMsg(t, c, "X"))
			if s := drawn(c); c.confirm != nil && !strings.Contains(s, "(y/N)") {
				t.Errorf("%dx%d asks unseen:\n%s", w, h, s)
			}
		}
	}
}

const evilDash = "a\x1b]52;c;aGk=\x07b\x1b[2Jc\u202ed\ne\rf\tg"

// Titles, paths, branches and file names do not drive the terminal.
func TestAttackDashMergedStrings(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 120} {
		for _, ago := range []time.Duration{time.Hour, 72 * time.Hour} {
			m := mergedRow31(ago, leftRow(review.CleanupWorktree, review.CleanupKept, review.KeptDirty))
			// As the store's values come to the screen.
			x := xrow("tasknote", mergedID, "user")
			x.State, x.PRNumber, x.PRState = "closed", 31, review.PRMerged
			x.Title, x.Base = termsafe.VisibleText(evilDash), termsafe.VisibleText(evilDash)
			m.CrossRow = x
			cl := &fakeCleaner{retry: readmodel.RetryPlan{ChangeID: mergedID, ApprovalID: "apr_1", Steps: []readmodel.CleanupDone{
				{Step: review.CleanupWorktree, Shown: termsafe.PathText("/tmp/" + evilDash)},
				{Step: review.CleanupBranch, Shown: termsafe.VisibleText(evilDash)}}}}
			opt := reposOpts()
			c := mergedModel(t, opt, w, m)
			check := func(what string) {
				s := c.render()
				for _, bad := range []string{"\x1b]52", "\x1b[2J", "\u202e", "\x07", "\r", "\t"} {
					if strings.Contains(s, bad) {
						t.Errorf("%d %s %s: %q is drawn", w, ago, what, bad)
					}
				}
				if n := len(strings.Split(s, "\n")); n != 30 {
					t.Errorf("%d %s %s: %d lines", w, ago, what, n)
				}
			}
			rpress(c, "G")
			check("row")
			ask := c.leftAsk(cl.retry, w)
			if strings.ContainsAny(ask, "\x1b\n\r\x07\u202e") {
				t.Errorf("ask %q", ask)
			}
		}
	}
}

// At 24 hours a merged row is gone; a step pending is not left at ten minutes exactly.
func TestAttackDashMergedBoundaries(t *testing.T) {
	t.Parallel()
	m := mergedRow31(review.MergedShown - time.Nanosecond)
	if !m.Recent(reposNow) || m.Recent(reposNow.Add(time.Nanosecond)) {
		t.Error("24 hours")
	}
	p := mergedRow31(review.CleanupAuto, leftRow(review.CleanupWorktree, review.CleanupPending, ""))
	if len(p.Left(reposNow)) != 0 || len(p.Left(reposNow.Add(time.Nanosecond))) != 1 {
		t.Error("10 minutes")
	}
	// A step another process is doing is not left while its lease runs.
	r := leftRow(review.CleanupWorktree, review.CleanupRunning, "")
	r.Owner, r.LeaseUntil = "cl_1", reposNow.Add(time.Second)
	q := mergedRow31(time.Hour, r)
	if len(q.Left(reposNow)) != 0 || len(q.Left(reposNow.Add(time.Second))) != 1 {
		t.Error("the lease")
	}
	// A time ahead of this clock: nothing to remove of a step still waiting.
	f := mergedRow31(-time.Hour, leftRow(review.CleanupWorktree, review.CleanupPending, ""))
	if len(f.Left(reposNow)) != 0 {
		t.Error("the future")
	}
}
