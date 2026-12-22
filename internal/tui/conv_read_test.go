package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// convReadModel is the fake change's review screen on tab on, its conversation read: the
// user's say, two agent says (the later at last) and a thrown-away proposal (later still,
// not words of the agent's), with the read marks written to seen.
func convReadModel(t *testing.T, on tabKind) (*Model, *fakeSeen, *fakeChange, time.Time) {
	t.Helper()
	var seen *fakeSeen
	m, c := viewModel(t, nil)
	q := m.opt.Query.(*fakeQuery)
	seen = &fakeSeen{q: q}
	m.opt.Seen = seen
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	last := at.Add(2 * time.Minute)
	c.msgs = []readmodel.Message{
		{ID: "msg_1", Author: "user:tui", AuthorKind: "user", Kind: "say", Body: "見て", CreatedAt: at},
		{ID: "msg_2", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "見ました", CreatedAt: at.Add(time.Minute)},
		{ID: "msg_3", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "直しました", CreatedAt: last},
		{ID: "msg_4", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "discarded", Body: "捨てた", CreatedAt: last.Add(time.Minute)},
	}
	m.ov.Unread = 2
	m.stack[len(m.stack)-1] = m.newTabs(on)
	navPump(m, m.loadConv())
	return m, seen, c, last
}

// The conversation is marked read only with the agent tab on show, up to the last of the
// agents' says; the answer is put in place (no reading again), and the same words are not
// marked twice (design-status.md 11.2).
func TestReadConvOnlyOnAgentTab(t *testing.T) {
	t.Parallel()
	m, seen, _, last := convReadModel(t, tabOverview)
	if cmd := m.readConv(); cmd != nil {
		t.Fatal("marked read on the overview's tab")
	}
	m.stack[len(m.stack)-1].(*tabsView).cur = tabAgent
	cmd := m.readConv()
	if cmd == nil {
		t.Fatal("not marked read on the agent tab")
	}
	if again := m.readConv(); again != nil {
		t.Error("marked again while the first is on its way")
	}
	msg := cmd()
	if _, next := m.Update(msg); next != nil {
		t.Errorf("the answer started more (a reading again?): %T", next())
	}
	if len(seen.reads) != 1 || !seen.reads[0].Equal(last) {
		t.Fatalf("reads = %v, want [%v]", seen.reads, last)
	}
	if !m.ov.ReadAt.Equal(last) || m.ov.Unread != 0 {
		t.Errorf("overview: read %v unread %d", m.ov.ReadAt, m.ov.Unread)
	}
	if again := m.readConv(); again != nil {
		t.Error("marked again once read")
	}
	// The conversation read again with nothing new: no write.
	navPump(m, m.reload())
	if len(seen.reads) != 1 {
		t.Errorf("written again on a reread: %v", seen.reads)
	}
}

// Coming to the agent tab with the conversation read already (5 on the overview's tab)
// marks it read: Update runs readConv after every message.
func TestReadConvOnComingToTheTab(t *testing.T) {
	t.Parallel()
	m, seen, _, last := convReadModel(t, tabOverview)
	_, cmd := m.Update(keyMsg("5"))
	navPump(m, cmd)
	if len(seen.reads) != 1 || !seen.reads[0].Equal(last) {
		t.Fatalf("reads = %v", seen.reads)
	}
}

// Without the agents' say after where the user read, nothing is written.
func TestReadConvNothingNew(t *testing.T) {
	t.Parallel()
	m, seen, _, last := convReadModel(t, tabAgent)
	m.ov.ReadAt = last
	if cmd := m.readConv(); cmd != nil {
		t.Error("marked read with nothing new")
	}
	m.ov.ReadAt = time.Time{}
	m.conv.msgs = m.conv.msgs[:1] // the user's only
	if cmd := m.readConv(); cmd != nil {
		t.Error("marked read with no word of the agent's")
	}
	if len(seen.reads) != 0 {
		t.Errorf("reads = %v", seen.reads)
	}
}

// The agent tab's line under its title: 未読 N ・ 返事待ち …, none when neither.
func TestAgentTabMarksLine(t *testing.T) {
	t.Parallel()
	m, _, _, _ := convReadModel(t, tabAgent)
	m.width = 140
	since := time.Now().Add(-3 * time.Minute)
	m.ov.Unread, m.ov.LocalAwaiting = 2, &since
	out := screenOf(m)
	if !strings.Contains(out, "未読 2 ・ 返事待ち 3 分") && !strings.Contains(out, "未読 2 · 返事待ち 3 分") {
		t.Errorf("no marks line:\n%s", out)
	}
	// Before the pull request it is the dashboard's rule that says how long; after it, the
	// conversation's.
	m.ov.LocalAwaiting, m.ov.AwaitingSince = nil, &since
	if out := screenOf(m); strings.Contains(out, "返事待ち") {
		t.Errorf("waits by the other rule before the PR:\n%s", out)
	}
	m.ov.PRNumber = 7
	if out := screenOf(m); !strings.Contains(out, "未読 2 ・ 返事待ち 3 分") {
		t.Errorf("no marks line with a PR:\n%s", out)
	}
	m.ov.Unread, m.ov.AwaitingSince = 0, nil
	if out := screenOf(m); strings.Contains(out, "未読") || strings.Contains(out, "返事待ち") {
		t.Errorf("a marks line with nothing to say:\n%s", out)
	}
}

// The marks of a row: ✉N up to 99 (99+ past it), ⏳ with the time waited; the ASCII set
// draws them as m and w.
func TestConvMarks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	since := now.Add(-3 * time.Minute)
	for _, tc := range []struct {
		unread int
		since  *time.Time
		want   string
	}{
		{0, nil, ""},
		{2, nil, "✉2"},
		{99, nil, "✉99"},
		{100, nil, "✉99+"},
		{0, &since, "⏳3分"},
		{1, &since, "✉1 ⏳3分"},
	} {
		if got := convMarks(i18n.Ja, tc.unread, tc.since, now); got != tc.want {
			t.Errorf("convMarks(%d, %v) = %q, want %q", tc.unread, tc.since, got, tc.want)
		}
	}
	future := now.Add(time.Hour) // a store's value ahead of now: no wait yet
	if got := convMarks(i18n.En, 0, &future, now); got != "⏳<1m" {
		t.Errorf("a time ahead = %q", got)
	}
	if a := makeGlyphs(true); a.Unread != "m" || a.Awaiting != "w" {
		t.Errorf("ASCII: %q %q", a.Unread, a.Awaiting)
	}
}

// The dashboard's rows carry the marks: one's own change's and another person's pull
// request's (design-status.md 11.3).
func TestDashRowConvMarks(t *testing.T) {
	t.Parallel()
	pub := xrow("api", "chg_pub000000000000000000001", "user")
	pub.State, pub.PRNumber, pub.Title = "published", 7, "Mine published"
	since := reposNow.Add(-3 * time.Minute)
	pub.Unread, pub.AwaitingSince = 120, &since
	api := okRepo("api", pub)
	api.Theirs = map[int]string{52: "chg_their0000000000000000001"}
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 52, ChangeID: "chg_their0000000000000000001", Title: "Add rate limiter",
		Unread: 2}}
	c := reposModel(t, reposOpts(), 120, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": api})
	rpress(c, "d")
	if s := crossScreen(c); !strings.Contains(s, "✉2") {
		t.Errorf("section 1: no ✉2:\n%s", s)
	}
	rpress(c, "2")
	if s := crossScreen(c); !strings.Contains(s, "✉99+ ⏳3分") {
		t.Errorf("section 2: no marks:\n%s", s)
	}
}
