package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

const (
	dashPubID   = "chg_pub000000000000000000001"
	dashStuckRQ = "req_01J0000000000000000000000A"
	dashDoneRQ  = "req_01J0000000000000000000000B"
)

// approvalsModel is dashModel with two requests on the published change (#7): one the
// agent took 40 minutes ago and did not move since (maybe stuck), one done with two
// proposals waiting and the agent's word (with an escape in it); and the published change's
// approval failed.
func approvalsModel(t *testing.T, w, h int) *CrossModel {
	t.Helper()
	pub := xrow("api", dashPubID, "user")
	pub.State, pub.PRNumber, pub.Title, pub.OpsFailed, pub.Mark = "published", 7, "Mine published", 1, readmodel.MarkFailed
	api := okRepo("api", pub)
	api.Requests = []readmodel.CrossRequest{
		{ID: dashStuckRQ, ChangeID: dashPubID, PR: 7, Title: "Mine published", Kind: "reply", State: "taken", Threads: 2,
			Note: termsafe.TextOf("上限は 5 分で"), CreatedAt: reposNow.Add(-time.Hour), UpdatedAt: reposNow.Add(-40 * time.Minute)},
		{ID: dashDoneRQ, ChangeID: dashPubID, PR: 7, Title: "Mine published", Kind: "review", State: "done", Waiting: 2,
			ResultNote: termsafe.TextOf("テスト通った\x1b[31m"), CreatedAt: reposNow.Add(-2 * time.Hour), UpdatedAt: reposNow.Add(-time.Hour)},
	}
	c := reposModel(t, reposOpts(), w, h, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "d")
	if c.page != pageDash {
		t.Fatalf("d did not open the dashboard: page %v", c.page)
	}
	rpress(c, "4")
	return c
}

// Section 4 lists the requests (open first, the stuck one marked) and the approval that
// failed; the count is in the sections' line; h from section 1 comes round to 4.
func TestDashApprovalsSection(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 160, 30)
	rpress(c, "p") // the table alone, its columns wide
	s := crossScreen(c)
	for _, want := range []string{"4 承認待ち 3", "── ◆ 返信案 api #7", "⚠ agent が作業中", "── ◆ レビュー api #7", "終わった",
		"受け入れ待ち 2", " api #7  Mine published ", "    ✗ 失敗した", "3 件 ・ 1 つの PR が 1 行 ・ ",
		"agent に頼んだことの結果。まだ GitHub には何も送っていません。"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// (the keys' line keeps six items, key-hints: c is past them till stage 2)
	if !strings.Contains(c.dashKeys(), "c 取り消す") {
		t.Errorf("no c in the keys: %q", c.dashKeys())
	}
	if got := strings.Join(dashOrder(c), ","); got != "request:7:Mine published,request:7:Mine published,approval:7:Mine published" {
		t.Errorf("order = %s", got)
	}
	if r := c.dashRows()[0]; r.Request == nil || r.Request.ID != dashStuckRQ {
		t.Errorf("first row = %+v, want the open request", r)
	}
	rpress(c, "1")
	rpress(c, "h")
	if c.dash.sec != readmodel.DashApprovals {
		t.Errorf("h from 1 went to %d", c.dash.sec)
	}
	rpress(c, "l")
	if c.dash.sec != readmodel.DashReview {
		t.Errorf("l from 4 went to %d", c.dash.sec)
	}
}

// The preview of a request's row says when it was asked, its note, the agent's word as
// its own (made safe) and the mark of maybe stuck, and shows the agent tab.
func TestDashApprovalsPreview(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 140, 40)
	s := crossScreen(c)
	for _, want := range []string{"一言「上限は 5 分で」", "止まっているかもしれません (c で取り消す)", "まだ GitHub には何も送っていません"} {
		if !strings.Contains(s, want) {
			t.Errorf("preview lacks %q:\n%s", want, s)
		}
	}
	rpress(c, "j")
	raw := c.View().Content
	if strings.Contains(raw, "\x1b[31m") {
		t.Error("the agent's escape reached the terminal")
	}
	if s := crossScreen(c); !strings.Contains(s, "agent の申告「テスト通った") {
		t.Errorf("preview lacks the agent's word:\n%s", s)
	}
	if got := c.dashTabFor(c.dashRows()[1]); got != tabAgent {
		t.Errorf("a request's tab = %v, want the agent tab", got)
	}
}

// c cancels an open request through its repository's store as the user; an ended one is
// not canceled; a row not a request says so.
func TestDashApprovalsCancel(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	w := &askWrites{}
	opened := 0
	c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
		opened++
		return Options{Review: w}, func() error { return nil }, nil
	}
	cmd := c.dashKey("c")
	if cmd == nil {
		t.Fatalf("c gave no command: %q", c.status)
	}
	c.Update(cmd())
	if len(w.cancels) != 1 || w.cancels[0] != "user:tui "+dashStuckRQ || opened != 1 {
		t.Errorf("cancels = %v (opened %d)", w.cancels, opened)
	}
	if !strings.Contains(c.status, "取り消しました") {
		t.Errorf("status %q", c.status)
	}
	rpress(c, "j")
	if cmd := c.dashKey("c"); cmd != nil || !strings.Contains(c.status, "待っているか作業中") {
		t.Errorf("c on a done request: cmd %v, status %q", cmd != nil, c.status)
	}
	rpress(c, "j")
	if cmd := c.dashKey("c"); cmd != nil || !strings.Contains(c.status, "頼みごとの行だけ") {
		t.Errorf("c on an approval: cmd %v, status %q", cmd != nil, c.status)
	}
	if len(w.cancels) != 1 {
		t.Errorf("cancels = %v", w.cancels)
	}
}

// enter on a request's row opens its change on the agent tab; @ asks to open it with the
// screen of asking on top.
func TestDashApprovalsEnterAndAsk(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	sel := c.dashRows()[0].ID()
	c.dashKey("enter")
	if c.want.tab != tabAgent {
		t.Errorf("enter's tab = %v, want the agent tab", c.want.tab)
	}
	if c.dash.sel[c.dash.sec] != sel {
		t.Errorf("the cursor moved off the request's row")
	}
	// No way in here (no Enter): nothing opened, nothing left asked of the next change.
	c = approvalsModel(t, 120, 30)
	if cmd := c.dashKey("@"); cmd != nil || c.want.ask {
		t.Errorf("@ with no way in: cmd %v, enterAsk %v (%q)", cmd != nil, c.want.ask, c.status)
	}
}

// The section fits 80x24, 100x30 and 160x44.
func TestDashApprovalsSizes(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		c := approvalsModel(t, sz[0], sz[1])
		lines := strings.Split(crossScreen(c), "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: a line of %d cells: %q", sz[0], sz[1], ansi.StringWidth(l), l)
			}
		}
		if !strings.Contains(strings.Join(lines, "\n"), "◆ 返信案") {
			t.Errorf("%dx%d: no request row:\n%s", sz[0], sz[1], strings.Join(lines, "\n"))
		}
	}
}

// @ on a row of the repository opened in: its screen is entered at once, and the screen of
// asking is on top of the change's; nothing is left asked of the next change opened.
func TestHereDashAskOpensTheScreen(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	h.q.changes = append(h.q.changes, &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "題", Role: "mine", State: "published", PRNumber: 61}})
	givePeek(c, peekOf{name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
		Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "題", State: "published", PRNumber: 61, Updated: reposNow}}}})
	press2(c, "2")
	if len(c.dashRows()) != 1 {
		t.Fatalf("rows %v:\n%s", dashOrder(c), crossScreen(c))
	}
	press2(c, "@")
	if c.inner != c.here {
		t.Fatalf("went into %p, not its screen %p (status %q)", c.inner, c.here, c.status)
	}
	if _, ok := c.here.top().(*askView); !ok {
		t.Errorf("top %T, want the screen of asking", c.here.top())
	}
	if c.want.ask {
		t.Error("the ask is left for the next change opened")
	}
}

// A refusal leaves nothing asked of the next change opened.
func TestDashAskRefusedLeavesNothing(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	if cmd := c.dashAsk(readmodel.DashRow{Section: readmodel.DashLocal, Kind: readmodel.DashPlanned}); cmd != nil || c.want.ask {
		t.Errorf("a planned branch: cmd %v, enterAsk %v", cmd != nil, c.want.ask)
	}
}
