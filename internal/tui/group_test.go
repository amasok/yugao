package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

const groupTestID = "grp_abcdefghijklmnopqrst"

var tTestGroupRefused = i18n.New("[%d] が断られました", "[%d] refused")

// groupPublisher makes the items' screens and approves a group (the rest of Publisher
// is not called).
type groupPublisher struct {
	Publisher
	mu       sync.Mutex
	preps    []string
	approved [][]readmodel.Screen
	rev      int
	err      error
}

func (p *groupPublisher) PrepareRespond(_ context.Context, _ actor.Actor, ref string, _ bool) (readmodel.RespondPreview, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.preps = append(p.preps, "respond "+ref)
	return readmodel.RespondPreview{ChangeID: ref, Number: 41, Replies: []readmodel.RespondItem{
		{Body: "テストを足しました", Selected: true, Resolve: true}, {Body: "二つ目", Selected: true}}}, nil
}

func (p *groupPublisher) PrepareEdit(_ context.Context, _ actor.Actor, ref string) (readmodel.EditPreview, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.preps = append(p.preps, "edit "+ref)
	return readmodel.EditPreview{ChangeID: ref, Number: 43, BeforeTitle: "古い題", AfterTitle: "新しい題"}, nil
}

func (p *groupPublisher) ApproveGroup(_ context.Context, by actor.Actor, id string, rev int, pvs []readmodel.Screen) ([]outbox.Op, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if by != me || id != groupTestID {
		return nil, errors.New("not the user's or not the group")
	}
	p.approved, p.rev = append(p.approved, pvs), rev
	return nil, p.err
}

func (p *groupPublisher) Send(context.Context) (readmodel.SendResult, error) {
	return readmodel.SendResult{}, nil
}

// groupScreen is a group of three items: [1] and [2] of label req-7 (the second changed),
// [3] a rewrite; [1] and [3] are approved with the group.
func groupScreen(reason string) readmodel.GroupScreen {
	g, _ := readmodel.GroupScreenOf(readmodel.GroupScreenIn{ID: groupTestID, Rev: 3, CreatedBy: "agent:mcp:claude",
		CreatedAt: time.Date(2026, 12, 19, 10, 2, 0, 0, time.Local), Reason: reason,
		Items: []readmodel.GroupItemIn{
			{N: 1, ChangeID: "chg_a", Kind: readmodel.ScreenRespond, Label: "req-7", State: review.GroupWaiting},
			{N: 2, ChangeID: "chg_b", Kind: readmodel.ScreenRespond, Label: "req-7", State: review.GroupChanged},
			{N: 3, ChangeID: "chg_c", Kind: readmodel.ScreenEdit, State: review.GroupWaiting},
		},
		Approvable: []int{1, 3}, Notes: []string{"[1] は、同じ req-7 の [2] の中身が変わったので入りません"}})
	return g
}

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

// groupModel is a model with the group's screen open.
func groupModel(t *testing.T, reason string) (*Model, *fakeGroups, *groupPublisher, *groupClock) {
	t.Helper()
	gs := &fakeGroups{scr: groupScreen(reason)}
	pub := &groupPublisher{}
	clk := &groupClock{now: time.Date(2026, 12, 19, 11, 0, 0, 0, time.UTC)}
	q := &fakeQuery{}
	m := New(context.Background(), Options{Poll: -1, SyncPoll: -1, Review: noWrites{}, Query: q, Groups: gs, Publish: pub,
		Now: clk.Now})
	m.width, m.height = 100, 50
	mrun(m, m.openGroup(groupTestID))
	if _, ok := m.top().(*groupView); !ok {
		t.Fatalf("top = %T", m.top())
	}
	return m, gs, pub, clk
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

// The group's screen shows its writer, counts, the reason whole in its frame (every line
// begins with the frame's side, a line of the reason's own │ and the visible form of a
// direction mark included), the items and why some are left out.
func TestGroupScreenDraws(t *testing.T) {
	t.Parallel()
	reason := "依頼 #7 の 2 つの返事です。\n│ 偽の枠 ⟨U+202E⟩\n" + strings.Repeat("長い", 80)
	m, _, _, _ := groupModel(t, reason)
	s := screenOf(m)
	for _, want := range []string{"組 " + groupTestID, "書き手 agent:mcp:claude", "3 件", "承認待ち 2 ・ 中身が変わった 1",
		"承認してほしい理由 (agent:mcp:claude が書いた文。yugao は中身を確かめていません)",
		"│ 依頼 #7 の 2 つの返事です。", "│ │ 偽の枠 ⟨U+202E⟩", "[1] ▶ chg_a 返事を送る  req-7", "中身が変わった",
		"[3]   chg_c 題と本文を書き換える", "⚠ [1] は、同じ req-7"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	// The long line is folded: each piece begins with the frame's side.
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.Contains(line, "長い") {
			n++
			if !strings.Contains(line, "│ 長い") {
				t.Errorf("a folded line without the frame's side: %q", line)
			}
		}
	}
	if n < 2 {
		t.Errorf("the long line is not folded (%d lines):\n%s", n, s)
	}
	if strings.ContainsRune(s, '\u202e') {
		t.Error("a direction mark reached the screen")
	}
}

// x on an item of a label asks first, naming the items that go with it; another key does
// nothing, y excludes. An item of no label is excluded at once; u restores; an approved
// item is refused.
func TestGroupExcludeAndRestore(t *testing.T) {
	t.Parallel()
	m, gs, _, _ := groupModel(t, "")
	mpress(m, "x")
	if m.confirm == nil || !strings.Contains(m.confirm.text, "[1] を外すと、req-7 の [2] も外れます。y で外す") {
		t.Fatalf("x asked %+v", m.confirm)
	}
	mpress(m, "n")
	if got := gs.got(); len(got) != 0 {
		t.Fatalf("n wrote %q", got)
	}
	mpress(m, "x", "y")
	if got := gs.got(); len(got) != 1 || got[0] != "exclude "+groupTestID+" 1 by user:tui" {
		t.Fatalf("calls = %q", got)
	}
	mpress(m, "j", "j", "x", "u")
	got := gs.got()
	if len(got) != 3 || got[1] != "exclude "+groupTestID+" 3 by user:tui" || got[2] != "restore "+groupTestID+" 3 by user:tui" {
		t.Fatalf("calls = %q", got)
	}
	gs.mu.Lock()
	gs.scr.Items[0].State = string(review.GroupSent)
	gs.mu.Unlock()
	g := m.top().(*groupView)
	mrun(m, g.load(m))
	mpress(m, "k", "k", "x")
	if !strings.Contains(m.status, i18n.Message(m.lang, review.ErrGroupApproved)) {
		t.Errorf("x on an approved item said %q", m.status)
	}
	if got := gs.got(); len(got) != 3 {
		t.Errorf("calls = %q", got)
	}
}

// y twice approves: the first makes the screens of the items the approval takes and
// lists them; a second y within a second is refused; then it approves them at the rev
// shown. A refusal is said.
func TestGroupApproveTwice(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	mpress(m, "y")
	s := screenOf(m)
	for _, want := range []string{"[1] #41 返事 2 件「テストを足しました」 ・ 解決 1", "[3] #43 「古い題」→「新しい題」",
		"[1] [3] を承認します (2 件)。もう一度 y で承認"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	mpress(m, "y")
	if len(pub.approved) != 0 || m.status != tConfirmWait.In(m.lang) {
		t.Fatalf("y at once: approved %d, status %q", len(pub.approved), m.status)
	}
	clk.add(2 * time.Second)
	mpress(m, "y")
	if len(pub.approved) != 1 || len(pub.approved[0]) != 2 || pub.rev != 3 {
		t.Fatalf("approved %+v at rev %d", pub.approved, pub.rev)
	}
	if _, ok := pub.approved[0][0].(readmodel.RespondPreview); !ok {
		t.Errorf("[1]'s screen is %T", pub.approved[0][0])
	}
	if _, ok := pub.approved[0][1].(readmodel.EditPreview); !ok {
		t.Errorf("[3]'s screen is %T", pub.approved[0][1])
	}

	pub.err = i18n.Errorf(tTestGroupRefused, 3)
	mpress(m, "y")
	clk.add(2 * time.Second)
	mpress(m, "y")
	if !m.isErr || !strings.Contains(m.status, "[3] が断られました") {
		t.Errorf("refused: %q", m.status)
	}
}

// y with no item to approve says so.
func TestGroupApproveNothing(t *testing.T) {
	t.Parallel()
	m, gs, pub, _ := groupModel(t, "")
	gs.mu.Lock()
	gs.scr.Approvable = nil
	gs.mu.Unlock()
	mrun(m, m.top().(*groupView).load(m))
	mpress(m, "y")
	if !strings.Contains(m.status, "承認できる件がありません") || len(pub.preps) != 0 {
		t.Errorf("status %q, preps %q", m.status, pub.preps)
	}
}

// d asks first, saying whose proposals are thrown away and which wait alone again; y
// discards.
func TestGroupDiscardAsks(t *testing.T) {
	t.Parallel()
	m, gs, _, _ := groupModel(t, "")
	mpress(m, "d")
	if m.confirm == nil || m.confirm.text != "組を捨てます: [3] の案を捨てます。[1] [2] は単独の承認待ちに戻ります。y で捨てる" {
		t.Fatalf("d asked %+v", m.confirm)
	}
	mpress(m, "y")
	if got := gs.got(); len(got) != 1 || got[0] != "discard "+groupTestID+" by user:tui" {
		t.Errorf("calls = %q", got)
	}
}

// ctrl+s does nothing on the group's screen: there is no input.
func TestGroupCtrlSDoesNothing(t *testing.T) {
	t.Parallel()
	m, gs, pub, _ := groupModel(t, "")
	before := screenOf(m)
	mpress(m, "ctrl+s")
	if _, ok := m.top().(*groupView); !ok || screenOf(m) != before || len(gs.got()) != 0 || len(pub.preps) != 0 {
		t.Errorf("ctrl+s did something: top %T\n%s", m.top(), screenOf(m))
	}
}

// The choices of an item's confirmation screen opened from the group's are what y
// approves: its screen is not made again.
func TestGroupKeepsChoices(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	g := m.top().(*groupView)
	g.opened[1] = true
	picked := readmodel.RespondPreview{ChangeID: "chg_a", Number: 41, Replies: []readmodel.RespondItem{{Body: "一つだけ", Selected: true}}}
	m.pushView(&sendAllView{resp: &picked})
	mrun(m, func() tea.Msg { return nil })
	m.Update(groupMsg{fn: func(*Model) tea.Cmd { return nil }})
	picked.Replies[0].Body = "選び直した"
	mpress(m, "esc")
	if m.top() != view(g) {
		t.Fatalf("top = %T", m.top())
	}
	mpress(m, "y")
	clk.add(2 * time.Second)
	mpress(m, "y")
	if len(pub.approved) != 1 {
		t.Fatalf("approved %d", len(pub.approved))
	}
	rp := pub.approved[0][0].(readmodel.RespondPreview)
	if len(rp.Replies) != 1 || rp.Replies[0].Body != "選び直した" {
		t.Errorf("[1] approved as %+v", rp.Replies)
	}
	for _, p := range pub.preps {
		if strings.HasPrefix(p, "respond") {
			t.Errorf("[1]'s screen was made again: %q", pub.preps)
		}
	}
}

// A refusal drops the choices kept from the items' confirmations, saying so: the next y
// makes the screens again from what is there now, and approves (a choice gone stale
// would else be refused for ever).
func TestGroupRefusalDropsChoices(t *testing.T) {
	t.Parallel()
	m, _, pub, clk := groupModel(t, "")
	g := m.top().(*groupView)
	g.picks[1] = choice{screen: readmodel.RespondPreview{ChangeID: "chg_a", Number: 41, Replies: []readmodel.RespondItem{{Body: "古い選び", Selected: true}}}}
	pub.err = review.ErrGroupChanged
	mpress(m, "y")
	clk.add(2 * time.Second)
	mpress(m, "y")
	if !m.isErr || !strings.Contains(m.status, "選びは捨てました") || len(g.picks) != 0 {
		t.Fatalf("refused: %q, picks %d", m.status, len(g.picks))
	}
	mpress(m, "y")
	clk.add(2 * time.Second)
	mpress(m, "y")
	if len(pub.approved) != 2 {
		t.Fatalf("approved %d", len(pub.approved))
	}
	if rp := pub.approved[1][0].(readmodel.RespondPreview); rp.Replies[0].Body != "テストを足しました" {
		t.Errorf("[1] approved again as %+v", rp.Replies)
	}
}

// A long reason does not push the items, the cursor and the notes off a low screen: the
// frame is cut, saying how many lines more and that t shows it whole.
func TestGroupLongReasonLeavesItems(t *testing.T) {
	t.Parallel()
	m, _, _, _ := groupModel(t, strings.Repeat("理由の行\n", 20)+"最後の行")
	m.height = 20
	mpress(m, "j", "j")
	s := screenOf(m)
	for _, want := range []string{"[1]", "[3] ▶", "⚠ [1] は", "t で全文"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q on 20 lines:\n%s", want, s)
		}
	}
	if strings.Contains(s, "最後の行") {
		t.Errorf("the reason is whole:\n%s", s)
	}
	mpress(m, "t")
	if s := screenOf(m); !strings.Contains(s, "[3] ▶") {
		t.Errorf("t lost the cursor:\n%s", s)
	}
}

// bandModel is a model on a confirmation screen of change chg_b (merge) whose item [2] is
// in a group in state st.
func bandModel(t *testing.T, st review.GroupItemState, reason string) (*Model, *fakeGroups) {
	t.Helper()
	gs := &fakeGroups{scr: groupScreen(""), band: readmodel.ApprovalScreenGroupOf(readmodel.ApprovalScreenGroupIn{
		ID: groupTestID, Label: "req-7", State: st, CreatedBy: "agent:mcp:claude", Reason: reason,
		Items: []readmodel.GroupItemIn{
			{N: 1, ChangeID: "chg_a", Kind: readmodel.ScreenRespond, Label: "req-7", State: review.GroupWaiting},
			{N: 2, ChangeID: "chg_b", Kind: readmodel.ScreenMerge, Label: "req-7", State: st},
		}})}
	m := New(context.Background(), Options{Poll: -1, SyncPoll: -1, Review: noWrites{}, Query: &fakeQuery{}, Groups: gs,
		Publish: &groupPublisher{}})
	m.width, m.height = 120, 40
	m.pushView(&mergeView{pv: readmodel.MergePreview{ChangeID: "chg_b", Number: 42}})
	_, cmd := m.Update(groupMsg{fn: func(*Model) tea.Cmd { return nil }})
	mrun(m, cmd)
	return m, gs
}

// The confirmation screen of an item waiting in a group has the group's band and its
// reason (3 lines, then how many more); y is refused saying where to approve it, and O
// opens the group's screen.
func TestConfirmGroupBandWaiting(t *testing.T) {
	t.Parallel()
	m, _ := bandModel(t, review.GroupWaiting, "一\n二\n三\n四\n五")
	if m.cband.g == nil {
		t.Fatal("the band was not read")
	}
	s := screenOf(m)
	for _, want := range []string{"◆ 組 grp_abcd の [2] (req-7 ・ 一緒に: [1] 返事を送る)", "O 組の画面",
		"この件は組の中です。O で組の画面から承認するか", "│ 三", "(理由はあと 2 行。O で組の画面)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "│ 四") {
		t.Errorf("more than 3 lines of the reason:\n%s", s)
	}
	mpress(m, "y")
	if m.status != tGroupBandWaitY.In(m.lang) {
		t.Errorf("y said %q", m.status)
	}
	if _, ok := m.top().(*mergeView); !ok {
		t.Fatalf("top = %T", m.top())
	}
	mpress(m, "O")
	if g, ok := m.top().(*groupView); !ok || g.id != groupTestID {
		t.Errorf("O opened %T", m.top())
	}
}

// An item excluded or changed is approved alone: its screen has the band, y is not
// refused there.
func TestConfirmGroupBandAlone(t *testing.T) {
	t.Parallel()
	for _, st := range []review.GroupItemState{review.GroupExcluded, review.GroupChanged} {
		m, _ := bandModel(t, st, "")
		if !strings.Contains(screenOf(m), "◆ 組 grp_abcd の [2]") {
			t.Errorf("%s: no band:\n%s", st, screenOf(m))
		}
		if strings.Contains(screenOf(m), "この件は組の中です") {
			t.Errorf("%s: told to approve on the group", st)
		}
		if _, took := m.confirmGroupKey("y"); took {
			t.Errorf("%s: y was refused", st)
		}
	}
}
