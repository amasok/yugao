package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// dashModel is the dashboard of api and web as read: api has one of the viewer's
// published changes (with a new reply and a draft) and an open one; GitHub's search has
// two of other people's pull requests, #52 under review in api's store.
func dashModel(t *testing.T, w, h int) *CrossModel {
	t.Helper()
	pub := xrow("api", "chg_pub000000000000000000001", "user")
	pub.State, pub.PRNumber, pub.Title, pub.Checks = "published", 7, "Mine published", "SUCCESS"
	pub.ThreadStates = readmodel.ThreadStateCounts{New: 1, Unreplied: 2}
	pub.Drafts = 1
	open := xrow("api", "chg_open00000000000000000001", "user")
	open.Title = "Local work"
	api := okRepo("api", pub, open)
	api.Theirs = map[int]string{52: "chg_their0000000000000000001"}
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 52, ChangeID: "chg_their0000000000000000001", Title: "Add rate limiter",
		ThreadStates: readmodel.ThreadStateCounts{New: 2}, Proposals: 1}}
	c := reposModel(t, reposOpts(), w, h, regOf("api", "web"), map[string]readmodel.CrossRepo{"api": api})
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow.Add(-2 * time.Minute), Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "api", Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", UpdatedAt: reposNow.Add(-2 * time.Hour)},
		{Key: "web", Repo: "web", Number: 318, Title: "Fix header layout", Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)},
	}}})
	rpress(c, "d")
	if c.page != pageDash {
		t.Fatalf("d did not open the dashboard: page %v", c.page)
	}
	return c
}

func dashOrder(c *CrossModel) []string {
	var out []string
	for _, r := range c.dashRows() {
		out = append(out, string(r.Kind)+":"+itoa(r.Number)+":"+oneLine(r.Title))
	}
	return out
}

func TestDashSectionsFromSearchAndStore(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	s := crossScreen(c)
	for _, want := range []string{"1 レビュー待ち 2", "2 自分の PR 1", "3 ローカルの変更 1", "Fix header layout", "Add rate limiter",
		"●2", "◆1", "GitHub: 2 分前に読んだ"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// Section 1: the newest update first; #318 is not imported (-).
	if got := strings.Join(dashOrder(c), ","); got != "other:318:Fix header layout,other:52:Add rate limiter" {
		t.Errorf("section 1 = %s", got)
	}
	rpress(c, "2")
	s = crossScreen(c)
	for _, want := range []string{"Mine published", "●1 !2", "✎1", "✓"} {
		if !strings.Contains(s, want) {
			t.Errorf("section 2: no %q:\n%s", want, s)
		}
	}
	rpress(c, "l")
	if s := crossScreen(c); !strings.Contains(s, "Local work") {
		t.Errorf("section 3: no local change:\n%s", s)
	}
}

func TestDashOrderStaysOnReading(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	rpress(c, "j") // the cursor moved: no longer sorted at each reading
	before := strings.Join(dashOrder(c), ",")
	// The 2-second reading brings #52 newer than #318: the rows do not move.
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "api", Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", UpdatedAt: reposNow},
		{Key: "web", Repo: "web", Number: 318, Title: "Fix header layout", Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)},
	}}})
	if got := strings.Join(dashOrder(c), ","); got != before {
		t.Errorf("order moved on reading: %s, was %s", got, before)
	}
	// ctrl+r sorts again.
	rpress(c, "ctrl+r")
	if got := strings.Join(dashOrder(c), ","); got != "other:52:Add rate limiter,other:318:Fix header layout" {
		t.Errorf("after ctrl+r = %s", got)
	}
}

// newer52 is GitHub's search read again with #52 now newer than #318.
func newer52(c *CrossModel) othersMsg {
	return othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "api", Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", UpdatedAt: reposNow},
		{Key: "web", Repo: "web", Number: 318, Title: "Fix header layout", Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)},
	}}}
}

// Once all was read, the rows do not move on the 2-second readings even before the cursor
// is moved: on opening and after ctrl+r.
func TestDashOrderStaysOnceSettled(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	if !c.settled() {
		t.Fatalf("the model is not settled")
	}
	before := strings.Join(dashOrder(c), ",")
	c.Update(newer52(c))
	if got := strings.Join(dashOrder(c), ","); got != before {
		t.Errorf("order moved on reading after opening: %s, was %s", got, before)
	}

	// ctrl+r sorts again, and as the stores come in; once they were read, no more.
	rpress(c, "ctrl+r")
	if c.settled() {
		t.Fatalf("settled while reading again")
	}
	c.Update(regMsg{gen: c.gen, reg: c.reg})
	for _, r := range c.reg.Repos {
		c.Update(peekMsg{gen: c.gen, name: r.RepoKey(), repo: c.repos[r.RepoKey()]})
	}
	if !c.settled() {
		t.Fatalf("not settled after reading again (queue %d, peeking %d)", len(c.queue), len(c.peeking))
	}
	after := strings.Join(dashOrder(c), ",")
	if after != "other:52:Add rate limiter,other:318:Fix header layout" {
		t.Fatalf("after ctrl+r = %s", after)
	}
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "api", Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", UpdatedAt: reposNow.Add(-2 * time.Hour)},
		{Key: "web", Repo: "web", Number: 318, Title: "Fix header layout", Author: "bob", Ask: "direct", UpdatedAt: reposNow},
	}}})
	if got := strings.Join(dashOrder(c), ","); got != after {
		t.Errorf("order moved on reading after ctrl+r: %s, was %s", got, after)
	}
}

func TestDashJumpsToNewReply(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	rows := c.dashRows()
	if rows[0].Number != 318 {
		t.Fatalf("first row #%d", rows[0].Number)
	}
	rpress(c, "]", "u")
	if got := c.dash.sel[c.dash.sec]; got != rows[1].ID() {
		t.Errorf("]u went to %q, want #52", got)
	}
	rpress(c, "]", "r")
	if !strings.Contains(c.status, "返事待ち") {
		t.Errorf("]r with none: status %q", c.status)
	}
}

func TestDashWidth80(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 80, 24)
	raw := c.View().Content
	for i, l := range strings.Split(raw, "\n") {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("line %d is %d wide: %q", i, w, ansi.Strip(l))
		}
	}
	if n := strings.Count(raw, "\n") + 1; n > 24 {
		t.Errorf("%d lines", n)
	}
	s := crossScreen(c)
	if strings.Contains(s, "│ Add rate limiter") {
		t.Errorf("the preview is shown at 80:\n%s", s)
	}
	rpress(c, "p")
	if s := crossScreen(c); !strings.Contains(s, "enter 開く") {
		t.Errorf("p did not show the preview:\n%s", s)
	}
}

func TestDashEscapesTitles(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{
		{Key: "web", Repo: "web", Number: 9, Title: termsafe.TextOf("evil\x1b]0;pwn\x07 title"), Author: "bob", UpdatedAt: reposNow},
	}}})
	if raw := c.View().Content; strings.Contains(raw, "\x1b]0;") {
		t.Errorf("the title's escape reached the screen")
	}
}

func TestDashEnterOpensTheChange(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 120, 30)
	rpress(c, "2")
	c.opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		return Options{}, nil, errors.New("stub")
	}
	// The change's row is gone into as screen 2's change row is (enterItem → enter).
	cmd := c.dashKey("enter")
	if cmd == nil {
		t.Fatalf("enter did nothing (status %q)", c.status)
	}
	msg, ok := cmd().(enteredMsg)
	if !ok || msg.req.name != "api" || msg.req.change != "chg_pub000000000000000000001" {
		t.Errorf("enter = %#v", msg.req)
	}
}
