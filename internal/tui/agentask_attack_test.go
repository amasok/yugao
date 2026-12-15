package tui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/agentask"
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on asking the agent from the TUI (Issue #35, design.md 6 章): the reply draft
// made of an answer, a head that moves while waiting, hostile answers, answers of an
// older question, and the questions still being asked when a screen is left.

func outboxCount(t *testing.T, f *pubFixture) int {
	t.Helper()
	var n int
	if err := f.rawStore(t).QueryRow(`SELECT count(*) FROM outbox`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A on the response screen of a GitHub thread, then d, ctrl+s: the reply draft is the
// user's (user:tui) and nothing is put in the outbox.
func TestAskAttackGitHubReplyDraftIsUsers(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	a := newFakeAsker("3 にしました。理由は境界です")
	opt := f.syncOptions()
	opt.Asker, opt.AskerName = a, "claude"
	r := start(t, opt)
	reviewedOnScreen(t, f, r)
	r.key("enter")
	r.waitFor("指摘 (GitHub)")
	r.waitFor("A 相談 (claude)")
	before := outboxCount(t, f)
	r.key("A")
	r.waitFor("ctrl+s 送る")
	r.typeText("どう返す？")
	r.key("ctrl+s")
	r.waitFor("d 返信の下書きにする")
	if texts := a.asked(); len(texts) != 1 || !strings.Contains(texts[0], "どう返す？") {
		t.Fatalf("asked %q", texts)
	}
	ths, err := f.tui.Query.Threads(context.Background(), me, f.change, app.ThreadFilter{State: "all", Origin: "github"})
	if err != nil || len(ths) != 2 || ths[0].ReplyDraft != nil || ths[1].ReplyDraft != nil {
		t.Fatalf("a draft before d: %d, %v", len(ths), err)
	}
	r.key("d")
	r.waitFor("GitHub に送る返信 (エージェントの答え入り")
	if got, _ := f.tui.Query.Threads(context.Background(), me, f.change, app.ThreadFilter{State: "all", Origin: "github"}); got[0].ReplyDraft != nil || got[1].ReplyDraft != nil {
		t.Fatal("written before saving")
	}
	r.key("ctrl+s")
	r.waitFor("返信の下書きを保存しました")
	r.waitUntil("the answer's screen closed", 5*time.Second, func(s string) bool { return !strings.Contains(s, "エージェントの答え (") })
	ths, err = f.tui.Query.Threads(context.Background(), me, f.change, app.ThreadFilter{State: "all", Origin: "github"})
	var d *readmodel.ReplyDraft
	for _, th := range ths {
		if th.ReplyDraft != nil {
			if d != nil {
				t.Fatal("two reply drafts")
			}
			d = th.ReplyDraft
		}
	}
	if err != nil || d == nil {
		t.Fatalf("no reply draft: %v", err)
	}
	if d.Body != "3 にしました。理由は境界です" || string(d.WrittenBy) != string(me) || d.AuthorKind != "user" || d.State != "draft" {
		t.Fatalf("draft = %+v", d)
	}
	if after := outboxCount(t, f); after != before {
		t.Fatalf("outbox %d -> %d: saving the draft put something to send", before, after)
	}
}

// d on a thread that cannot be replied to is refused, whatever the answer.
func TestAskAttackDraftRefusedWhenCannotReply(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000003", State: "open", Origin: string(review.OriginGitHub),
		GitHub: &readmodel.ThreadGitHub{CanReply: false}}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.aq = askState{phase: askAnswered, seq: 1, target: app.AskTarget{Change: "chg_x", Thread: th.ID}, answer: agentask.Answer{Text: "返せない"}}
	m.pushView(&askView{})
	press(m, "d")
	if m.input != nil || m.confirm != nil {
		t.Fatal("the reply's input opened on a thread that cannot be replied to")
	}
	if !m.isErr || !strings.Contains(m.status, review.ErrCannotReply.Error()) {
		t.Fatalf("status %q (err %v)", m.status, m.isErr)
	}
	if !onTop[*askView](m) {
		t.Error("the answer's screen went away")
	}
}

// d with an empty (or blank) answer, or a thread that is gone, opens nothing.
func TestAskAttackDraftEmptyAndGone(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000004", State: "open"}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.aq = askState{phase: askAnswered, seq: 1, target: app.AskTarget{Change: "chg_x", Thread: th.ID}, answer: agentask.Answer{Text: " \n\t "}}
	m.pushView(&askView{})
	press(m, "d")
	if m.input != nil || !strings.Contains(m.status, "答えが空") {
		t.Fatalf("input %v, status %q", m.input != nil, m.status)
	}
	m.aq.answer.Text = "x"
	m.aq.target.Thread = "thr_gone"
	press(m, "d")
	if m.input != nil || !strings.Contains(m.status, "もうありません") {
		t.Fatalf("input %v, status %q", m.input != nil, m.status)
	}
}

// esc on the draft's input (nothing changed) goes back to the answer; changed text asks
// first; a save that fails leaves the input (and the answer under it).
func TestAskAttackDraftInputEscAndFailedSave(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000005", State: "open"}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.aq = askState{phase: askAnswered, seq: 3, target: app.AskTarget{Change: "chg_x", Thread: th.ID}, answer: agentask.Answer{Text: "答え"}}
	m.pushView(&askView{})
	press(m, "d")
	if m.input == nil || m.input.kind != inReply || m.input.fromAsk != 3 || m.input.body() != "答え" {
		t.Fatalf("input = %+v", m.input)
	}
	press(m, "esc")
	if m.input != nil || !onTop[*askView](m) || m.aq.phase != askAnswered || m.aq.answer.Text != "答え" {
		t.Fatalf("after esc: input %v, screen %T, aq %+v", m.input != nil, m.top(), m.aq)
	}
	// Emptied, ctrl+s fails (the body is empty): the input stays, the answer too.
	press(m, "d")
	for range 10 {
		press(m, "backspace")
	}
	press(m, "ctrl+s")
	if m.input == nil || !m.isErr || !onTop[*askView](m) || m.aq.phase != askAnswered {
		t.Fatalf("after a failed save: input %v, err %v (%q), screen %T", m.input != nil, m.isErr, m.status, m.top())
	}
	// Changed text asks before leaving, and n keeps the input.
	press(m, "x", "esc")
	if m.input == nil || !m.input.asking {
		t.Fatal("changed text was left without asking")
	}
	press(m, "n")
	if m.input == nil {
		t.Fatal("n threw the input away")
	}
}

// A late answer of an older question is not the next question's answer (seq).
func TestAskAttackLateAnswerOfOlderQuestion(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.Now = time.Now
	m.aq = askState{phase: askWaiting, seq: 2, label: "L", question: "二つ目", started: time.Now()}
	m.pushView(&askView{})
	m.Update(askDoneMsg{seq: 1, answer: agentask.Answer{Text: "一つ目の答え"}})
	if m.aq.phase != askWaiting || m.aq.answer.Text != "" {
		t.Fatalf("an older answer was taken: %+v", m.aq)
	}
	m.Update(askDoneMsg{seq: 3, answer: agentask.Answer{Text: "未来"}})
	if m.aq.phase != askWaiting {
		t.Fatal("a newer seq was taken")
	}
	if _, cmd := m.Update(askTickMsg{seq: 1}); cmd != nil {
		t.Error("an older question's tick went on")
	}
	m.Update(askDoneMsg{seq: 2, answer: agentask.Answer{Text: "二つ目の答え"}})
	if m.aq.phase != askAnswered || m.aq.answer.Text != "二つ目の答え" {
		t.Fatalf("aq = %+v", m.aq)
	}
	// A second done message of the same question does not replace what is shown.
	m.Update(askDoneMsg{seq: 2, answer: agentask.Answer{Text: "重複"}})
	if m.aq.answer.Text != "二つ目の答え" {
		t.Fatalf("answer replaced: %q", m.aq.answer.Text)
	}
	// esc'd question: its answer after esc shows nothing and pushes no screen.
	m.closeAsk()
	depth := len(m.stack)
	m.Update(askDoneMsg{seq: 2, answer: agentask.Answer{Text: "esc のあと"}})
	if len(m.stack) != depth || m.aq.phase != 0 {
		t.Fatalf("an answer after closing: %+v, stack %v", m.aq, m.stack)
	}
}

// Whatever an Asker returns (not through termsafe), the screen has no control characters.
func TestAskAttackHostileAnswerNeverReachesScreen(t *testing.T) {
	t.Parallel()
	hostile := "ふつう\x1b[31m赤\x1b]52;c;aGk=\x07\x1b]0;title\x1b\\終\x9b2J‮逆⁦\U000E0041\x00\r端\xff\xfe不正"
	for name, text := range map[string]string{
		"mixed":     hostile,
		"in a list": "- " + hostile + "\n\n```\n" + hostile + "\n```\n\n[リンク](" + "https://x/\x1b]52;c;aGk=\x07" + ")",
		"table":     "|a|b|\n|-|-|\n|" + hostile + "|" + hostile + "|",
	} {
		t.Run(name, func(t *testing.T) {
			m := diffModel([]readmodel.DiffFile{sampleFile()})
			m.opt.Now = time.Now
			m.aq = askState{phase: askWaiting, seq: 1, label: "L", question: "Q", started: time.Now()}
			m.pushView(&askView{})
			m.Update(askDoneMsg{seq: 1, answer: agentask.Answer{Text: text, Took: time.Second}})
			if m.aq.phase != askAnswered {
				t.Fatal("not answered")
			}
			if !utf8.ValidString(m.aq.answer.Text) {
				t.Errorf("invalid UTF-8 kept: %q", m.aq.answer.Text)
			}
			assertScreenSafe(t, m.render())
		})
	}
}

// assertScreenSafe fails when the drawn screen holds anything but plain text and SGR
// (ESC [ ... m) sequences.
func assertScreenSafe(t *testing.T, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Error("the screen is not valid UTF-8")
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == 0x1b:
			// only SGR: ESC [ digits/; m
			j := i + 1
			if j >= len(rs) || rs[j] != '[' {
				t.Fatalf("ESC not CSI at %d: %q", i, string(rs[max(0, i-10):min(len(rs), i+20)]))
			}
			j++
			for j < len(rs) && (rs[j] == ';' || rs[j] == ':' || (rs[j] >= '0' && rs[j] <= '9')) {
				j++
			}
			if j >= len(rs) || rs[j] != 'm' {
				t.Fatalf("a non-SGR escape at %d: %q", i, string(rs[max(0, i-10):min(len(rs), i+20)]))
			}
			i = j
		case r == '\n':
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			t.Fatalf("control character %U in the screen", r)
		case r == 0x202e || r == 0x2066 || r == 0x2067 || r == 0x2068 || r == 0x202a || r == 0x202b || r == 0x202d || r == 0x2069 || r == 0x202c:
			t.Fatalf("direction control %U in the screen", r)
		case r >= 0xE0000 && r <= 0xE007F:
			t.Fatalf("tag character %U in the screen", r)
		}
	}
}

// An error that carries control characters (a failed Asker's message) is cleaned too.
func TestAskAttackHostileErrorNeverReachesScreen(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.Now = time.Now
	m.aq = askState{phase: askWaiting, seq: 1, label: "L", question: "Q", started: time.Now()}
	m.pushView(&askView{})
	m.Update(askDoneMsg{seq: 1, err: errors.New("失敗\x1b]52;c;aGk=\x07\x1b[2J‮終")})
	assertScreenSafe(t, m.render())
}

// A name for the agent with control characters is cleaned on the screens.
func TestAskAttackHostileAskerName(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.Asker = newFakeAsker("")
	m.opt.AskerName = "ev\x1b]52;c;aGk=\x07il‮" + strings.Repeat("x", 100)
	m.pop()
	assertScreenSafe(t, m.render())
	if n := m.askerName(); len(n) > 60 || strings.ContainsAny(n, "\x1b\x07") {
		t.Fatalf("name = %q", n)
	}
}

// A huge answer (an Asker that does not keep to MaxAnswer): drawing and scrolling stay
// quick, and the answer is not run into a reply beyond its limit.
func TestAskAttackHugeAnswer(t *testing.T) {
	th := readmodel.Thread{ID: "thr_000006", State: "open"}
	m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
	m.opt.Now = time.Now
	big := strings.Repeat("あいう えお、かきくけこ。\n", (agentask.MaxAnswer*2)/40)
	m.aq = askState{phase: askWaiting, seq: 1, target: app.AskTarget{Change: "chg_x", Thread: th.ID}, label: "L", question: "Q", started: time.Now()}
	m.pushView(&askView{})
	m.Update(askDoneMsg{seq: 1, answer: agentask.Answer{Text: big, Truncated: true}})
	// The bound is in the CPU time of the process, not on the clock (#149): beside the
	// parallel tests and other packages the clock runs on while the work waits for a core.
	// The test is serial (archtest's serialTests): every goroutine of the process counts.
	start, cpu0 := time.Now(), processCPU()
	press(m, "ctrl+d", "ctrl+d", "j", "k", "g")
	viewOf[*askView](m).off = 1 << 30 // (the end, where the notes are)
	out := m.render()
	if d := processCPU() - cpu0; d > 10*time.Second {
		t.Fatalf("drawing a huge answer took %v of CPU time (%v on the clock)", d, time.Since(start))
	}
	if !strings.Contains(out, "KiB で切りました") {
		t.Error("the truncation is not said")
	}
	press(m, "d")
	if m.input == nil {
		t.Fatalf("no input: %q", m.status)
	}
	if b := m.input.body(); len(b) > review.MaxCommentBytes || !utf8.ValidString(b) {
		t.Fatalf("reply body of %d bytes (valid %v)", len(b), utf8.ValidString(b))
	}
	if !strings.Contains(m.status, "途中で切って") {
		t.Errorf("status %q", m.status)
	}
}

// cutBytes never cuts a character, whatever the limit.
func TestAskAttackCutBytes(t *testing.T) {
	t.Parallel()
	s := "aあ😀b" + strings.Repeat("ん", 5)
	for n := 0; n <= len(s)+2; n++ {
		got, cut := cutBytes(s, n)
		if !utf8.ValidString(got) || len(got) > n || !strings.HasPrefix(s, got) {
			t.Fatalf("n=%d: %q", n, got)
		}
		if cut != (len(s) > n) {
			t.Fatalf("n=%d: cut=%v", n, cut)
		}
		if cut && n-len(got) > 3 {
			t.Fatalf("n=%d: cut too much: %q", n, got)
		}
	}
}

// The range picked on one head is built on that head: when the head moves while the
// question is being written, the answer is "pick again" and the agent is not asked.
func TestAskAttackHeadMovesWhileWriting(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	a := newFakeAsker("答えてはいけない")
	opt := f.options()
	opt.Asker = a
	r := start(t, opt)
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("M a.go  +2 -2")
	r.key("d")
	r.waitFor("+ three")
	r.key("j", "j", "j", "j", "j")
	r.key("A")
	r.waitFor("ctrl+s 送る")
	r.typeText("この行は？")
	// The branch moves while the question is typed (another process pushed).
	f.repo.Write("a.go", "1\n2\nthree\nfour\n5\n6\n")
	f.repo.Commit("more")
	if _, err := f.tui.Review.AddComment(context.Background(), me, app.CommentInput{Change: f.change, Body: "全体"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.HandOff(context.Background(), me, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(context.Background(), agent, f.change, "更新しました"); err != nil {
		t.Fatal(err)
	}
	r.key("ctrl+s")
	r.waitFor("選び直してください")
	if texts := a.asked(); len(texts) != 0 {
		t.Fatalf("the agent was asked with a moved head: %q", texts)
	}
}

// Without [agent] (or with the reason it could not be made), A says why on every screen
// it works on, and opens nothing.
func TestAskAttackNoAgentOnEveryScreen(t *testing.T) {
	t.Parallel()
	th := readmodel.Thread{ID: "thr_000007", State: "open", Anchor: &readmodel.Anchor{Path: "a.go", Side: "RIGHT", Line: 3}}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"none":   {nil, "[agent] がありません"},
		"broken": {errors.New("[agent] command: 空です"), "[agent] command: 空です"},
	} {
		for _, scr := range []string{"overview", "thread", "response"} {
			m := diffModel([]readmodel.DiffFile{sampleFile()}, th)
			m.opt.AskerErr = tc.err
			m.pop() // the overview
			switch scr {
			case "thread":
				m.pushView(&threadView{thread: th.ID})
			case "response":
				m.pushView(&responseView{thread: th.ID})
			}
			m.Update(keyMsg("A"))
			if m.input != nil || onTop[*askView](m) || !strings.Contains(m.status, tc.want) || !m.isErr {
				t.Errorf("%s/%s: input %v, screen %T, status %q (err %v)", name, scr, m.input != nil, m.top(), m.status, m.isErr)
			}
		}
	}
}

// A while the stopped question has not returned is refused with the reason; the input
// that was open stays when ctrl+s is refused.
func TestAskAttackStillStoppingKeepsInput(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.opt.Asker = newFakeAsker("")
	m.pop()
	m.asks = &askRuns{cancels: map[int]context.CancelFunc{}}
	m.asks.running.Add(1)
	press(m, "A")
	if m.input != nil || !strings.Contains(m.status, askStillStopping) {
		t.Fatalf("input %v, status %q", m.input != nil, m.status)
	}
	// opened before, then the question started and was stopped: ctrl+s keeps the text.
	m.asks.running.Add(-1)
	press(m, "A")
	if m.input == nil {
		t.Fatalf("no input: %q", m.status)
	}
	m.asks.running.Add(1)
	press(m, "x", "ctrl+s")
	if m.input == nil || onTop[*askView](m) || !strings.Contains(m.status, askStillStopping) {
		t.Fatalf("input %v, screen %T, status %q", m.input != nil, m.top(), m.status)
	}
	// an empty / control-only question keeps the input as well
	m.asks.running.Add(-1)
	m.input.ta.SetValue("\x01\x02")
	press(m, "ctrl+s")
	if m.input == nil || !m.isErr {
		t.Fatalf("an empty question started: input %v, status %q", m.input != nil, m.status)
	}
}

// returningAsker returns (its Ask has finished) only after delay once its context is done.
type returningAsker struct {
	delay    time.Duration
	started  chan struct{}
	returned atomic.Bool
}

func (a *returningAsker) Ask(ctx context.Context, _ string) (agentask.Answer, error) {
	a.started <- struct{}{}
	<-ctx.Done()
	time.Sleep(a.delay)
	a.returned.Store(true)
	return agentask.Answer{}, ctx.Err()
}

// askInCross goes into the repository from the cross view and starts a question that
// does not end by itself.
func askInCross(t *testing.T, a *returningAsker) (*CrossModel, *Model) {
	t.Helper()
	cf := newCrossFolder(t)
	opt := cf.options()
	enter := opt.Enter
	opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		o, closer, err := enter(ctx, name, migrate, from)
		o.Asker = a
		return o, closer, err
	}
	cf.register(t, "repo", "web")
	c := newCrossAll(context.Background(), opt)
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not go in:\n%s", crossScreen(c))
	}
	crossPress(c, "enter")
	crossPress(c, "A")
	if c.inner.input == nil {
		t.Fatalf("no question input:\n%s", crossScreen(c))
	}
	c.inner.input.ta.SetValue("聞く")
	_, cmd := c.Update(keyMsg("ctrl+s"))
	go func() { // (the waiting command of the question: do not wait for it)
		if cmd != nil {
			cmd()
		}
	}()
	select {
	case <-a.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the agent was not asked")
	}
	return c, c.inner
}

// Going back to the cross view stops the question being asked, and waits for it to return
// (before the repository's store is closed).
func TestAskAttackCrossLeaveStopsAsk(t *testing.T) {
	t.Parallel() // (pump waits for a command slower than pumpQuick: going into the repository)
	a := &returningAsker{delay: 300 * time.Millisecond, started: make(chan struct{}, 4)}
	c, inner := askInCross(t, a)
	if !inner.askRunning() {
		t.Fatal("not running")
	}
	c.leave()
	if !a.returned.Load() {
		t.Fatal("leave did not wait for the question to stop")
	}
	if inner.askRunning() {
		t.Error("still counted as running")
	}
}

// Closing the cross view while a repository's question is being asked does the same.
func TestAskAttackCrossCloseStopsAsk(t *testing.T) {
	t.Parallel() // (as TestAskAttackCrossLeaveStopsAsk)
	a := &returningAsker{delay: 300 * time.Millisecond, started: make(chan struct{}, 4)}
	c, _ := askInCross(t, a)
	c.Close()
	if !a.returned.Load() {
		t.Fatal("Close did not wait for the question to stop")
	}
}

// stopAsks gives up waiting after wait (an Asker that does not return), and stops
// several questions at once.
func TestAskAttackStopAsksTimeoutAndMany(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.asks = &askRuns{cancels: map[int]context.CancelFunc{}}
	var stopped atomic.Int32
	release := make(chan struct{})
	for i := 1; i <= 3; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		m.asks.cancels[i] = cancel
		m.asks.wg.Add(1)
		m.asks.running.Add(1)
		go func() {
			defer m.asks.wg.Done()
			defer m.asks.running.Add(-1)
			<-ctx.Done()
			stopped.Add(1)
			<-release
		}()
	}
	begin := time.Now()
	m.stopAsks(200 * time.Millisecond)
	if d := time.Since(begin); d < 150*time.Millisecond || d > 3*time.Second {
		t.Fatalf("stopAsks took %v", d)
	}
	deadline := time.Now().Add(2 * time.Second)
	for stopped.Load() != 3 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if stopped.Load() != 3 {
		t.Fatalf("stopped %d of 3", stopped.Load())
	}
	close(release)
	m.stopAsks(5 * time.Second)
	if m.askRunning() {
		t.Fatal("still running")
	}
	// nothing asked: returns at once
	empty := diffModel([]readmodel.DiffFile{sampleFile()})
	empty.stopAsks(time.Hour)
}
