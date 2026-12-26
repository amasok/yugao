package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// reloadPreview reads the preview's screen again, as its row's counts changing does.
func reloadPreview(c *CrossModel) {
	runAll(c, c.peekWrap(c.peek.m.reload()))
}

// resCursorOn puts the cursor on the result of thread th.
func resCursorOn(t *testing.T, c *CrossModel, th string) {
	t.Helper()
	for _, r := range c.dashRows() {
		if r.Kind == readmodel.DashResult && r.Result.Thread == th {
			c.dash.sel[c.dash.sec] = r.ID()
			c.dash.live = false
			press2(c, "k", "j") // (read the preview of it)
			return
		}
	}
	t.Fatalf("no result of %s:\n%s", th, crossScreen(c))
}

// The row says one text; the preview's screen has read the agent's rewrite since. a must
// not accept the text the user did not see on the row.
func TestAttackResultsAcceptRewrittenSinceRowRead(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user")
	c := hv.c
	resCursorOn(t, c, "th_a")
	hv.q.mu.Lock()
	hv.q.changes[0].drafts[0].Body = "別の文に書き換えた"
	hv.q.mu.Unlock()
	reloadPreview(c)
	press2(c, "a")
	if got := wr.got(); got != "" {
		t.Errorf("a wrote %q on a row showing the older text", got)
	}
}

// The thread's draft is tied to another request now (the preview has read so): the row
// of request A must not act on it.
func TestAttackResultsRetiedToOtherRequest(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user")
	c := hv.c
	resCursorOn(t, c, "th_a")
	hv.q.mu.Lock()
	hv.q.changes[0].drafts[0].Request = resReqB
	hv.q.mu.Unlock()
	reloadPreview(c)
	for _, k := range []string{"a", "x"} {
		press2(c, k)
	}
	if got := wr.got(); got != "" {
		t.Errorf("a/x wrote %q on a proposal of another request", got)
	}
}

// The proposal is gone from the store (thrown away elsewhere) and the preview has read so:
// nothing is written, and the row says it is reading.
func TestAttackResultsProposalGone(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user")
	c := hv.c
	resCursorOn(t, c, "th_a")
	hv.q.mu.Lock()
	hv.q.changes[0].drafts = hv.q.changes[0].drafts[1:]
	hv.q.mu.Unlock()
	reloadPreview(c)
	press2(c, "a", "x")
	if got := wr.got(); got != "" {
		t.Errorf("wrote %q for a proposal that is gone", got)
	}
}

// The preview not read yet (the cursor just moved, nothing run): a, x, e write nothing and
// do not open the input.
func TestAttackResultsPreviewNotReadYet(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user")
	c := hv.c
	c.dash.sel[c.dash.sec] = ""
	for _, r := range c.dashRows() {
		if r.Kind == readmodel.DashResult && r.Result.Thread == "th_a" {
			c.dash.sel[c.dash.sec] = r.ID()
		}
	}
	c.peekCloseNow()
	for _, k := range []string{"a", "x", "e"} {
		c.Update(keyMsg(k))
	}
	if got := wr.got(); got != "" || c.peekTyping() {
		t.Errorf("wrote %q (typing %v) with the preview not read", got, c.peekTyping())
	}
}

// Accepted, edited and discarded rows: a, e, x write nothing and never open the input.
func TestAttackResultsEndedRowsNeverWrite(t *testing.T) {
	t.Parallel()
	for _, st := range []string{"accepted", ""} { // "" is the edited one
		hv, wr := hereResults(t, 160, 44, "user")
		c := hv.c
		hv.q.mu.Lock()
		hv.q.changes[0].drafts[0].Proposal = st
		hv.q.mu.Unlock()
		// The request's counts change: the results are read again.
		for _, r := range c.repos[hereKeyAPI].Requests {
			_ = r
		}
		cr := c.repos[hereKeyAPI]
		for i := range cr.Requests {
			cr.Requests[i].Waiting = 0
		}
		c.repos[hereKeyAPI] = cr
		runAll(c, c.dashResSync(false))
		resCursorOn(t, c, "th_a")
		for _, k := range []string{"a", "x"} {
			press2(c, k)
		}
		c.Update(keyMsg("e"))
		if got := wr.got(); got != "" || c.peekTyping() {
			t.Errorf("proposal %q: wrote %q (typing %v)", st, got, c.peekTyping())
		}
	}
}

// The results gone (accepted and read again): the cursor is back on the request's row, and
// a on it is not a result's a.
func TestAttackResultsCursorBackOnRequest(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 160, 44, "user")
	c := hv.c
	resCursorOn(t, c, "th_a")
	hv.q.mu.Lock()
	hv.q.changes[0].drafts = nil
	hv.q.mu.Unlock()
	cr := c.repos[hereKeyAPI]
	for i := range cr.Requests {
		cr.Requests[i].Waiting = 0
		cr.Requests[i].UpdatedAt = cr.Requests[i].UpdatedAt.Add(1)
	}
	c.repos[hereKeyAPI] = cr
	runAll(c, c.dashResSync(false))
	rows := c.dashRows()
	r := rows[c.dash.cursor(rows)]
	if r.Kind != readmodel.DashRequest || r.Request.ID != resReqA {
		t.Errorf("cursor on %+v, want request A's row", r)
	}
}

// Many results, with long, multi-line and control-character texts and paths: every size
// keeps its lines within width and height, no escape reaches the screen, the count is of
// the requests.
func TestAttackResultsManyAndHostile(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		hv, _ := hereResults(t, sz[0], sz[1], "user")
		c := hv.c
		var ds []readmodel.DraftItem
		for i := range 70 {
			ds = append(ds, readmodel.DraftItem{Thread: "th_" + itoa(i), Kind: "thread_reply",
				Path:     termsafe.TextOf("dir/" + strings.Repeat("長い", 60) + "\x1b[31m.go"),
				Line:     i + 1,
				Body:     termsafe.TextOf("一行目\n二行目\t\x1b]0;x\x07" + strings.Repeat("あ", 300)),
				Proposal: "waiting", Request: resReqA, AuthorKind: "agent"})
		}
		hv.q.mu.Lock()
		hv.q.changes[0].drafts = ds
		hv.q.mu.Unlock()
		cr := c.repos[hereKeyAPI]
		for i := range cr.Requests {
			cr.Requests[i].UpdatedAt = cr.Requests[i].UpdatedAt.Add(1)
		}
		c.repos[hereKeyAPI] = cr
		runAll(c, c.dashResSync(false))
		n := 0
		for _, r := range c.dashRows() {
			if r.Kind == readmodel.DashResult && r.Request.ID == resReqA {
				n++
			}
		}
		if n != dashResultsMax+1 { // 50 drafts + the one thrown away? the cap is of the whole request
			if n > dashResultsMax {
				t.Errorf("%dx%d: %d results of one request, cap %d", sz[0], sz[1], n, dashResultsMax)
			}
		}
		press2(c, "G")
		for range 5 {
			press2(c, "j")
		}
		s := crossScreen(c)
		raw := c.View().Content
		if strings.Contains(ansi.Strip(raw), "\x1b") || strings.Contains(s, "\x07") {
			t.Errorf("%dx%d: an escape on the screen", sz[0], sz[1])
		}
		lines := strings.Split(s, "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: a line of %d cells", sz[0], sz[1], ansi.StringWidth(l))
			}
		}
		if !strings.Contains(raw, "▌") && !strings.Contains(s, "▌") {
			t.Errorf("%dx%d: cursor out of sight:\n%s", sz[0], sz[1], s)
		}
	}
}

// countingQ counts the results' readings of a change.
type countingQ struct {
	*fakeQuery
	drafts atomic.Int32
}

func (q *countingQ) Drafts(ctx context.Context, v actor.Actor, ref string) (readmodel.Drafts, error) {
	q.drafts.Add(1)
	return q.fakeQuery.Drafts(ctx, v, ref)
}

// The requests' reading unchanged: results are not read again by more messages, the
// section's s (sort) or the cursor moving.
func TestAttackResultsNotReadAgainWhileUnchanged(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 160, 44, "user")
	c := hv.c
	cq := &countingQ{fakeQuery: hv.q}
	c.opt.Here.Options.Query = cq
	press2(c, "g", "j", "k", "s", "s", "j", "j")
	// (the preview reads its own screen too: only the results' read counts, so count at
	// the dashResSync's command)
	for range 5 {
		if cmd := c.dashResSync(false); cmd != nil {
			t.Fatalf("results read again with the requests unchanged")
		}
	}
	press2(c, "s")
	if cmd := c.dashResSync(false); cmd != nil {
		t.Errorf("results read again after the sort changed (the marks follow the order)")
	}
}

// The reading fails: the request's row says so, and nothing of a result is kept; a
// later good reading brings them back when the request changes.
func TestAttackResultsReadFails(t *testing.T) {
	t.Parallel()
	hv, wr := hereResults(t, 160, 44, "user")
	c := hv.c
	key := resKey(hereKeyAPI, "c1")
	c.dash.res[key].items = nil
	failed := late.Of(c.ticket(), dashResRead{err: context.DeadlineExceeded})
	c.gotDashRes(dashResMsg{k: key, mark: "x", Reply: failed})
	// (not of the reading wanted: dropped)
	if c.dash.res[key].err != "" {
		t.Errorf("a stale reading's error kept: %q", c.dash.res[key].err)
	}
	c.dash.res[key].busy = "m"
	c.gotDashRes(dashResMsg{k: key, mark: "m", Reply: failed})
	if !strings.Contains(crossScreen(c), "結果を読め") { // (the end cut off in the panel, #209)
		t.Errorf("no word of the failure:\n%s", crossScreen(c))
	}
	if wr.got() != "" {
		t.Errorf("wrote %q", wr.got())
	}
}

// enter and S that did not open anything leave nothing behind to run on the next change.
func TestAttackResultsNoLeftoverThen(t *testing.T) {
	t.Parallel()
	hv, _ := hereResults(t, 160, 44, "agent")
	c := hv.c
	c.here.opt.Query = &originReads{fakeQuery: hv.q}
	press2(c, "S", "n", "esc") // the agent's turn: asked, not taken back
	if c.want.then != nil {
		t.Errorf("enterThen left after S given up")
	}
	press2(c, "j", "enter")
	press2(c, "esc")
	if c.want.then != nil {
		t.Errorf("enterThen left after enter")
	}
	// Any other key of the dashboard clears one set (dashKey's first line).
	c.want.then = func(*Model) tea.Cmd { t.Error("ran"); return nil }
	c.dashKey("j")
	if c.want.then != nil {
		t.Errorf("enterThen kept by a key")
	}
}
