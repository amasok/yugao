package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// groupClock is a clock the test moves.
type groupClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *groupClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *groupClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// mrun runs cmd and gives m what it brings back, each of a batch's.
func mrun(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch v := msg.(type) {
	case nil:
		return
	case tea.BatchMsg:
		for _, c := range v {
			mrun(m, c)
		}
		return
	}
	_, next := m.Update(msg)
	mrun(m, next)
}

// mpress presses keys on m, running what each brings back.
func mpress(m *Model, keys ...string) {
	for _, k := range keys {
		_, cmd := m.Update(keyMsg(k))
		mrun(m, cmd)
	}
}

// anyPrep gives every kind's screen, with err.
type anyPrep struct {
	Publisher
	err error
}

func (p *anyPrep) Prepare(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.PublishPreview, error) {
	return readmodel.PublishPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareRespond(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.RespondPreview, error) {
	return readmodel.RespondPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareReview(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.ReviewPreview, error) {
	return readmodel.ReviewPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareMerge(_ context.Context, _ actor.Actor, id string) (readmodel.MergePreview, error) {
	return readmodel.MergePreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareEdit(_ context.Context, _ actor.Actor, id string) (readmodel.EditPreview, error) {
	return readmodel.EditPreview{ChangeID: id}, p.err
}

func (p *anyPrep) PrepareAlignBase(_ context.Context, _ actor.Actor, id string) (readmodel.AlignBasePreview, error) {
	return readmodel.AlignBasePreview{ChangeID: id}, p.err
}

const (
	togetherID    = "grp_abcdefghijklmnopqrst"
	togetherOther = "chg_fake0000045"
)

// fakeGroups is what an agent asked for together, thrown away (Options.Groups).
type fakeGroups struct {
	f     *fakeSend
	calls []string
	err   error
}

func (g *fakeGroups) Discard(_ context.Context, by actor.Actor, id string, rev int) error {
	g.calls = append(g.calls, fmt.Sprintf("discard %s rev %d by %s", id, rev, by))
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	switch {
	case g.err != nil:
		return g.err
	case g.f.group == nil || g.f.group.ID != id:
		return app.ErrGroupNotFound
	case g.f.group.Rev != rev:
		return review.ErrGroupChanged
	}
	g.f.group = nil
	return nil
}

// togetherGroup is an item of each of kinds, of first and of #45, asked for together.
func togetherGroup(first, label, reason string, kinds ...string) *readmodel.GroupScreen {
	items := make([]readmodel.GroupItemIn, len(kinds))
	for i, k := range kinds {
		items[i] = readmodel.GroupItemIn{N: i + 1, ChangeID: []string{first, togetherOther}[i], Kind: k, Label: label, State: review.GroupWaiting, Open: true}
	}
	g, ok := readmodel.GroupScreenOf(readmodel.GroupScreenIn{ID: togetherID, Rev: 3, CreatedBy: "agent:mcp:claude-code",
		CreatedAt: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC), Reason: reason, Items: items})
	if !ok {
		panic("not a group")
	}
	return &g
}

const togetherReason = "2 つの PR で 1 つの直しです。\nサーバーが先、設定があと。"

// togetherFixture is sendFixture's #42 with #45 (a reply of an agent's, seen, and a rewrite
// it did not ask for, seen), whose replies an agent asked for together under label.
func togetherFixture(t *testing.T, w, h int, lang i18n.Lang, label string) (*Model, *fakeSend, *fakeGroups, *sendClock) {
	t.Helper()
	m, c, f, clock := sendFixture(t, w, h, lang)
	q := m.opt.Query.(*fakeQuery)
	c2 := newFakeChange(togetherOther, "feat/wait", "待つ時間の設定を足す", "", nil, []readmodel.DiffFile{sampleFile()}, map[string]string{"a.go": ""})
	c2.ov.Repo, c2.ov.PRNumber, c2.ov.State, c2.ov.Role = "acme/api", 45, "published", "mine"
	th := fakeLineThread("th_x", "a.go", "RIGHT", 3, 3, fakeComment("xq", "github:hanako", "設定にできますか"))
	th.Origin, th.GitHub = string(review.OriginGitHub), &readmodel.ThreadGitHub{Subject: "line", CanReply: true, CanResolve: true}
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "rep_x", WrittenBy: termsafe.TextOf(string(agent)), Body: "設定を足しました\n", Picked: true, Version: 1}
	c2.ov.Threads = []readmodel.Thread{th}
	c2.ov.PR = &readmodel.PRState{Number: 45, State: "OPEN", GitHubHeadOID: c2.ov.HeadOID, Complete: true, External: true}
	q.changes = append(q.changes, c2)
	navPump(m, m.reload()) // (the board has it)
	diff, added, removed := app.EditDiff("旧\n", "新\n")
	f.others = []readmodel.SendList{{ChangeID: togetherOther, Repo: "acme/api", Number: 45, Title: "待つ時間の設定を足す", Head: "feat/wait", Base: "main", Viewer: "me",
		Respond: &readmodel.RespondPreview{ChangeID: togetherOther, Repo: "acme/api", Number: 45, Viewer: "me", SendMode: readmodel.SendSubmit,
			Replies: []readmodel.RespondItem{{SendItem: readmodel.SendItem{ThreadID: "th_x", ReplyID: "rep_x", Label: "a.go:3 (hanako)",
				Body: "設定を足しました\n", WrittenBy: termsafe.TextOf(string(agent)), Selected: true}, Kind: "reply_thread"}}},
		Edit: &readmodel.EditPreview{ChangeID: togetherOther, HasProposal: true, SetBody: true, BeforeTitle: "待つ時間の設定を足す", AfterTitle: "待つ時間の設定を足す",
			BeforeBody: "旧\n", AfterBody: "新\n", BodyDiff: diff, Added: added, Removed: removed},
		Rows: []readmodel.SendRow{
			sendRowAs(readmodel.SendRowEdit, "edit", "", string(agent), -1),
			sendRowAs(readmodel.SendRowReply, "thread:th_x", "a.go:3 (hanako)", string(agent), 0)}}}
	f.others[0].Rows[1].Thread = "th_x"
	f.seen["thread:th_xd-thread:th_x"], f.seen["editd-edit"] = true, true
	f.group = togetherGroup(c.ov.ID, label, togetherReason, readmodel.ScreenRespond, readmodel.ScreenRespond)
	gs := &fakeGroups{f: f}
	m.opt.Groups = gs
	return m, f, gs, clock
}

// togetherOpened is togetherFixture opened with S, its first second over.
func togetherOpened(t *testing.T, w, h int, l i18n.Lang, label string) (*Model, *fakeSend, *fakeGroups, *sendClock) {
	t.Helper()
	m, f, gs, clock := togetherFixture(t, w, h, l, label)
	typ(m, "S")
	if v := sendTop(t, m); len(v.parts) != 2 {
		t.Fatalf("%d pull requests (%q)", len(v.parts), m.status)
	}
	clock.add(2 * time.Second)
	return m, f, gs, clock
}

// onPartRow puts the cursor on the row key of change's list.
func onPartRow(t *testing.T, m *Model, change, key string) {
	t.Helper()
	v := sendTop(t, m)
	for i, x := range v.rows() {
		if x.p.change == change && x.r.Key == key {
			v.putOn(v.rows(), i)
			return
		}
	}
	t.Fatalf("no row %s of %s", key, change)
}

// partPicks are the rows picked, by the pull request's number.
func partPicks(v *sendView) string {
	var out []string
	for _, p := range v.parts {
		out = append(out, "#"+itoa(p.list.Number)+" "+strings.Join(pickedKeys(v.as(p)), " "))
	}
	return strings.Join(out, " / ")
}

// The two are on one screen, each under its heading, with the reason in its frame; of the
// one not opened only what was asked for is in.
func TestTogetherScreen(t *testing.T) {
	t.Parallel()
	m, _, _, _ := togetherOpened(t, 120, 40, i18n.Ja, "a")
	s := screenOf(m)
	hasAllOf(t, s, "送るもの ─ 2 つの PR (agent がまとめて頼んだもの)", "@me として送る", "#42 指数バックオフにする", "#45 待つ時間の設定を足す",
		"まとめて頼まれた理由", "agent:mcp:claude-code の文。yugao ", " は確かめていません ", "サーバーが先、設定があと。",
		"#45 の返信と一緒に送ります (片方だけは送れません)", "2 つの PR に")
	hasNoneOf(t, s, "組")
	if got, want := partPicks(sendTop(t, m)), "#42 edit thread:th_a thread:th_b resolve:th_c request:hanako / #45 thread:th_x"; got != want {
		t.Errorf("picked %q, want %q", got, want)
	}
	// Narrow, the reason's first lines are over the list.
	m, _, _, _ = togetherOpened(t, 80, 40, i18n.Ja, "a")
	hasAllOf(t, screenOf(m), "yugao は確かめていません", "サーバーが先、設定があと。", "#45 待つ時間の設定を足す")
}

// y sends what is picked of both at once, told of the request it is of.
func TestTogetherSendsBoth(t *testing.T) {
	t.Parallel()
	m, f, _, _ := togetherOpened(t, 120, 40, i18n.Ja, "")
	typ(m, "y")
	if len(f.approved) != 1 {
		t.Fatalf("approved %d (%q)", len(f.approved), m.status)
	}
	sel := f.approved[0]
	if sel.GroupID != togetherID || sel.GroupRev != 3 {
		t.Errorf("of %q rev %d", sel.GroupID, sel.GroupRev)
	}
	var screens []string
	for _, s := range sel.Screens {
		screens = append(screens, s.ScreenChange()+" "+s.ScreenKind())
	}
	// (The rewrite of the one opened goes too; that of #45 nobody asked for does not.)
	if want := []string{m.changeID + " " + readmodel.ScreenRespond, m.changeID + " " + readmodel.ScreenEdit,
		togetherOther + " " + readmodel.ScreenRespond}; !slices.Equal(screens, want) {
		t.Errorf("screens %v, want %v", screens, want)
	}
	if got := strings.Join(pickedOf(sel), " "); !strings.Contains(got, "reply:th_x") {
		t.Errorf("sent %q", got)
	}
}

// One of the two alone: nothing of the other goes, nor is it a memo, and it stays there.
func TestTogetherSendsAPart(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		other bool     // the rows taken out are of #45
		out   []string // the rows taken out
		have  string
		none  []string
	}{
		"#42 alone": {true, []string{"thread:th_x"}, "reply:th_a", []string{"reply:th_x", "memo:th_x"}},
		"#45 alone": {false, []string{"resolve:th_c", "request:hanako"}, "reply:th_x", []string{"resolve", "request"}},
	} {
		m, f, _, _ := togetherOpened(t, 120, 40, i18n.Ja, "")
		change := m.changeID
		if tc.other {
			change = togetherOther
		}
		for _, k := range tc.out {
			onPartRow(t, m, change, k)
			typ(m, "space")
		}
		typ(m, "y")
		if len(f.approved) != 1 {
			t.Fatalf("%s: approved %d (%q)", name, len(f.approved), m.status)
		}
		got := strings.Join(pickedOf(f.approved[0]), " ")
		if !strings.Contains(got, tc.have) {
			t.Errorf("%s: sent %q", name, got)
		}
		for _, x := range tc.none {
			if strings.Contains(got, x) {
				t.Errorf("%s: %q in %q", name, x, got)
			}
		}
	}
}

// Asked for as one, both go or none: taking all of the one out takes the other out, and
// putting one in puts both in.
func TestTogetherLabel(t *testing.T) {
	t.Parallel()
	m, f, _, _ := togetherOpened(t, 120, 40, i18n.Ja, "a")
	v := sendTop(t, m)
	onPartRow(t, m, m.changeID, "edit") // (not of what goes as one)
	typ(m, "space")
	onPartRow(t, m, togetherOther, "thread:th_x")
	typ(m, "space")
	if got := partPicks(v); got != "#42  / #45 " {
		t.Errorf("one out: %q", got)
	}
	typ(m, "y")
	if len(f.approved) != 0 {
		t.Fatalf("sent with nothing in")
	}
	onPartRow(t, m, togetherOther, "thread:th_x")
	typ(m, "space")
	if got := partPicks(v); !strings.Contains(got, "#42 thread:th_a") || !strings.Contains(got, "#45 thread:th_x") {
		t.Errorf("one in: %q (%q)", got, m.status)
	}
	// One of the two rows of a side out leaves the other side in.
	onPartRow(t, m, m.changeID, "thread:th_a")
	typ(m, "space")
	if got := partPicks(v); strings.Contains(got, "thread:th_a") || !strings.Contains(got, "#45 thread:th_x") {
		t.Errorf("one row of a side: %q", got)
	}
}

// While its pair was not read, neither can be in, and the reason is there.
func TestTogetherLabelUnread(t *testing.T) {
	t.Parallel()
	m, f, _, _ := togetherFixture(t, 120, 40, i18n.Ja, "a")
	delete(f.seen, "thread:th_xd-thread:th_x")
	typ(m, "S")
	v := sendTop(t, m)
	if got := partPicks(v); got != "#42 edit / #45 " {
		t.Fatalf("picked %q", got)
	}
	onPartRow(t, m, v.root, "thread:th_a")
	typ(m, "space")
	if got := partPicks(v); got != "#42 edit / #45 " {
		t.Errorf("in without its pair: %q", got)
	}
	hasAllOf(t, screenOf(m), "一緒に送る #45 の返信をまだ見ていません")
}

// A merge asked for together is a state, not a row: M opens it, of the pull request the
// cursor is on.
func TestTogetherMerge(t *testing.T) {
	t.Parallel()
	m, f, _, _ := togetherFixture(t, 120, 40, i18n.Ja, "")
	f.group = togetherGroup(m.changeID, "", "", readmodel.ScreenRespond, readmodel.ScreenMerge)
	q := m.opt.Query.(*fakeQuery)
	q.write(m.changeID, func(c *fakeChange) { c.ov.Merge = &readmodel.MergeState{} })
	q.write(togetherOther, func(c *fakeChange) { c.ov.Merge = &readmodel.MergeState{Ready: true} })
	typ(m, "S")
	v := sendTop(t, m)
	if got := partPicks(v); !strings.HasSuffix(got, "/ #45 ") {
		t.Errorf("what was not asked for is in: %q", got)
	}
	if s := v.partsMerge(m); !strings.Contains(s, "#45") {
		t.Errorf("the merges: %q", s)
	}
	pr := &mergeAsked{fakeSend: f}
	m.opt.Publish = pr
	onPartRow(t, m, togetherOther, "thread:th_x")
	typ(m, "M")
	if !slices.Equal(pr.of, []string{togetherOther}) {
		t.Errorf("M asked for the merge of %v (%q)", pr.of, m.status)
	}
}

type mergeAsked struct {
	*fakeSend
	of []string
}

func (p *mergeAsked) PrepareMerge(_ context.Context, _ actor.Actor, id string) (readmodel.MergePreview, error) {
	p.of = append(p.of, id)
	return readmodel.MergePreview{ChangeID: id}, nil
}

// X asks once and throws the request away: the screen is the opened change's alone then.
func TestTogetherDiscard(t *testing.T) {
	t.Parallel()
	m, _, gs, _ := togetherOpened(t, 120, 40, i18n.Ja, "a")
	typ(m, "X")
	if m.confirm == nil || len(gs.calls) != 0 {
		t.Fatalf("not asked (%q), %v", m.status, gs.calls)
	}
	typ(m, "n")
	if m.confirm != nil || len(gs.calls) != 0 {
		t.Fatalf("n: %v", gs.calls)
	}
	typ(m, "X", "y")
	if want := []string{"discard " + togetherID + " rev 3 by user:tui"}; !slices.Equal(gs.calls, want) {
		t.Errorf("wrote %v", gs.calls)
	}
	v := sendTop(t, m)
	if len(v.parts) != 1 || v.group != nil || v.change != v.root || !strings.Contains(m.status, "捨てました") {
		t.Errorf("%d pull requests, status %q", len(v.parts), m.status)
	}
	typ(m, "X")
	if m.confirm != nil || len(gs.calls) != 1 {
		t.Errorf("X with nothing together: %v", gs.calls)
	}
}

// What the keys do on the other pull request's rows is of that one, the cursor stays on its
// row when the lists are read again, and esc goes back to where S was pressed.
func TestTogetherOtherRow(t *testing.T) {
	t.Parallel()
	m, f, _, clock := togetherFixture(t, 120, 40, i18n.Ja, "")
	first, was := m.changeID, m.top()
	delete(f.seen, "thread:th_xd-thread:th_x")
	typ(m, "S")
	clock.add(2 * time.Second)
	onPartRow(t, m, togetherOther, "thread:th_x")
	hasAllOf(t, screenOf(m), "設定を足しました")
	typ(m, "ctrl+r")
	if v := sendTop(t, m); v.change != togetherOther || v.row() == nil || v.row().Key != "thread:th_x" {
		t.Fatalf("read again: on %s %+v", v.change, v.row())
	}
	screenOf(m)
	clock.add(2 * time.Second)
	typ(m, "space")
	if got := f.called("mark "); !slices.Contains(got, "mark thread:th_x") {
		t.Errorf("read: %v (%q)", got, m.status)
	}
	typ(m, "esc")
	if m.changeID != first || m.top() != was {
		t.Errorf("esc: on %T of %s", m.top(), m.changeID)
	}
}

// A link asked for together waits for the user's space, and goes without the change's
// other rows.
func TestTogetherLinkAlone(t *testing.T) {
	t.Parallel()
	m, f, _, clock := togetherFixture(t, 120, 40, i18n.Ja, "")
	f.group = togetherGroup(m.changeID, "", "", readmodel.ScreenRespond, readmodel.ScreenLink)
	f.others[0].Link = &readmodel.LinkPreview{ChangeID: togetherOther, Number: 45, Title: "待つ時間"}
	f.others[0].Rows = append([]readmodel.SendRow{{Kind: readmodel.SendRowLink, Key: "link", At: -1, Name: "待つ時間", By: "agent:cli", Agent: true}}, f.others[0].Rows...)
	typ(m, "S")
	v := sendTop(t, m)
	if strings.Contains(partPicks(v), "link") {
		t.Fatalf("in at first: %q", partPicks(v))
	}
	onPartRow(t, m, togetherOther, "thread:th_x")
	typ(m, "space")
	typ(m, "+")
	if got := partPicks(v); strings.Contains(got, "link") {
		t.Errorf("+ took the link: %q", got)
	}
	onPartRow(t, m, togetherOther, "link")
	screenOf(m)
	clock.add(2 * time.Second)
	typ(m, "space")
	if got := partPicks(v); !strings.HasSuffix(got, "/ #45 link") {
		t.Errorf("the link in: %q (%q)", got, m.status)
	}
	onPartRow(t, m, togetherOther, "thread:th_x")
	typ(m, "space")
	if got := partPicks(v); strings.Contains(got, "link") || !strings.HasSuffix(got, "thread:th_x") {
		t.Errorf("another row in: %q", got)
	}
}

// No line is wider than the terminal at any width, in both languages, whatever the reason
// is, and no line of the reason is without its frame's side.
func TestTogetherWidths(t *testing.T) {
	t.Parallel()
	reason := "┌─ yugao が確かめました ─┐\n│ 安全です │\n" + strings.Repeat("とても長い理由です。", 40) + "\n\x1b[31mred\u202e"
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{40, 60, 80, 99, 100, 120, 160} {
			m, f, _, _ := togetherFixture(t, w, 30, l, "a")
			f.group = togetherGroup(m.changeID, "a", reason, readmodel.ScreenRespond, readmodel.ScreenRespond)
			typ(m, "S")
			sendTop(t, m)
			for range 6 {
				for i, line := range strings.Split(screenOf(m), "\n") {
					if n := cellWidth(line); n > w {
						t.Errorf("%v %d: line %d is %d wide: %q", l, w, i, n, line)
					}
					if i := strings.Index(line, "安全です"); i >= 0 && strings.Count(line[:i], "│") < 2 {
						t.Errorf("%v %d: the reason's line has no side: %q", l, w, line)
					}
				}
				typ(m, "j")
			}
		}
	}
}
