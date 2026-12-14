package tui

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/agentask"
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// fakeAsker is the agent of the tests: it records the texts asked, and answers with
// answer (or, when block is set, once its context is done, after delay).
type fakeAsker struct {
	mu       sync.Mutex
	texts    []string
	answer   string
	block    bool
	delay    time.Duration
	stopped  chan struct{}
	returned atomic.Int32 // the questions stopped that returned
}

func newFakeAsker(answer string) *fakeAsker {
	return &fakeAsker{answer: answer, stopped: make(chan struct{}, 8)}
}

func (a *fakeAsker) Ask(ctx context.Context, text string) (agentask.Answer, error) {
	a.mu.Lock()
	a.texts = append(a.texts, text)
	block, delay, answer := a.block, a.delay, a.answer
	a.mu.Unlock()
	if block {
		<-ctx.Done()
		a.stopped <- struct{}{}
		time.Sleep(delay)
		defer a.returned.Add(1)
		return agentask.Answer{}, ctx.Err()
	}
	return agentask.Answer{Text: answer, Took: 3 * time.Second}, nil
}

func (a *fakeAsker) asked() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.texts...)
}

// A on the overview asks about the whole change: the input, ctrl+s, the waiting screen,
// and the answer (drawn, control characters gone). Nothing is written to the store.
// On wire (#147 段 6c): what is asked is Query.AskText's, made from the store and git's
// diff, which the fakes do not make.
func TestAskOverview(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	a := newFakeAsker("**答え**\x1b]52;c;aGk=\x07です")
	opt := f.options()
	opt.Asker, opt.AskerName = a, "claude"
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("A 相談 (claude)")
	r.key("A")
	r.waitFor("ctrl+s 送る")
	r.typeText("何が壊れうる？")
	r.key("ctrl+s")
	r.waitFor("エージェントの答え (claude, 3 秒)")
	r.waitFor("です")
	if strings.Contains(r.raw(), "\x1b]52") {
		t.Error("the answer's escape reached the screen")
	}
	if strings.Contains(r.screen(), "d 返信の下書きにする") {
		t.Error("d is offered for an answer about the whole change")
	}
	texts := a.asked()
	if len(texts) != 1 || !strings.Contains(texts[0], "何が壊れうる？") || !strings.Contains(texts[0], "三と四を英語に") {
		t.Fatalf("asked %q", texts)
	}
	ths, err := f.tui.Query.Threads(context.Background(), me, f.change, app.ThreadFilter{State: "all"})
	if err != nil || len(ths) != 0 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	r.key("esc")
	r.waitFor("C 全体のコメント")
}

// Without [agent], A says why and opens nothing.
func TestAskNoAgent(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.pop()
	press(m, "A")
	if m.input != nil || !strings.Contains(m.status, "[agent] がありません") {
		t.Fatalf("input %v, status %q", m.input != nil, m.status)
	}
}

// esc while waiting stops the agent (its context); A right after is refused until the
// stopped question returns, and its late answer is not shown. On wire: the question is
// Query.AskText's (the store and git), which the fakes do not make.
func TestAskEscStops(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	a := newFakeAsker("")
	a.block, a.delay = true, 700*time.Millisecond
	opt := f.options()
	opt.Asker = a
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("C 全体のコメント")
	r.key("A")
	r.waitFor("ctrl+s 送る")
	r.typeText("一つ目")
	r.key("ctrl+s")
	r.waitFor("エージェントに相談中")
	r.waitUntil("asked", screenWait, func(string) bool { return len(a.asked()) == 1 })
	r.key("esc")
	select {
	case <-a.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("esc did not stop the agent")
	}
	r.waitFor("相談をやめました")
	r.key("A")
	r.waitFor("前の質問を止めています")
	// once it returned, A asks again (and the old question's end shows nothing)
	a.mu.Lock()
	a.block, a.answer = false, "二つ目の答え"
	a.mu.Unlock()
	// The stopped question returns 0.7 s after it stopped: A is refused until then, and
	// asks once it did. The test waits for it to return, not for a time (#149), and presses
	// A again while the screen does not take it (the model counts the question as running
	// until just after Ask returns).
	r.waitUntil("the stopped question returned", screenWait, func(string) bool { return a.returned.Load() == 1 })
	r.waitUntil("A taken once the question returned", screenWait, func(s string) bool {
		if strings.Contains(s, "ctrl+s 送る") {
			return true
		}
		r.key("A")
		time.Sleep(100 * time.Millisecond)
		return false
	})
	r.typeText("二つ目")
	r.key("ctrl+s")
	r.waitFor("二つ目の答え")
}

// The diff's A: the line (or range) under the cursor, on the head the diff shows; the
// thread of a thread's row; the thread whose fix commits are shown.
func TestAskDiffTargets(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000001", State: "open", Anchor: &readmodel.Anchor{Path: "a.go", Side: "RIGHT", Line: 3}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.opt.Asker = newFakeAsker("")
	m.ov.HeadOID, m.diff.HeadOID = "h1", "h1"
	m.dview.build(m)
	// the row of "three"
	for i, r := range m.dview.rows {
		if r.kind == rowLine && r.line.Text == "three" {
			m.dview.cursor = i
		}
	}
	press(m, "V", "j", "A")
	if m.input == nil || m.input.kind != inAsk {
		t.Fatalf("no input: %q", m.status)
	}
	r := m.input.ask.Range
	if r == nil || r.Path != "a.go" || r.Side != "RIGHT" || r.StartLine != 3 || r.Line != 4 || r.HeadOID != "h1" || r.Mode != app.RangeAll || m.input.ask.Thread != "" {
		t.Fatalf("target = %+v %+v", m.input.ask, r)
	}
	m.input = nil
	for i, r := range m.dview.rows {
		if r.kind == rowThread && r.head {
			m.dview.cursor = i
			break
		}
	}
	press(m, "A")
	if m.input == nil || m.input.ask.Thread != "thr_000001" || m.input.ask.Range != nil {
		t.Fatalf("thread row: %+v (%q)", m.input, m.status)
	}
	m.input = nil
	m.dview.rng.mode, m.dview.rng.thread = app.RangeThread, "thr_000001"
	press(m, "A")
	if m.input == nil || m.input.ask.Thread != "thr_000001" {
		t.Fatalf("fix commits: %+v (%q)", m.input, m.status)
	}
}

// d on an answer about a local thread opens the reply's input with the answer; nothing is
// written until it is saved, and saving closes the answer and shows the thread. On wire:
// the question about the thread is Query.AskText's (the store and git).
func TestAskDraftLocal(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := context.Background()
	th, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Body: "始まり"})
	if err != nil {
		t.Fatal(err)
	}
	a := newFakeAsker("こう返すとよい")
	opt := f.options()
	opt.Asker, opt.AskerName = a, "claude"
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("スレッド (未解決 1 / 全 1)")
	r.key("t")
	r.waitFor("スレッド (1)")
	r.key("enter")
	r.waitFor("始まり")
	r.key("A")
	r.waitFor("ctrl+s 送る")
	r.typeText("どう返す？")
	r.key("ctrl+s")
	r.waitFor("d 返信の下書きにする")
	if texts := a.asked(); len(texts) != 1 || !strings.Contains(texts[0], "始まり") {
		t.Fatalf("asked %q", texts)
	}
	r.key("d")
	r.waitFor("ctrl+s 下書きとして保存")
	got, err := f.tui.Query.Thread(ctx, me, string(th.ID))
	if err != nil || len(got.Comments) != 1 {
		t.Fatalf("written before saving: %+v, %v", got, err)
	}
	r.key("ctrl+s")
	r.waitFor("下書きを保存しました")
	r.waitUntil("the thread", screenWait, func(s string) bool {
		return strings.Contains(s, "r 返信") && !strings.Contains(s, "エージェントの答え")
	})
	got, err = f.tui.Query.Thread(ctx, me, string(th.ID))
	if err != nil || len(got.Comments) != 2 || got.Comments[1].Body != "こう返すとよい" || string(got.Comments[1].Author) != string(me) {
		t.Fatalf("thread = %+v, %v", got, err)
	}
}

// d on an answer about a GitHub thread opens inGHReply with the answer cut to a reply's
// limit; an existing reply draft is asked about first.
func TestAskDraftGitHub(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000002", State: "open", Origin: string(review.OriginGitHub),
		GitHub: &readmodel.ThreadGitHub{CanReply: true}, ReplyDraft: &readmodel.ReplyDraft{ID: "rpl_1", Body: "前の"}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	long := strings.Repeat("あ", review.MaxReplyBytes/3+10)
	m.aq = askState{phase: askAnswered, seq: 4, target: app.AskTarget{Change: "chg_x", Thread: th.ID}, answer: agentask.Answer{Text: long}}
	m.pushView(&askView{})
	press(m, "d")
	if m.confirm == nil || m.input != nil {
		t.Fatal("the reply draft there was not asked about")
	}
	press(m, "y")
	if m.input == nil || m.input.kind != inGHReply || m.input.fromAsk != 4 {
		t.Fatalf("input = %+v", m.input)
	}
	if b := m.input.body(); len(b) > review.MaxReplyBytes || !strings.HasPrefix(long, b) || !strings.Contains(m.status, "途中で切って") {
		t.Fatalf("body %d bytes, status %q", len(b), m.status)
	}
	// a failed answer, or one about a range, has no d
	m.input = nil
	m.aq.err = context.Canceled
	press(m, "d")
	if m.input != nil || m.confirm != nil {
		t.Error("d on a failure")
	}
	m.aq.err, m.aq.target = nil, app.AskTarget{Change: "chg_x", Range: &app.AskRange{Path: "a.go", Line: 3}}
	press(m, "d")
	if m.input != nil || m.confirm != nil {
		t.Error("d on a range")
	}
}

// stopAsks stops the questions still asked and waits for them.
func TestAskStopAsks(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	a := newFakeAsker("")
	a.block = true
	m.opt.Asker = a
	m.asks = &askRuns{cancels: map[int]context.CancelFunc{}}
	ctx, cancel := context.WithCancel(context.Background())
	m.asks.cancels[1] = cancel
	m.asks.wg.Add(1)
	m.asks.running.Add(1)
	go func() {
		defer m.asks.wg.Done()
		defer m.asks.running.Add(-1)
		a.Ask(ctx, "x")
	}()
	m.stopAsks(5 * time.Second)
	if m.askRunning() {
		t.Fatal("still running")
	}
	select {
	case <-a.stopped:
	default:
		t.Fatal("not stopped")
	}
}

// The answer about a GitHub thread that cannot be replied to has no d on its keys' line,
// and ? shows the answer's keys.
func TestAskKeysCannotReply(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000005", State: "open", Origin: string(review.OriginGitHub),
		GitHub: &readmodel.ThreadGitHub{CanReply: false}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.aq = askState{phase: askAnswered, seq: 1, target: app.AskTarget{Change: "chg_x", Thread: th.ID}, answer: agentask.Answer{Text: "答え"}}
	m.pushView(&askView{})
	if s := screenOf(m); strings.Contains(s, "d 返信の下書きにする") || !strings.Contains(s, "a もう一度聞く") {
		t.Fatalf("keys:\n%s", s)
	}
	m.findThread(th.ID).GitHub.CanReply = true
	if s := screenOf(m); !strings.Contains(s, "d 返信の下書きにする") {
		t.Fatalf("keys:\n%s", s)
	}
	press(m, "?")
	if s := screenOf(m); !strings.Contains(s, "相談の答え") {
		t.Fatalf("help:\n%s", s)
	}
}
