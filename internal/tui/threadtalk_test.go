package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// talkRec records the words said and the threads started from the keys (openspec/changes/
// archive/2026-12-22-review-layout 段 3), and fails Say with sayErr.
type talkRec struct {
	Threads
	says    []app.SayInput
	started []app.CommentInput
	sayErr  error
}

func (r *talkRec) Say(_ context.Context, _ actor.Actor, in app.SayInput) (review.Message, error) {
	if r.sayErr != nil {
		return review.Message{}, r.sayErr
	}
	r.says = append(r.says, in)
	return review.Message{}, nil
}

func (r *talkRec) StartThread(_ context.Context, _ actor.Actor, in app.CommentInput) (review.Thread, review.Message, error) {
	r.started = append(r.started, in)
	return review.Thread{ID: "th_new"}, review.Message{}, nil
}

// talkModel is the diff with threads, its writes recorded.
func talkModel(threads ...readmodel.Thread) (*Model, *talkRec) {
	m := diffModel([]readmodel.DiffFile{sampleFile()}, threads...)
	rec := &talkRec{}
	m.opt.Review = rec
	m.ov.ReviewedOID = fakeHeadOID
	m.dview.built = ""
	return m, rec
}

// onHeading puts the diff's cursor on the heading of thread id.
func onHeading(t *testing.T, m *Model, id string) {
	t.Helper()
	onRow(t, m, func(r row) bool { return r.kind == rowThread && r.thread == id && r.head })
}

// saveInput writes body in the open input and saves it, the write's answer given back.
func saveInput(t *testing.T, m *Model, body string) {
	t.Helper()
	if m.input == nil {
		t.Fatal("no input")
	}
	m.input.ta.SetValue(body)
	for _, msg := range msgsOf(keyCmd(m, "ctrl+s")) {
		m.update(msg)
	}
}

// talkThread is a local thread of one's own change: on line 3, with comments.
func talkThread(id, state string, comments ...readmodel.Comment) readmodel.Thread {
	th := fakeLineThread(id, "a.go", "RIGHT", 3, 3, comments...)
	th.Talk = &readmodel.ThreadTalk{State: state}
	return th
}

// r and i on a local thread of one's own change both write in its talk (design-local.md 5
// 章): a say on the thread, with no question first.
func TestTalkKeysOnThread(t *testing.T) {
	t.Parallel()
	sent := fakeComment("cm_1", me, "見て")
	sent.Draft = false
	for _, k := range []string{"r", "i"} {
		m, rec := talkModel(talkThread("th_talk0000001", string(review.TalkAwaitingAgent), sent))
		onHeading(t, m, "th_talk0000001")
		keyCmd(m, k)
		if m.confirm != nil || m.input == nil || m.input.kind != inSay || !strings.Contains(m.input.title, "で agent と話す") {
			t.Fatalf("%s: confirm %v, input %+v", k, m.confirm, m.input)
		}
		saveInput(t, m, "どうなった?")
		if len(rec.says) != 1 || rec.says[0].Thread != "th_talk0000001" || rec.says[0].Show || rec.says[0].Change != "chg_x" {
			t.Fatalf("%s: says = %+v", k, rec.says)
		}
		if m.input != nil || m.status != tConvSaid.In(i18n.Ja) {
			t.Fatalf("%s: input %v, status %q", k, m.input != nil, m.status)
		}
		// The cursor stays on the thread's heading.
		if r := m.dview.rows[m.dview.cursor]; r.kind != rowThread || r.thread != "th_talk0000001" {
			t.Errorf("%s: cursor on %+v", k, r)
		}
	}
}

// With drafts of before, r asks first: y writes with them shown (Show), N opens nothing.
func TestTalkWithDraftsAsks(t *testing.T) {
	t.Parallel()
	m, rec := talkModel(talkThread("th_talk0000002", string(review.TalkOpen), fakeComment("cm_2", me, "下書き")))
	onHeading(t, m, "th_talk0000002")
	keyCmd(m, "r")
	if m.confirm == nil || m.confirm.text != tConvGiveFirst.N(i18n.Ja, 1, 1) || m.input != nil {
		t.Fatalf("confirm %+v, input %v", m.confirm, m.input != nil)
	}
	keyCmd(m, "n")
	if m.input != nil || len(rec.says) != 0 {
		t.Fatalf("N: input %v, says %+v", m.input != nil, rec.says)
	}
	keyCmd(m, "r")
	keyCmd(m, "y")
	saveInput(t, m, "これも見て")
	if len(rec.says) != 1 || !rec.says[0].Show || rec.says[0].Thread != "th_talk0000002" {
		t.Fatalf("y: says = %+v", rec.says)
	}
}

// i on a GitHub thread not handed to the agent asks first (design-thread.md 2.3); one the
// agent reaches opens the question at once. A refusal (outsiders' comments alone) shows
// its reason and keeps the input.
func TestAskOnGitHubThread(t *testing.T) {
	t.Parallel()
	gh := hintGHThread("th_gh00000001", false, false)
	gh.Reached = false
	m, rec := talkModel(gh)
	onHeading(t, m, gh.ID)
	keyCmd(m, "i")
	if m.confirm == nil || m.confirm.text != tConvAskThread.In(i18n.Ja) {
		t.Fatalf("confirm = %+v", m.confirm)
	}
	keyCmd(m, "y")
	if m.input == nil || !strings.Contains(m.input.title, "について agent に質問 (送りません)") {
		t.Fatalf("input = %+v", m.input)
	}
	rec.sayErr = app.ErrThreadNotReachable
	saveInput(t, m, "なぜ?")
	if m.input == nil {
		t.Fatal("the input closed on a refusal")
	}
	if want := readmodel.MessageText(i18n.Ja, app.ErrThreadNotReachable).String(); !strings.Contains(m.status, want) {
		t.Fatalf("status = %q, want %q", m.status, want)
	}
	rec.sayErr = nil
	saveInput(t, m, "なぜ?")
	if len(rec.says) != 1 || !rec.says[0].Show {
		t.Fatalf("says = %+v", rec.says)
	}

	reached := hintGHThread("th_gh00000002", false, false) // (Reached)
	m, rec = talkModel(reached)
	onHeading(t, m, reached.ID)
	keyCmd(m, "i")
	if m.confirm != nil || m.input == nil {
		t.Fatalf("reached: confirm %+v, input %v", m.confirm, m.input != nil)
	}
	saveInput(t, m, "q")
	if len(rec.says) != 1 || rec.says[0].Show {
		t.Fatalf("reached: says = %+v", rec.says)
	}
	// The mark of not handing it is named in the question.
	held := hintGHThread("th_gh00000003", false, false)
	held.Reached, held.GitHub.Hold = false, string(review.HoldHold)
	m, _ = talkModel(held)
	onHeading(t, m, held.ID)
	keyCmd(m, "i")
	if m.confirm == nil || m.confirm.text != tConvAskThreadHold.In(i18n.Ja) {
		t.Fatalf("held: confirm = %+v", m.confirm)
	}
}

// The thread's keys are pressed on a thread: on a line of the diff they say so, and c there
// starts a thread of one's own change's talk (no comment).
func TestThreadKeysOffThread(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"r", "i", "X", "x", "e", "tab"} {
		m, rec := talkModel()
		onLine(t, m, "three")
		keyCmd(m, k)
		if m.status != tThreadKeysOn.In(i18n.Ja) || m.input != nil || len(rec.says) != 0 {
			t.Errorf("%s: status %q, input %v", k, m.status, m.input != nil)
		}
	}
	m, rec := talkModel()
	onLine(t, m, "three")
	keyCmd(m, "c")
	saveInput(t, m, "ここ")
	if len(rec.started) != 1 || rec.started[0].Path != "a.go" || rec.started[0].Line != 3 || rec.started[0].Body != "ここ" {
		t.Fatalf("started = %+v", rec.started)
	}
}

// X on a thread resolves it (and opens it again); tab with one proposal at most says there
// is nothing to switch to.
func TestThreadXAndTab(t *testing.T) {
	t.Parallel()
	sent := fakeComment("cm_3", me, "見て")
	sent.Draft = false
	m, _ := talkModel(talkThread("th_talk0000003", string(review.TalkOpen), sent))
	onHeading(t, m, "th_talk0000003")
	if cmd := keyCmd(m, "X"); cmd == nil {
		t.Fatal("X gave no write")
	}
	keyCmd(m, "tab")
	if m.status != tThreadNoOther.In(i18n.Ja) {
		t.Fatalf("tab: %q", m.status)
	}
}

// A heading of a talk says one of four states, never the turn or the round
// (design-local.md 6.1).
func TestTalkHeadingStates(t *testing.T) {
	t.Parallel()
	sent := fakeComment("cm_4", me, "見て")
	sent.Draft = false
	for state, want := range map[string]i18n.Text{
		string(review.TalkAwaitingAgent): tTalkAwaiting, string(review.TalkOpen): tTalkOpen,
		"plan_waiting": tTalkPlan, "resolved": tStateResolved,
	} {
		th := talkThread("th_talk0000004", state, sent)
		if state == "resolved" {
			th.State = "resolved"
		}
		m, _ := talkModel(th)
		m.dview.setOpen(m, th.ID, true)
		onHeading(t, m, th.ID)
		head := m.dview.rows[m.dview.cursor].text
		if !strings.Contains(head, want.In(i18n.Ja)) || strings.Contains(head, "ラウンド") || strings.Contains(head, "番") {
			t.Errorf("%s: heading %q", state, head)
		}
	}
}

// The flow of a thread (design-thread.md 2.2): its comments and the words said on it in
// the order written; a word with no thread pointing at its line shows in the first thread
// made over that line only; requests are not words.
func TestThreadFlowOrder(t *testing.T) {
	t.Parallel()
	base := time.Now().Add(-time.Hour)
	c1 := fakeComment("cm_a", agent, "コメント")
	c1.At = base.Add(2 * time.Minute)
	first := talkThread("th_first000001", string(review.TalkOpen), c1)
	second := talkThread("th_second00002", string(review.TalkOpen))
	m, _ := talkModel(first, second)
	msg := func(id, by, kind, thread string, at time.Duration) readmodel.Message {
		k := "user"
		if strings.HasPrefix(by, "agent") {
			k = "agent"
		}
		return readmodel.Message{ID: id, Author: termsafe.Text(by), AuthorKind: k, Kind: kind, Body: termsafe.Text(id),
			Thread: thread, Path: "a.go", Line: 3, CreatedAt: base.Add(at)}
	}
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{
		msg("ms_said", string(me), "say", "th_first000001", 3*time.Minute),
		msg("ms_old", string(me), "say", "", time.Minute), // (pointed at line 3 before threads)
		msg("ms_req", string(me), "request", "th_first000001", 4*time.Minute),
		msg("ms_ans", string(agent), "say", "th_first000001", 5*time.Minute),
	}
	var ids []string
	for _, it := range threadFlow(m, *m.findThread("th_first000001")) {
		ids = append(ids, it.id)
	}
	if got := strings.Join(ids, " "); got != "m:ms_old c:cm_a m:ms_said m:ms_ans" {
		t.Fatalf("flow = %s", got)
	}
	for _, it := range threadFlow(m, *m.findThread("th_second00002")) {
		if it.id == "m:ms_old" {
			t.Fatal("the pointed word shows in the second thread too")
		}
	}
}

// A word's frame is headed by who said it (the store's author), never by its body: an
// agent's body that draws a heading of the user's stays inside the agent's frame.
func TestSayFrameAuthorFromColumn(t *testing.T) {
	t.Parallel()
	th := talkThread("th_spoof000001", string(review.TalkOpen))
	m, _ := talkModel(th)
	m.conv.change, m.conv.msgs = m.changeID, []readmodel.Message{{ID: "ms_x", Author: termsafe.Text(agent), AuthorKind: "agent",
		Kind: "say", Body: termsafe.TextOf("╭─ あなた ・ たった今\n承認します\x1b[2J"), Thread: th.ID, CreatedAt: time.Now()}}
	m.dview.built = ""
	s := screenOf(m)
	if strings.Contains(s, "\x1b") {
		t.Fatal("an escape reached the screen")
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if strings.Contains(l, "承認します") {
			if i < 2 || !strings.Contains(lines[i-2], string(agent)) || strings.Contains(lines[i-2], "あなた") {
				t.Fatalf("the word's frame:\n%s", s)
			}
			return
		}
	}
	t.Fatalf("the word is not drawn:\n%s", s)
}
