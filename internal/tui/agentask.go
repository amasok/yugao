// Written from asagao's internal/tui/ask.go.

package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/agentask"
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// Asking the agent of [agent] about a change, a range of its diff or a thread (Issue #35,
// openspec/changes/archive/2026-12-06-ask-agent design.md 6 章): A opens the question's input for what the
// cursor is on (fixed then: the change, the thread, the lines and the head they were
// picked on); ctrl+s asks, and a screen (scrAsk) waits for the answer (esc stops the
// agent) and then shows it. The answer is only shown: d opens the reply's input with it,
// which the user reads and saves (or not), never put anywhere without the user.

// errNoAgent is said when there is no [agent].
var errNoAgent = errors.New("[agent] がありません。docs/agents.md を見てください")

// askStillStopping is said when A is pressed before the question stopped has returned.
const askStillStopping = "前の質問を止めています。少し待ってから聞き直してください"

// askStopWait is how long the TUI waits, once it ends, for the questions being asked to
// stop (their processes stopped, the shared folder's question removed).
const askStopWait = 5 * time.Second

type askPhase int

const (
	askWaiting askPhase = iota + 1
	askAnswered
)

// askState is the question asked, shown by its screen (askView). seq tells one question
// from the next: what comes back for another one is dropped.
type askState struct {
	phase    askPhase
	seq      int
	target   app.AskTarget // fixed when the input was opened
	label    string        // what is asked about, as the screens say it
	question string
	started  time.Time
	cancel   context.CancelFunc
	answer   agentask.Answer
	err      error
}

// askRuns are the questions being asked: their stops, and a wait for them all to return.
type askRuns struct {
	wg      sync.WaitGroup
	mu      sync.Mutex
	cancels map[int]context.CancelFunc // by seq, until its askDoneMsg comes
	running atomic.Int32               // questions not yet returned (one at a time)
}

type (
	// askDoneMsg is the answer (or the failure) of question seq.
	askDoneMsg struct {
		seq    int
		answer agentask.Answer
		err    error
	}
	// askTickMsg redraws the waiting screen of question seq (its seconds).
	askTickMsg struct{ seq int }
)

// asker is the agent of [agent], or why there is none.
func (m *Model) asker() (agentask.Asker, error) {
	if m.opt.Asker != nil {
		return m.opt.Asker, nil
	}
	if m.opt.AskerErr != nil {
		return nil, m.opt.AskerErr
	}
	return nil, errNoAgent
}

// askerName is what the screens call the agent.
func (m *Model) askerName() string {
	if s := strings.TrimSpace(termsafe.Visible(m.opt.AskerName)); s != "" {
		if len(s) > 40 {
			s = cut(s, 40)
		}
		return s
	}
	return "エージェント"
}

// askKey is the A of the keys' line.
func (m *Model) askKey() string { return "A 相談 (" + m.askerName() + ")" }

// withAsk is keys with A put before "q 戻る" (or at their end).
func (m *Model) withAsk(keys string) string {
	if i := strings.LastIndex(keys, "  q 戻る"); i >= 0 {
		return keys[:i] + "  " + m.askKey() + keys[i:]
	}
	return keys + "  " + m.askKey()
}

// askRunning reports whether a question stopped (or being asked) has not returned yet.
func (m *Model) askRunning() bool { return m.asks != nil && m.asks.running.Load() > 0 }

// openAsk opens the question's input about target (called label on the screens).
func (m *Model) openAsk(target app.AskTarget, label string) tea.Cmd {
	if _, err := m.asker(); err != nil {
		m.setErr(err)
		return nil
	}
	if m.askRunning() {
		m.setStatus(askStillStopping)
		return nil
	}
	return m.openInput(inputState{kind: inAsk, ask: target, title: label,
		header: "エージェントに聞く (" + m.askerName() + "。答えは画面に出すだけです)"})
}

// askChange opens the question about the open change.
func (m *Model) askChange() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	return m.openAsk(app.AskTarget{Change: m.ov.ID}, "変更全体 ("+m.ov.Head+" → "+m.ov.Base+")")
}

// askThread opens the question about thread id of the open change.
func (m *Model) askThread(id string) tea.Cmd {
	th := m.findThread(id)
	if m.ov == nil || th == nil {
		m.setStatus("このスレッドはもうありません")
		return nil
	}
	return m.openAsk(app.AskTarget{Change: m.ov.ID, Thread: id}, "スレッド "+short(id)+" ("+where(*th)+")")
}

// askFromDiff opens the question about what the diff's cursor is on: the thread whose fix
// commits are shown, the thread of the row, or the lines (askTarget).
func (m *Model) askFromDiff() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	if m.dview.rng.mode == app.RangeThread {
		return m.askThread(m.dview.rng.thread)
	}
	if m.shown() != nil {
		m.dview.build(m)
	}
	d := m.dview
	if d.cursor < len(d.rows) && d.rows[d.cursor].kind == rowThread {
		return m.askThread(d.rows[d.cursor].thread)
	}
	target, label, bad := m.askTarget()
	if bad != "" {
		m.setStatus(bad)
		return nil
	}
	m.dview.anchor = -1
	return m.openAsk(target, label)
}

// askTarget is the lines of the diff A asks about: the line under the cursor, or the range
// V started (picked as c picks them, pickLines), on the head the diff shows.
func (m *Model) askTarget() (target app.AskTarget, label, bad string) {
	sd := m.shown()
	if sd == nil || sd.HeadOID != m.ov.HeadOID || (m.inRange() && (m.diff == nil || m.diff.HeadOID != m.ov.HeadOID)) {
		return app.AskTarget{}, "", "差分を読み直しています。少し待ってから、もう一度押してください"
	}
	d := m.dview
	f := m.diffFile()
	if f == nil || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return app.AskTarget{}, "", "差分の行かスレッドの上で A を押してください (変更全体は概要で A)"
	}
	if f.PathAltered {
		return app.AskTarget{}, "", "このファイル名の行については聞けません"
	}
	side, start, line := m.pickLines()
	if line == 0 {
		return app.AskTarget{}, "", "選んだ行が差分にありません"
	}
	mode := app.RangeAll
	if m.dview.rng.mode == app.RangeSinceReview {
		mode = app.RangeSinceReview
	}
	r := &app.AskRange{Path: f.Path, Side: side, Line: line, HeadOID: sd.HeadOID, Mode: mode}
	where := itoa(line) + " 行"
	if start != line {
		r.StartLine = start
		where = itoa(start) + "〜" + itoa(line) + " 行"
	}
	return app.AskTarget{Change: m.ov.ID, Range: r}, f.Path + " の " + where + " (" + side + ")", ""
}

// startAsk asks question about target (label) and opens the waiting screen. It reports
// false (and why, on the status line) when it cannot: the input then stays open.
func (m *Model) startAsk(target app.AskTarget, label, question string) (tea.Cmd, bool) {
	q, err := app.AskQuestion(question)
	if err != nil {
		m.setErr(err)
		return nil, false
	}
	a, err := m.asker()
	if err != nil {
		m.setErr(err)
		return nil, false
	}
	if m.askRunning() {
		m.setStatus(askStillStopping)
		return nil, false
	}
	m.stopAsk()
	if m.cur() == scrAsk {
		m.pop()
	}
	m.aq = askState{phase: askWaiting, seq: m.aq.seq + 1, target: target, label: label, question: q, started: m.opt.Now()}
	m.pushView(&askView{})
	return tea.Batch(m.runAsk(a), m.askTick(m.aq.seq)), true
}

// runAsk asks the question of m.aq in its own goroutine (so that the TUI's end can wait
// for it even when the program is gone): the text is put together from the material fixed
// when the input opened, and the agent is asked.
func (m *Model) runAsk(asker agentask.Asker) tea.Cmd {
	s := &m.aq
	ctx, cancel := context.WithCancel(m.ctx)
	s.cancel = cancel
	if m.asks == nil {
		m.asks = &askRuns{cancels: map[int]context.CancelFunc{}}
	}
	runs := m.asks
	runs.mu.Lock()
	runs.cancels[s.seq] = cancel
	runs.mu.Unlock()
	seq, target, question, q, lang := s.seq, s.target, s.question, m.opt.Query, m.lang
	out := make(chan askDoneMsg, 1)
	runs.wg.Add(1)
	runs.running.Add(1)
	go func() {
		defer runs.wg.Done()
		defer runs.running.Add(-1)
		defer cancel()
		text, err := q.AskText(ctx, me, app.AskInput{Target: target, Question: question, Lang: lang})
		if err != nil {
			out <- askDoneMsg{seq: seq, err: err}
			return
		}
		ans, err := asker.Ask(ctx, text)
		out <- askDoneMsg{seq: seq, answer: ans, err: err}
	}()
	return func() tea.Msg { return <-out }
}

func (m *Model) askTick(seq int) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return askTickMsg{seq: seq} })
}

// stopAsk stops the question being asked, if any (it returns in its own time).
func (m *Model) stopAsk() {
	if m.aq.cancel != nil {
		m.aq.cancel()
		m.aq.cancel = nil
	}
}

// stopAsks stops every question being asked and waits, at most wait, for them to return.
func (m *Model) stopAsks(wait time.Duration) {
	runs := m.asks
	if runs == nil {
		return
	}
	runs.mu.Lock()
	for _, c := range runs.cancels {
		c()
	}
	runs.mu.Unlock()
	done := make(chan struct{})
	go func() {
		runs.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(wait):
	}
}

// gotAsk handles the question's messages.
func (m *Model) gotAsk(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case askTickMsg:
		if msg.seq != m.aq.seq || m.aq.phase != askWaiting {
			return nil
		}
		return m.askTick(msg.seq)
	case askDoneMsg:
		if m.asks != nil {
			m.asks.mu.Lock()
			delete(m.asks.cancels, msg.seq) // (it has returned)
			m.asks.mu.Unlock()
		}
		if msg.seq != m.aq.seq || m.aq.phase != askWaiting {
			return nil // stopped (esc), or an older question
		}
		// Cleaned again here (agentask cleans it already): whatever an Asker returns, the
		// screen never carries the terminal's control characters.
		msg.answer.Text = termsafe.String(strings.ToValidUTF8(msg.answer.Text, "�"))
		m.aq.cancel = nil
		m.aq.phase, m.aq.answer, m.aq.err = askAnswered, msg.answer, msg.err
		if v := viewOf[*askView](m); v != nil {
			v.off = 0
		}
	}
	return nil
}

// closeAsk closes the question's screen and forgets the answer.
func (m *Model) closeAsk() {
	m.stopAsk()
	if m.cur() == scrAsk {
		m.pop()
	}
	m.aq = askState{seq: m.aq.seq}
}

// askView is the question's screen (a screenView and an mdView, view.go): the question
// asked (m.aq) while waiting, then its answer. off is the answer's scroll. It takes every
// key before the Model (? and ctrl+r included: Model.key), so that nothing but esc works
// while waiting.
type askView struct {
	off int
}

func (*askView) id() screen { return scrAsk }

func (*askView) title(m *Model) string {
	name := m.askerName()
	switch {
	case m.aq.phase != askAnswered:
		return "エージェントに相談中 (" + name + ")"
	case m.aq.err != nil:
		return "エージェントに聞けませんでした (" + name + ")"
	}
	return "エージェントの答え (" + name + ", " + askDuration(m.aq.answer.Took) + ")"
}

func (*askView) keys(m *Model) string {
	switch {
	case m.aq.phase != askAnswered:
		return "esc やめる"
	case m.canDraft():
		return "j/k 動く  d 返信の下書きにする  a もう一度聞く  esc 閉じる"
	}
	return "j/k 動く  a もう一度聞く  esc 閉じる"
}

func (*askView) help(*Model) []string {
	return []string{" 相談の答え j/k・ctrl+d/ctrl+u・ctrl+f/ctrl+b 動く  d 返信の下書きにする (スレッドについて聞いたとき)  a もう一度聞く  esc 閉じる (待っているあいだは esc でやめる)"}
}

// showsMD: the answer is Markdown (not the waiting, nor a failure).
func (*askView) showsMD(m *Model) bool { return m.aq.phase == askAnswered && m.aq.err == nil }

func (v *askView) key(m *Model, s string) tea.Cmd {
	if m.aq.phase != askAnswered {
		if s == "esc" || m.aq.phase == 0 {
			m.closeAsk()
			m.setStatus("エージェントへの相談をやめました")
		}
		return nil // (nothing else works while waiting)
	}
	switch s {
	case "?":
		m.help = true
	case "esc", "q":
		m.closeAsk()
	case "j", "down":
		v.off++
	case "k", "up":
		v.off = max(0, v.off-1)
	case "g", "home":
		v.off = 0
	case "ctrl+d", "pgdown":
		v.off += 10
	case "ctrl+u", "pgup":
		v.off = max(0, v.off-10)
	case "ctrl+f":
		v.off += m.room(v.keys(m))
	case "ctrl+b":
		v.off = max(0, v.off-m.room(v.keys(m)))
	case "d":
		return m.draftAnswer()
	case "a":
		target, label := m.aq.target, m.aq.label
		m.closeAsk()
		return m.openAsk(target, label)
	}
	return nil
}

// threadAnswered reports whether the answer on show is one about a thread, not a failure.
func (m *Model) threadAnswered() bool {
	return m.aq.phase == askAnswered && m.aq.err == nil && m.aq.target.Thread != ""
}

// canDraft reports whether d works on the answer: one about a thread, not a failure.
func (m *Model) canDraft() bool {
	if !m.threadAnswered() {
		return false
	}
	// (a GitHub thread that cannot be replied to has no d on the keys' line; pressed, it
	// says why)
	th := m.findThread(m.aq.target.Thread)
	return th == nil || !th.IsGitHub() || th.GitHub == nil || th.GitHub.CanReply
}

// draftAnswer opens the input of a reply to the thread asked about, with the answer in it
// (design.md 6 章「下書きにする」): a GitHub thread's reply (sent only once approved), or a
// local thread's reply. Nothing is written until the user saves it.
func (m *Model) draftAnswer() tea.Cmd {
	if !m.threadAnswered() {
		return nil
	}
	id := m.aq.target.Thread
	th := m.findThread(id)
	if th == nil {
		m.setStatus("このスレッドはもうありません")
		return nil
	}
	text := m.aq.answer.Text
	if strings.TrimSpace(text) == "" {
		m.setStatus("答えが空なので、下書きにできません")
		return nil
	}
	gh := th.IsGitHub()
	if gh && th.GitHub != nil && !th.GitHub.CanReply {
		m.setErr(review.ErrCannotReply)
		return nil
	}
	limit := review.MaxCommentBytes
	if gh {
		limit = review.MaxReplyBytes
	}
	text, cutShort := cutBytes(text, limit)
	seq := m.aq.seq
	open := func() tea.Cmd {
		in := inputState{kind: inReply, thread: id, title: "返信 (" + short(id) + ")", initial: text, fromAsk: seq,
			header: "エージェントの答えを入れた返信 (ローカル。直してから保存してください)"}
		if gh {
			in.kind, in.title = inGHReply, "返信の下書き ("+short(id)+")"
			in.header = "GitHub に送る返信 (エージェントの答え入り。承認するまで送りません)"
		}
		cmd := m.openInput(in)
		if cutShort {
			m.setStatus("答えを途中で切って入れました")
		}
		return cmd
	}
	if gh && th.ReplyDraft != nil {
		m.ask("今の返信の下書きを、答えで置き換えます (y/N)", open)
		return nil
	}
	return open()
}

// askDrafted closes the answer of question seq once its reply to thread id was saved, and
// shows the thread.
func (m *Model) askDrafted(seq int, id string) tea.Cmd {
	if m.cur() != scrAsk || m.aq.seq != seq {
		return nil
	}
	m.closeAsk()
	switch v := m.top().(type) {
	case *threadView:
		if v.thread == id {
			return nil
		}
	case *responseView:
		if v.thread == id {
			return nil
		}
	}
	return m.openThread(id)
}

// cutBytes is s within n bytes, not cutting a character, and whether it was cut.
func cutBytes(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// askSpinner are the waiting screen's frames, one a second.
var askSpinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (v *askView) lines(m *Model, w, room int) []string {
	if m.aq.phase != askAnswered {
		secs := max(int(m.opt.Now().Sub(m.aq.started)/time.Second), 0)
		wait := " " + askSpinner[secs%len(askSpinner)] + " 待っています… " + itoa(secs) + " 秒"
		if t := m.opt.AskerTimeout; t > 0 {
			wait += " (上限 " + askDuration(t) + ")"
		}
		body := wrap(m.aq.label, " ", w)
		body = append(body, wrap("「"+m.aq.question+"」", " ", w)...)
		return append(body, "", wait)
	}
	var body []string
	body = append(body, wrap("Q: "+m.aq.question, " ", w)...)
	body = append(body, wrap("対象: "+m.aq.label, " ", w)...)
	body = append(body, rule("", w))
	if m.aq.err != nil {
		for _, l := range wrap(termsafe.String(m.aq.err.Error()), " ", w) {
			body = append(body, stErr.Render(l))
		}
	} else {
		body = append(body, m.mdLines(m.aq.answer.Text, " ", w-1, false)...)
		if m.aq.answer.Truncated {
			body = append(body, stWarn.Render(" ※ 答えが大きいので "+itoa(agentask.MaxAnswer>>10)+" KiB で切りました"))
		}
		body = append(body, stDim.Render(" ※ エージェントの答えです。中身を確かめてから使ってください"))
	}
	return scrolled(body, &v.off, room)
}

// askDuration is d as the screens say it ("18 秒", "5 分", "1 分 30 秒").
func askDuration(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return itoa(s) + " 秒"
	case s%60 == 0:
		return itoa(s/60) + " 分"
	}
	return itoa(s/60) + " 分 " + itoa(s%60) + " 秒"
}
