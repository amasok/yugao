package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The question on the screen of asking the agent (openspec/changes/archive/2026-12-26-send-all design-entry.md
// 6 章): @ opens the same screen everywhere, on what the cursor is on (askSpot), and "i 質問
// する" at its top says what is written to the agent there, as i does without the screen:
// the same confirmations, the same refusals, the same use cases. GitHub gets nothing.

// askQuestion is the kind of the question on the screen. It is no kind of request: it is
// said (question.send), never queued.
const askQuestion review.RequestKind = "question"

var (
	tAskQuestion     = i18n.New("i 質問する", "i ask a question")
	tAskAnswerThread = i18n.New("答えはこのスレッドに出ます", "the answer shows on this thread")
	tAskAnswerLine   = i18n.New("答えはこの行のスレッドに出ます", "the answer shows on a thread of this line")
	tAskAnswerAgent  = i18n.New("答えは agent のタブ (5) に出ます", "the answer shows on the agent's tab (5)")
	tAskTarget       = i18n.New("対象", "on")
	tAskOnThread     = i18n.New("%s のスレッド", "the thread on %s")
	tAskOnThreadSaid = i18n.New("%s のスレッド ・ %s「%s」", "the thread on %s · %s: %s")
	tAskOnLine       = i18n.New("%s の行", "line %s")
	tAskOnOwnLine    = i18n.New("%s の行 (変更全体の会話)", "line %s (the whole change's talk)")
	tAskOnWhole      = i18n.New("変更全体の会話", "the whole change's talk")
	tAskOnGone       = i18n.New("なくなったスレッド", "a thread that is gone")
	tAskAbout        = i18n.New("聞くこと", "the question")
	tAskNothingSent  = i18n.New("GitHub には送りません。", "Nothing is sent to GitHub.")
	tAskQuestionKeys = i18n.New("%s 聞く  tab 何を頼むかを変える  esc やめる", "%s ask  tab change what to ask  esc cancel")
	tListAskOpen     = i18n.New("変更を開いてから (enter)、@ で頼みます", "open the change first (enter), then ask with @")
	tAskThreadGone   = i18n.New("対象のスレッドがなくなったので、送っていません (文は残しています)", "not sent: the thread is gone (what you wrote is kept)")
	tAskLineMoved    = i18n.New("差分が変わって行が動いたかもしれないので、送っていません (文は残しています)", "not sent: the diff changed and the line may have moved (what you wrote is kept)")
)

// askSpot is what the cursor was on when the screen of asking was opened: a thread, lines of
// the diff, or (the zero value) the change as a whole.
type askSpot struct {
	thread string
	// line are the lines asked on (Path "": none), at the head they were read at. own: on
	// one's own change, where the question goes in the change's talk with its line; on
	// another person's pull request it starts a question only thread.
	line app.CommentInput
	own  bool
	// refuse is why no question can be asked there ("": it can).
	refuse string
}

// on reports whether the cursor was on a thread or a line a question can be asked on.
func (s askSpot) on() bool { return s.refuse == "" && (s.thread != "" || s.line.Path != "") }

// spotOn is the spot of th (nil: the change as a whole).
func spotOn(th *readmodel.Thread) askSpot {
	if th == nil {
		return askSpot{}
	}
	return askSpot{thread: th.ID}
}

// spotInDiff is what the diff's cursor is on: a thread, a line, or neither (the change as a
// whole), as i takes them. A range begun ends, as when i takes it.
func (m *Model) spotInDiff() askSpot {
	d := m.dview
	if m.ov == nil || m.shown() == nil {
		return askSpot{}
	}
	d.build(m)
	if d.cursor < 0 || d.cursor >= len(d.rows) || d.rng.mode == app.RangeThread {
		return askSpot{}
	}
	switch r := d.rows[d.cursor]; {
	case r.inThread() && d.anchor < 0:
		return spotOn(m.findThread(r.thread))
	case r.kind != rowLine:
		return askSpot{}
	}
	if m.asksOnLines() {
		in, th, bad := m.questionLine()
		if bad != "" {
			return askSpot{refuse: bad}
		}
		d.anchor = -1
		if th != nil {
			return spotOn(th)
		}
		return askSpot{line: in}
	}
	path, line, left := m.sayLine()
	switch {
	case left && d.addedBetween():
		return askSpot{refuse: tSideBetween.In(m.lang)}
	case left:
		m.setStatus(tConvLeftSide.In(m.lang))
		return askSpot{}
	case path == "":
		return askSpot{}
	}
	head := m.shown().HeadOID
	if head != m.ov.HeadOID {
		return askSpot{refuse: tPrevWait.In(m.lang)}
	}
	d.anchor = -1
	return askSpot{own: true, line: app.CommentInput{Change: m.ov.ID, Path: path, Side: "RIGHT", StartLine: line, Line: line, HeadOID: head}}
}

// question is what is written to the agent: a word said in a talk, or (on.Path) the first
// word of a question only thread.
type question struct {
	say app.SayInput
	on  app.CommentInput
}

// send says q as the user's, body on lane; made is the thread it started ("": none).
func (q question) send(ctx context.Context, rv Threads, body string, lane review.Lane) (made string, err error) {
	if q.on.Path != "" {
		q.on.Body, q.on.Lane = body, lane
		th, _, err := rv.StartThread(ctx, me, q.on)
		return string(th.ID), err
	}
	q.say.Body, q.say.Lane = body, lane
	_, err = rv.Say(ctx, me, q.say)
	return "", err
}

// askSaidMsg is the end of a question asked on the screen v; made is the thread it started.
type askSaidMsg struct {
	v    *askView
	made string
	err  error
}

// spotLine is what the question is asked on, the screen's second line while it is picked.
func (v *askView) spotLine(m *Model) string {
	l, s := m.lang, v.spot
	where := tAskOnWhole.In(l)
	switch {
	case s.thread != "":
		th := m.findThread(s.thread)
		if th == nil {
			where = tAskOnGone.In(l)
			break
		}
		place := threadPlace(m, *th)
		where = tAskOnThread.F(l, place)
		who, said := "", ""
		if len(th.Comments) > 0 {
			who, said = cardWriter(l, th.Comments[0]), oneLine(th.Comments[0].Body)
		} else if f := firstSay(*th); f != nil {
			who, said = sayWriter(l, *f), oneLine(f.Body)
		}
		if who != "" {
			where = tAskOnThreadSaid.F(l, place, who, said)
		}
	case s.line.Path != "":
		place := oneLine(linesPlace(s.line))
		where = tAskOnLine.F(l, place)
		if s.own {
			where = tAskOnOwnLine.F(l, place)
		}
	}
	return tAskTarget.In(l) + "  " + where
}

// answerWhere is where the answer to the question shows, or why it cannot be asked.
func (s askSpot) answerWhere(l i18n.Lang) string {
	switch {
	case s.refuse != "":
		return s.refuse
	case s.thread != "":
		return tAskAnswerThread.In(l)
	case s.line.Path != "" && !s.own:
		return tAskAnswerLine.In(l)
	}
	return tAskAnswerAgent.In(l)
}

// submitQuestion says the question where the screen was opened, after the confirmation i
// asks there. Its thread gone, or its line of another diff by now, it is not sent and the
// text stays.
func (v *askView) submitQuestion(m *Model) tea.Cmd {
	body := v.ta.Value()
	if err := review.ValidateCommentBody(body); err != nil {
		m.setErr(err)
		return nil
	}
	s := v.spot
	switch {
	case s.refuse != "":
		m.setStatus(s.refuse)
		return nil
	case s.thread != "":
		th := m.findThread(s.thread)
		if th == nil {
			m.setStatus(tAskThreadGone.In(m.lang))
			return nil
		}
		return m.sayAfterYes(*th, func(show bool) tea.Cmd {
			if m.findThread(s.thread) == nil { // (gone while the y/N was on show)
				m.setStatus(tAskThreadGone.In(m.lang))
				return nil
			}
			return v.say(m, question{say: app.SayInput{Change: v.change, Thread: s.thread, Show: show}}, body)
		})
	case s.line.Path != "" && s.line.HeadOID != m.ov.HeadOID:
		m.setStatus(tAskLineMoved.In(m.lang))
		return nil
	case s.line.Path != "" && !s.own:
		return v.say(m, question{on: s.line}, body)
	case s.line.Path != "":
		return v.say(m, question{say: app.SayInput{Change: v.change, Path: s.line.Path, Line: s.line.Line}}, body)
	}
	return v.say(m, question{say: app.SayInput{Change: v.change}}, body)
}

func (v *askView) say(m *Model, q question, body string) tea.Cmd {
	if v.busy {
		return nil
	}
	v.busy = true
	m.setStatus(tAskSending.In(m.lang))
	rv, ctx, lane := m.opt.Review, m.ctx, m.opt.Lane
	return m.track(func() tea.Msg {
		made, err := q.send(ctx, rv, body, lane)
		return askSaidMsg{v: v, made: made, err: err}
	})
}

// apply ends a question: the screen closes when it was said, and stays with its text
// when it was refused.
func (msg askSaidMsg) apply(m *Model) tea.Cmd {
	msg.v.busy = false
	if msg.err != nil {
		m.setErr(msg.err)
		return nil
	}
	m.drop(msg.v)
	m.setStatus(tConvSaid.In(m.lang))
	if msg.made != "" && m.changeID == msg.v.change {
		m.dview.made = msg.made // (as i: the cursor goes on its heading once it is read)
	}
	return m.reload()
}

// rowsOfKinds are the lines of what to ask, w cells wide: the question first, then the
// requests the change takes, the notes in a column.
func (v *askView) rowsOfKinds(m *Model, w int) []string {
	l := m.lang
	type kindRow struct {
		kind       review.RequestKind
		name, note string
		dim        bool
	}
	rows := []kindRow{{askQuestion, tAskQuestion.In(l), v.spot.answerWhere(l), v.spot.refuse != ""}}
	switch {
	case askNoPR(m.ov):
		n := len(v.picked())
		rows = append(rows, kindRow{review.RequestReview, tAskLocalReview.In(l), tAskLocalReviewNote.In(l), false},
			kindRow{review.RequestFix, tAskLocalFix.In(l), tAskLocalFixNote.N(l, n, n), len(v.ths) == 0})
	case isTheirs(m.ov.BoardItem):
		rows = append(rows, kindRow{review.RequestReview, tAskReview.In(l), tAskReviewNote.In(l), false})
	default:
		u, n := m.askCounts()
		rows = append(rows, kindRow{review.RequestReply, tAskReply.In(l), tAskReplyCount.F(l, u, n), false},
			kindRow{review.RequestFix, tAskFix.In(l), tAskFixNote.In(l), false})
	}
	rows = append(rows, kindRow{review.RequestAsk, tAskOne.In(l), tAskOneNote.In(l), false})
	col := 0
	for _, r := range rows {
		col = max(col, cellWidth(r.name)+3)
	}
	var out []string
	for _, r := range rows {
		dot := "   ( ) "
		if v.kind == r.kind {
			dot = askPicked()
		}
		s := strings.TrimRight(cut(dot+fit(r.name, col)+r.note, w), " ")
		if r.dim {
			s = stDim.Render(s)
		}
		out = append(out, s)
		if r.kind == review.RequestFix && v.kind == r.kind && v.notIgnored && !askNoPR(m.ov) {
			out = append(out, stWarn.Render(cut("   ⚠ "+i18n.Message(l, review.WarnFixNotIgnored), w)))
		}
	}
	return out
}
