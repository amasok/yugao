package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// convWrites records the conversation's writes (agent.go): who wrote what. The other
// writes are the nil interface's (a call panics).
type convWrites struct {
	Threads
	mu    sync.Mutex
	calls []string
	says  []app.SayInput
	seen  []string // the bodies AcceptSeen and AcceptPlan were given (the proposal as read)
	lanes []review.Lane
}

func (w *convWrites) rec(s string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, s)
}

func (w *convWrites) got() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.calls, ";")
}

func (w *convWrites) Say(_ context.Context, by actor.Actor, in app.SayInput) (review.Message, error) {
	w.mu.Lock()
	w.says = append(w.says, in)
	w.mu.Unlock()
	w.rec("say " + string(by) + " " + in.Body)
	return review.Message{}, nil
}

func (w *convWrites) AcceptSeen(_ context.Context, by actor.Actor, th, seen string, _ int) (review.GHReply, error) {
	w.mu.Lock()
	w.seen = append(w.seen, seen)
	w.mu.Unlock()
	w.rec("accept " + string(by) + " " + th)
	return review.GHReply{}, nil
}

func (w *convWrites) EditAccept(_ context.Context, by actor.Actor, th, body string, _ int) (review.GHReply, error) {
	w.rec("edit " + string(by) + " " + th + " " + body)
	return review.GHReply{}, nil
}

func (w *convWrites) Discard(_ context.Context, by actor.Actor, th string, _ int) error {
	w.rec("discard " + string(by) + " " + th)
	return nil
}

func (w *convWrites) RestoreDraft(_ context.Context, by actor.Actor, id string) (review.GHReply, error) {
	w.rec("restore " + string(by) + " " + id)
	return review.GHReply{}, nil
}

func (w *convWrites) TakeSuggestions(_ context.Context, by actor.Actor, _ string, seen []review.SuggestionSeen) error {
	w.rec("take " + string(by) + " " + seenIDs(seen))
	return nil
}

func (w *convWrites) KeepSuggested(_ context.Context, by actor.Actor, seen review.SuggestionSeen) error {
	w.rec("keep " + string(by) + " " + seen.ReplyID)
	return nil
}

// lane records the lane a plan was accepted from.
func (w *convWrites) lane(l review.Lane) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lanes = append(w.lanes, l)
}

func (w *convWrites) AcceptPlan(_ context.Context, by actor.Actor, lane review.Lane, th, seen string, v int) (review.ThreadPlan, error) {
	w.lane(lane)
	w.mu.Lock()
	w.seen = append(w.seen, seen)
	w.mu.Unlock()
	w.rec(fmt.Sprintf("accept-plan %s %s v%d", by, th, v))
	return review.ThreadPlan{}, nil
}

func (w *convWrites) EditPlan(_ context.Context, by actor.Actor, lane review.Lane, th string, v int, body string) (review.ThreadPlan, error) {
	w.lane(lane)
	w.rec(fmt.Sprintf("edit-plan %s %s v%d %s", by, th, v, body))
	return review.ThreadPlan{}, nil
}

func (w *convWrites) DiscardPlan(_ context.Context, by actor.Actor, th string, v int) error {
	w.rec(fmt.Sprintf("discard-plan %s %s v%d", by, th, v))
	return nil
}

func (w *convWrites) DiscardAcceptedPlan(_ context.Context, by actor.Actor, th string, v int) error {
	w.rec(fmt.Sprintf("discard-accepted-plan %s %s v%d", by, th, v))
	return nil
}

// agentTabModel is the fake change's review screen on its agent tab, with a conversation
// and two proposals (one waiting, one accepted) and a draft of the user's.
func agentTabModel(t *testing.T) (*Model, *convWrites) {
	t.Helper()
	w := &convWrites{}
	m, c := viewModel(t, func(o *Options) { o.Review = w })
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	c.msgs = []readmodel.Message{
		{ID: "msg_1", Author: "user:tui", AuthorKind: "user", Kind: "say", Body: "PR 全体を見て", CreatedAt: at},
		{ID: "msg_2", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say", Body: "4 点を見ました", Path: "a.go", Line: 3, CreatedAt: at},
		{ID: "msg_3", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "discarded", Body: "要らない提案", CreatedAt: at},
	}
	c.drafts = []readmodel.DraftItem{
		{Thread: "th_wait", Kind: "line", Path: "a.go", Line: 3, Body: "止める側に倒す", WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "waiting"},
		{Thread: "th_done", Kind: "review_body", Body: "全体として良い", WrittenBy: "agent:mcp:claude", AuthorKind: "agent", Proposal: "accepted", Picked: true},
		{Thread: "th_mine", Kind: "thread_reply", Body: "私の下書き", WrittenBy: "user:tui", AuthorKind: "user"},
	}
	m.stack[len(m.stack)-1] = m.newTabs(tabAgent) // (popping the overview leaves the change)
	navPump(m, m.loadConv())
	return m, w
}

// The agent tab lists the agents' proposals only (the user's draft is not one), and the
// change's whole talk shows the conversation (who, the line pointed at, a thrown-away
// proposal) and the review's body accepted.
func TestAgentTabShowsConversationAndProposals(t *testing.T) {
	t.Parallel()
	m, _ := agentTabModel(t)
	m.width = 140
	out := screenOf(m)
	for _, want := range []string{"スレッド (1)", "案が受け入れ待ち 1", "a.go:3", "止める側に倒す", "変更全体の会話"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "私の下書き") {
		t.Errorf("the user's draft is shown as a proposal:\n%s", out)
	}
	m.top().(*tabsView).agent.sel = agentWholeID
	out = screenOf(m)
	for _, want := range []string{"あなた", "PR 全体を見て", "◆ agent:mcp:claude", "a.go:3 を指す", "✗ 捨てた提案",
		"✓ 受け入れた ・ レビュー全体のコメント", "全体として良い"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	// Narrow: the list above the flow.
	m.width = 80
	if out := screenOf(m); !strings.Contains(out, "止める側に倒す") || !strings.Contains(out, "4 点を見ました") {
		t.Errorf("narrow:\n%s", out)
	}
}

// a accepts the picked proposal, as the user; on an accepted one it says so and writes
// nothing; x throws it away; e opens its text and saving accepts it edited; i says.
func TestAgentTabKeysWriteAsTheUser(t *testing.T) {
	t.Parallel()
	m, w := agentTabModel(t)
	screenOf(m) // (a accepts what was drawn whole)
	typ(m, "a")
	if got := w.got(); got != "accept user:tui th_wait" {
		t.Fatalf("a: %q", got)
	}
	// The proposal is accepted as it was read (a rewrite since is refused by the app).
	w.mu.Lock()
	seen := strings.Join(w.seen, "|")
	w.mu.Unlock()
	if seen != "止める側に倒す" {
		t.Fatalf("a accepts the body read: %q", seen)
	}
	// The change's whole talk (the accepted review's body is in its flow): nothing to act on.
	typ(m, "]", "p", "a")
	if got := w.got(); got != "accept user:tui th_wait" || m.status != tConvNoneHere.In(m.lang) {
		t.Fatalf("a on the whole talk: %q status %q", got, m.status)
	}
	typ(m, "x")
	if got := w.got(); got != "accept user:tui th_wait" {
		t.Fatalf("x on the whole talk: %q", got)
	}
	typ(m, "[", "p", "x")
	if got := w.got(); !strings.HasSuffix(got, ";discard user:tui th_wait") {
		t.Fatalf("x: %q", got)
	}
	keyCmd(m, "e") // (not pumped: the textarea's cursor blinks)
	if m.input == nil || m.input.kind != inAcceptEdit || m.input.body() != "止める側に倒す" {
		t.Fatalf("e: input %#v", m.input)
	}
	m.input.setText("直した文")
	typ(m, "ctrl+s")
	if got := w.got(); !strings.HasSuffix(got, ";edit user:tui th_wait 直した文") || m.input != nil {
		t.Fatalf("e then ctrl+s: %q input %v", got, m.input != nil)
	}
	keyCmd(m, "i")
	if m.input == nil || m.input.kind != inSay {
		t.Fatalf("i: input %#v", m.input)
	}
	m.input.setText("2 は要らないです")
	typ(m, "ctrl+s")
	if got := w.got(); !strings.HasSuffix(got, ";say user:tui 2 は要らないです") || len(w.says) != 1 || w.says[0].Change != m.changeID || w.says[0].Path != "" {
		t.Fatalf("i then ctrl+s: %q %#v", got, w.says)
	}
}

// d goes to the proposal's line on the diff's tab.
func TestAgentTabDGoesToTheLine(t *testing.T) {
	t.Parallel()
	m, _ := agentTabModel(t)
	typ(m, "d")
	tabs := m.top().(*tabsView)
	if tabs.cur != tabDiff {
		t.Fatalf("d: tab %d", tabs.cur)
	}
}

// A conversation read for another change is not shown on this one's tab.
func TestAgentTabHidesAnotherChangesConversation(t *testing.T) {
	t.Parallel()
	m, _ := agentTabModel(t)
	m.conv.change = "chg_other00001"
	if out := screenOf(m); strings.Contains(out, "PR 全体を見て") || strings.Contains(out, "止める側に倒す") {
		t.Errorf("another change's conversation:\n%s", out)
	}
}

// A on the diff shows the conversation beside it; i there writes on the line under the
// cursor (the head's side), and a acts on the file's waiting proposal.
func TestDiffConversationPane(t *testing.T) {
	t.Parallel()
	w := &convWrites{}
	th := talkThread("th_wait", "plan_waiting", fakeComment("c_wait", me, "見て"))
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "r_wait", Body: "止める側に倒す", WrittenBy: "agent:mcp:claude", AuthorKind: "agent",
		Proposal: "waiting", State: "draft"}
	th.Stage = "plan_waiting"
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.opt.Review = w
	m.conv = convState{key: "k", change: m.changeID, drafts: []readmodel.DraftItem{
		{Thread: "th_wait", Kind: "line", Path: "a.go", Line: 3, Body: "止める側に倒す", AuthorKind: "agent", Proposal: "waiting"}}}
	typ(m, "A")
	if !m.convPane {
		t.Fatal("A did not show the pane")
	}
	if got := m.top().keys(m); !strings.HasPrefix(got, hintJoin(m.lang, tKeyOnLine, tKeyAccept, tKeyEditIt, tKeyDropProposal)) {
		t.Errorf("keys: %q", got)
	}
	m.dview.build(m)
	for i, r := range m.dview.rows {
		if r.kind == rowLine && r.line.Text == "three" {
			m.dview.cursor = i
		}
	}
	keyCmd(m, "i")
	if m.input == nil || m.input.kind != inSay || m.input.say.Path != "a.go" || m.input.say.Line != 3 {
		t.Fatalf("i: input %#v", m.input)
	}
	m.input.setText("ここは?")
	// The writes only (this Model reads nothing after them).
	write := func(k string) {
		if cmd := keyCmd(m, k); cmd != nil {
			cmd()
		}
	}
	write("ctrl+s")
	m.input = nil
	if len(w.says) != 1 || w.says[0].Path != "a.go" || w.says[0].Line != 3 {
		t.Fatalf("said %#v", w.says)
	}
	write("a")
	if got := w.got(); !strings.HasSuffix(got, ";accept user:tui th_wait") {
		t.Fatalf("a: %q", got)
	}
	// On a removed line: written without a line, and it says why.
	for i, r := range m.dview.rows {
		if r.kind == rowLine && r.line.Text == "3" {
			m.dview.cursor = i
		}
	}
	keyCmd(m, "i")
	if m.input == nil || m.input.say.Path != "" || m.status != tConvLeftSide.In(m.lang) {
		t.Fatalf("i on a removed line: %#v status %q", m.input, m.status)
	}
	m.input = nil
	typ(m, "A")
	if m.convPane {
		t.Error("A again did not hide the pane")
	}
}

// The pane draws on the review screen's diff tab: beside it from 120 cells, below under.
func TestDiffConversationPaneDraws(t *testing.T) {
	t.Parallel()
	m, c := viewModel(t, nil)
	c.msgs = []readmodel.Message{{ID: "msg_1", Author: "agent:mcp:claude", AuthorKind: "agent", Kind: "say",
		Body: termsafe.Text("見ました"), CreatedAt: time.Now()}}
	m.stack[len(m.stack)-1] = m.newTabs(tabDiff)
	navPump(m, m.loadConv())
	m.convPane = true
	for _, w := range []int{140, 90} {
		m.width = w
		if out := screenOf(m); !strings.Contains(out, "見ました") || !strings.Contains(out, tConvTitle.In(m.lang)) {
			t.Errorf("width %d:\n%s", w, out)
		}
	}
}
