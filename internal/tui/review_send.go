package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The confirmation screen to send the review of another person's pull request
// (openspec/changes/archive/2026-12-06-review-others design-review.md 2 章): S on its overview opens it. What the
// sync it runs when it opens read is kept here; only the user picks the kind of the review (v)
// and approves it (y). space puts a line comment or the body in or out (only here).

// reviewSendView is the screen to send the review (a view, an mdView and a
// draftView, view.go): its state goes with it when it closes.
type reviewSendView struct {
	pv      readmodel.ReviewPreview
	sel     int // the row the cursor is on (rows)
	off     int
	busy    bool
	loading bool // read again (after e): y waits for the new values (#43)
	reads   int  // the reads again on their way: loading until the last is in
	drawn   bool
	selLine int
}

// readingAgain is what y says while the screen to send is read again.
const readingAgain = "読み直しています。新しい内容が出てから y で承認してください"

type (
	reviewPrepMsg struct {
		id   string
		pv   readmodel.ReviewPreview
		err  error
		note string
	}
	reviewApprovedMsg struct {
		id  string
		err error
	}
)

// rows are the rows the cursor moves over: the body (-1), the line comments (0 to
// len(Lines)-1), then the replies and the resolves (design-review.md 4.3), numbered on.
func (s *reviewSendView) rows() []int {
	var out []int
	if s.pv.Body != nil {
		out = append(out, -1)
	}
	for i := range len(s.pv.Lines) + len(s.pv.Replies) + len(s.pv.Resolves) {
		out = append(out, i)
	}
	return out
}

// item is row r's body or line comment (nil for a reply or a resolve).
func (s *reviewSendView) item(r int) *readmodel.ReviewItem {
	switch {
	case r < 0:
		return s.pv.Body
	case r < len(s.pv.Lines):
		return &s.pv.Lines[r]
	}
	return nil
}

// threadItem is row r's reply or resolve (nil for the body or a line comment); reply: it is
// a reply.
func (s *reviewSendView) threadItem(r int) (it *readmodel.RespondItem, reply bool) {
	r -= len(s.pv.Lines)
	switch {
	case r < 0:
		return nil, false
	case r < len(s.pv.Replies):
		return &s.pv.Replies[r], true
	case r-len(s.pv.Replies) < len(s.pv.Resolves):
		return &s.pv.Resolves[r-len(s.pv.Replies)], false
	}
	return nil, false
}

// prepareReview opens (or reads again) the screen of the open change.
func (m *Model) prepareReview(again bool, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	id, p := m.ov.ID, m.opt.Publish
	if ss := viewOf[*reviewSendView](m); ss != nil {
		ss.loading = true
		ss.reads++
	}
	m.setStatus("GitHub から取り込んでいます…")
	return func() tea.Msg {
		pv, err := p.PrepareReview(m.ctx, me, id, again)
		return reviewPrepMsg{id: id, pv: pv, err: err, note: note}
	}
}

func (m *Model) gotReviewPrep(msg reviewPrepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	// The screen made again: under another screen opened meanwhile, it closes there and the
	// new one opens on top (it does not stay behind, waiting for a read already in).
	old := viewOf[*reviewSendView](m)
	if msg.err != nil {
		if old != nil {
			m.drop(old)
		}
		m.setErr(msg.err)
		return m.reload()
	}
	pv := msg.pv
	drawn := false
	// The mode and the kind chosen hold while the screen is open (also when it is made again).
	if old != nil {
		drawn = old.drawn
		// What the screen's first choice (an agent's proposal of pending, #168) put out is
		// put back: the way the user chose decides again below.
		pv.RestoreUnpicked()
		if old.pv.SendMode != "" {
			pv.SendMode = old.pv.SendMode
		}
		if old.pv.Event != "" {
			pv.Event = old.pv.Event
		}
	}
	pv.UnpickBlocked()
	reads := 0
	if old != nil {
		reads = max(old.reads-1, 0) // another read again still on its way (#43)
	}
	ss := &reviewSendView{pv: pv, drawn: drawn, reads: reads, loading: reads > 0}
	reopen(m, old, ss)
	if msg.note != "" {
		m.setErr(errors.New(msg.note))
	} else {
		m.status = ""
	}
	return m.reload()
}

func eventText(e string) string {
	switch e {
	case readmodel.ReviewApprove:
		return "承認 (Approve)"
	case readmodel.ReviewRequestChanges:
		return "変更を求める (Request changes)"
	}
	return "コメント (Comment)"
}

func (ss *reviewSendView) keys(*Model) string {
	x := ""
	if len(ss.pv.Replies) > 0 {
		x = "  x 解決も"
	}
	if ss.pv.IsPending() {
		return "y 承認して積む  p 送り方  space 入れる / 外す" + x + "  e 本文を直す  m 整形 / 生  j/k  esc やめる"
	}
	return "y 承認して送る  p 送り方  v 種類  space 入れる / 外す" + x + "  e 本文を直す  m 整形 / 生  j/k  esc やめる"
}

func (*reviewSendView) help(*Model) []string {
	return []string{" レビューを送る y 承認して送る (積む)  p 送り方  v 種類 (コメント・承認・変更を求める)  space 入れる / 外す  e 本文を直す  m 整形 / 生  j/k  esc やめる"}
}

func (ss *reviewSendView) showsMD(*Model) bool { return ss.drawn }

// drafted reads the screen again with the draft saved from its input (e).
func (ss *reviewSendView) drafted(m *Model) tea.Cmd { return m.prepareReview(ss.pv.Reapprove, "") }

// all are the screen's lines, unscrolled (they note the line of the cursor).
func (ss *reviewSendView) all(m *Model, w int) []string {
	pv := ss.pv
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	out := []string{label("GitHub", "@"+pv.Viewer+" として送る"),
		label("PR", "#"+itoa(pv.Number)+" ("+pv.Author+") head "+shortOID(pv.HeadOID))}
	// mark is the agent's proposal's mark after a choice that is it (design.md 5.1).
	mark := func(s string, proposed bool) string {
		if proposed {
			return s + "   " + tProposalMark.In(m.lang)
		}
		return s
	}
	if pv.IsPending() {
		out = append(out, label("送り方", mark("◉ 下書きのレビューに積む (pending)   ○ すぐ送る           p で切り替え", sendModeProposed(pv))))
		pr := "GitHub の下書きのレビュー: なし (作ります)"
		if p := pv.PendingReview; p != nil {
			pr = "GitHub の下書きのレビュー: あり (コメント " + itoa(p.Comments) + " 件"
			if p.CommitOID != "" {
				pr += "、コミット " + shortOID(p.CommitOID) + " のもの"
			}
			pr += ") → 足します"
		}
		out = append(out, label("", pr))
		out = append(out, label("種類", "GitHub で Submit するときに選びます"))
	} else {
		out = append(out, label("送り方", mark("○ 下書きのレビューに積む (pending)   ◉ すぐ送る           p で切り替え", sendModeProposed(pv))))
		// The mark right after the kind: the line's end may be cut on a narrow screen.
		out = append(out, label("種類", mark("◉ "+eventText(pv.Event), eventProposed(pv))+"   v で切り替え (コメント → 承認 → 変更を求める)"))
	}
	warn, plain := proposalUnder(pv, m.lang)
	for _, s := range warn {
		out = append(out, label("", stWarn.Render(cut(s, max(w-12, 1)))))
	}
	for _, s := range plain {
		out = append(out, label("", cut(s, max(w-12, 1))))
	}
	rows := ss.rows()
	ss.sel = max(min(ss.sel, len(rows)-1), 0)
	cursor := func(r int, line string) string {
		if len(rows) > 0 && rows[ss.sel] == r {
			ss.selLine = len(out)
			return cursorLine(line, w)
		}
		return line
	}
	shown := "生の文字で表示 (m で整形)"
	if ss.drawn {
		shown = "整形して表示 (m で生の文字)"
	}
	itemLines := func(r int, it readmodel.ReviewItem) {
		who := "● あなたの下書き"
		if it.AuthorKind == "agent" {
			who = "◆ agent の下書き"
		}
		line := spread(" "+check(it.Selected)+" "+fit(it.Label, 32)+" "+who, " ", w)
		switch {
		case !it.CanSend:
			line = stDim.Render(cut(" [-] "+it.Label+"  "+it.Why, w))
		case r < 0 && pv.BodyBlocked():
			line = stDim.Render(cut(" [-] "+it.Label+"  "+pv.BodyWhy(), w))
		}
		out = append(out, cursor(r, line))
		out = append(out, mdLines(m, it.Body, "     ", w, !ss.drawn)...)
		if len(it.Hidden) > 0 {
			out = append(out, stWarn.Render(cut("     "+hiddenPartsWarn(it.Hidden), w)))
		}
	}
	out = append(out, rule("本文 ─ "+shown, w))
	if pv.Body != nil {
		itemLines(-1, *pv.Body)
	} else {
		out = append(out, stDim.Render("   (なし。会話のスレッドに返信を書くと本文になります)"))
	}
	n, _ := pv.Picked()
	out = append(out, rule("行のコメント ("+itoa(n)+"/"+itoa(len(pv.Lines))+") ─ space で外す", w))
	for i, it := range pv.Lines {
		itemLines(i, it)
	}
	if len(pv.Lines) == 0 {
		out = append(out, stDim.Render("   (なし。差分の画面の W で書けます)"))
	}
	// The replies to GitHub threads and the resolves (design-review.md 4.3).
	threadLine := func(r int, it readmodel.RespondItem, reply bool) {
		label := it.Label
		if it.Mine {
			label += " (あなたのスレッド)"
		}
		line := " " + check(it.Selected) + " " + fit(label, 40)
		if reply {
			who := "● あなたの下書き"
			if it.AuthorKind == "agent" {
				who = "◆ agent の下書き"
			}
			line += " " + who
			if it.CanResolve {
				line = spread(line, "解決も "+check(it.Resolve), w)
			}
		}
		if !it.CanSend {
			line = stDim.Render(cut(" [-] "+label+"  "+it.Why, w))
		}
		out = append(out, cursor(r, line))
		if reply {
			out = append(out, mdLines(m, it.Body, "     ", w, !ss.drawn)...)
			if len(it.Hidden) > 0 {
				out = append(out, stWarn.Render(cut("     "+hiddenPartsWarn(it.Hidden), w)))
			}
		}
	}
	nr, nx := pv.PickedThreads()
	if len(pv.Replies) > 0 {
		out = append(out, rule("返信 ("+itoa(nr)+"/"+itoa(len(pv.Replies))+") ─ space で外す  x で解決も", w))
		for i, it := range pv.Replies {
			threadLine(len(pv.Lines)+i, it, true)
		}
	}
	if len(pv.Resolves) > 0 {
		out = append(out, rule("解決だけ ("+itoa(len(pv.Resolves))+") ─ space で外す", w))
		for i, it := range pv.Resolves {
			threadLine(len(pv.Lines)+len(pv.Replies)+i, it, false)
		}
	}
	notes := append([]string{}, pv.Warnings...)
	if n := proposalNote(pv, m.lang); n != "" {
		notes = append(notes, n)
	}
	if pv.IsPending() && nx > 0 {
		notes = append(notes, "解決は下書きのレビューに積まず、すぐ届きます")
	}
	if !pv.HasReview() && nr+nx > 0 && !pv.IsPending() && pv.Event == readmodel.ReviewComment {
		notes = append(notes, "本文と行のコメントがないので、レビューは作らずに返信と解決だけを送ります")
	}
	switch {
	case pv.SubmitBlocked():
		notes = append(notes, app.ErrPendingExists.Error())
	case pv.LinesBlocked():
		notes = append(notes, app.ErrLinesBlocked.Error())
	}
	if pv.Body != nil && pv.BodyBlocked() && pv.Body.CanSend {
		notes = append(notes, pv.BodyWhy())
	}
	if pv.IsPending() {
		notes = append(notes, "相手には GitHub で Submit するまで見えません")
	} else if pv.Event == readmodel.ReviewApprove || pv.Event == readmodel.ReviewRequestChanges {
		notes = append(notes, eventText(pv.Event)+" のレビューとして送ります。送ったら取り消せません")
	}
	if n > outbox.MaxReviewLines {
		notes = append(notes, outbox.ErrTooManyLines.Error()+" (いま "+itoa(n)+")")
	}
	if len(notes) > 0 {
		out = append(out, rule("注意", w))
		for _, n := range notes {
			out = append(out, wrap(stWarn.Render(n), "   ", w)...)
		}
	}
	return out
}

func (ss *reviewSendView) title(*Model) string {
	pv := ss.pv
	pr := pv.Repo + " " + theirsLabel(pv.Number, pv.Author, pv.Title)
	if pv.Reapprove {
		return "承認し直す ─ " + pr
	}
	return "レビューを送る ─ " + pr
}

func (ss *reviewSendView) lines(m *Model, w, room int) []string {
	lines := ss.all(m, w)
	if ss.selLine < ss.off {
		ss.off = ss.selLine
	} else if ss.selLine >= ss.off+room {
		ss.off = ss.selLine - room + 1
	}
	return scrolled(lines, &ss.off, room)
}

func (ss *reviewSendView) key(m *Model, s string) tea.Cmd {
	if ss.busy {
		return nil
	}
	switch s {
	case "esc", "q":
		m.drop(ss)
		m.setStatus("やめました")
		return nil
	}
	rows := ss.rows()
	switch s {
	case "j", "down":
		ss.sel = min(ss.sel+1, max(len(rows)-1, 0))
	case "k", "up":
		ss.sel = max(ss.sel-1, 0)
	case "m":
		ss.drawn = !ss.drawn
	case "p":
		// For this approval only: not written anywhere (design-pending.md 1 章).
		if ss.pv.IsPending() {
			ss.pv.SendMode = readmodel.SendSubmit
			m.setStatus("すぐ送ります (種類は v で)")
			return nil
		}
		ss.pv.SendMode = readmodel.SendPending
		ss.pv.UnpickBlocked()
		m.setStatus("GitHub の下書きのレビューに積みます")
	case "v":
		// Only the user picks the kind of the review (design-review.md 2 章).
		if ss.pv.IsPending() {
			m.setStatus("下書きのレビューに積むときは、種類を GitHub の Submit で選びます")
			return nil
		}
		ss.pv.Event = readmodel.NextEvent(ss.pv.Event)
		m.setStatus("種類: " + eventText(ss.pv.Event))
	case "x":
		// A reply's thread resolved too: only one GitHub said the viewer started (4.3).
		if len(rows) == 0 {
			return nil
		}
		ti, reply := ss.threadItem(rows[ss.sel])
		switch {
		case ti == nil || !reply || !ti.CanSend:
			m.setStatus("送れる返信の行で、解決もするかを切り替えます")
		case !ti.Mine:
			m.setStatus(review.ErrNotStarter.Error())
		case !ti.CanResolve:
			m.setStatus("GitHub でこのスレッドを解決できません")
		default:
			ti.Resolve = !ti.Resolve
		}
		return nil
	case "space", " ":
		if len(rows) == 0 {
			return nil
		}
		if ti, _ := ss.threadItem(rows[ss.sel]); ti != nil {
			if !ti.CanSend {
				m.setStatus(ti.Why)
				return nil
			}
			ti.Selected = !ti.Selected
			return nil
		}
		it := ss.item(rows[ss.sel])
		switch {
		case !it.CanSend:
			m.setStatus(it.Why)
			return nil
		case !it.Selected && rows[ss.sel] >= 0 && ss.pv.LinesBlocked():
			m.setErr(app.ErrLinesBlocked)
			return nil
		case !it.Selected && rows[ss.sel] < 0 && ss.pv.BodyBlocked():
			m.setStatus(ss.pv.BodyWhy())
			return nil
		}
		it.Selected = !it.Selected
	case "e":
		if len(rows) == 0 {
			m.setStatus("直せる下書きがありません")
			return nil
		}
		if ti, reply := ss.threadItem(rows[ss.sel]); ti != nil {
			if !reply {
				m.setStatus("解決だけの行です (返信はスレッドの画面で書けます)")
				return nil
			}
			return m.openInput(inputState{kind: inGHReply, thread: ti.ThreadID, title: "返信の下書き (" + ti.Label + ")",
				initial: ti.Body, header: "GitHub に送る返信 (承認するまで送りません)"})
		}
		it := ss.item(rows[ss.sel])
		return m.openInput(inputState{kind: inGHReply, thread: it.ThreadID, title: "レビューの下書き (" + it.Label + ")",
			initial: it.Body, header: "GitHub に送るレビューの下書き (承認するまで送りません)"})
	case "y":
		if ss.loading {
			m.setStatus(readingAgain)
			return nil
		}
		lines, _ := ss.pv.Picked()
		replies, resolves := ss.pv.PickedThreads()
		threads := replies + resolves
		switch {
		case ss.pv.SubmitBlocked():
			m.setErr(app.ErrPendingExists)
			return nil
		case lines > outbox.MaxReviewLines:
			m.setErr(outbox.ErrTooManyLines)
			return nil
		case !ss.pv.HasReview() && (threads == 0 || (!ss.pv.IsPending() && ss.pv.Event != readmodel.ReviewComment)):
			// Only an approval may be sent with nothing written; replies and resolves alone go
			// as a comment (design-review.md 4.3).
			m.setErr(outbox.ErrReviewEmpty)
			return nil
		}
		pv := ss.pv
		ss.busy = true
		m.setStatus("承認しています…")
		p := m.opt.Publish
		return func() tea.Msg {
			_, err := p.ApproveReview(m.ctx, me, pv)
			return reviewApprovedMsg{id: pv.ChangeID, err: err}
		}
	}
	return nil
}

func (m *Model) gotReviewApproved(msg reviewApprovedMsg) tea.Cmd {
	ss := viewOf[*reviewSendView](m)
	again := ss != nil && ss.pv.Reapprove
	if ss != nil {
		ss.busy = false
	}
	if shownAgain(msg.err) {
		return m.prepareReview(again, againNote(msg.err))
	}
	if ss != nil {
		m.drop(ss)
	}
	if msg.err != nil {
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus("承認しました。送っています…")
	return tea.Batch(m.reload(), m.send())
}
