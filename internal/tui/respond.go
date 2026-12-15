package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to send the replies, the resolves and the review request (openspec/changes/archive/
// 2026-12-04-review-response design.md 5.4): what the sync it runs when it opens read is kept here, and
// y approves what it shows. space puts a row in or out (only here: the store's choices stay
// as they are); the bodies are raw text at first (m draws them).

// sendView is the screen to send the replies (a view, an mdView and a draftView,
// view.go): its state goes with it when it closes.
type sendView struct {
	pv       readmodel.RespondPreview
	sel      int  // the row the cursor is on (rows)
	off      int  // the scroll
	busy     bool // approving
	loading  bool // read again (after e): y waits for the new values (#43)
	reads    int  // the reads again on their way: loading until the last is in
	drawn    bool // m: the bodies drawn as GitHub will show them
	showDiff bool
	diff     *readmodel.Diff
	diffErr  string
	selLine  int // the line of the cursor's row, to keep it on the screen
	add      *nameInput
	addLine  int // the line of the + line, kept on the screen with why under it
}

type (
	respPrepMsg struct {
		id   string
		pv   readmodel.RespondPreview
		err  error
		note string
	}
	respApprovedMsg struct {
		id  string
		err error
	}
	respDiffMsg struct {
		d   readmodel.Diff
		err error
	}
)

// sendRow is one row the cursor moves over: a reply, a resolve or a reviewer.
type sendRow struct {
	kind int // 0 reply, 1 resolve, 2 reviewer
	i    int
}

func (s *sendView) rows() []sendRow {
	var out []sendRow
	for i := range s.pv.Replies {
		out = append(out, sendRow{0, i})
	}
	for i := range s.pv.Resolves {
		out = append(out, sendRow{1, i})
	}
	for i := range s.pv.Reviewers {
		out = append(out, sendRow{2, i})
	}
	return out
}

// prepareRespond opens (or reads again) the screen to send of the open change.
func (m *Model) prepareRespond(again bool, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	id, p := m.ov.ID, m.opt.Publish
	if ss := viewOf[*sendView](m); ss != nil {
		ss.loading = true
		ss.reads++
	}
	m.setStatus("GitHub から取り込んでいます…")
	return func() tea.Msg {
		pv, err := p.PrepareRespond(m.ctx, me, id, again)
		return respPrepMsg{id: id, pv: pv, err: err, note: note}
	}
}

func (m *Model) gotRespPrep(msg respPrepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	// The screen made again: under another screen opened meanwhile, it closes there and the
	// new one opens on top (it does not stay behind, waiting for a read already in).
	old := viewOf[*sendView](m)
	if msg.err != nil {
		if old != nil {
			m.drop(old)
		}
		m.setErr(msg.err)
		return m.reload()
	}
	drawn := old != nil && old.drawn
	pv := msg.pv
	// The mode chosen with p holds while the screen is open, also when it is made again
	// (e, a change seen at the approval) (design-pending.md 1 章).
	if old != nil && old.pv.SendMode != "" {
		pv.SendMode = old.pv.SendMode
	}
	unpickBlocked(&pv)
	reads := 0
	if old != nil {
		reads = max(old.reads-1, 0) // another read again still on its way (#43)
	}
	ss := &sendView{pv: pv, drawn: drawn, reads: reads, loading: reads > 0}
	reopen(m, old, ss)
	if msg.note != "" {
		m.setErr(errors.New(msg.note))
	} else {
		m.status = ""
	}
	return m.reload()
}

func (ss *sendView) keys(*Model) string {
	if ss.add != nil {
		return addNameKeys
	}
	if ss.showDiff {
		return "d 戻る  j/k スクロール  esc やめる"
	}
	s := "y 承認して送る  p 送り方  space 入れる / 外す  + レビュアーを足す  e 本文を直す"
	if ss.pv.IsPending() {
		s = "y 承認して積む  p 送り方  space 入れる / 外す  + レビュアーを足す  e 本文を直す"
	}
	if ss.pv.Unreviewed > 0 {
		s += "  d 未レビューの差分"
	}
	return s + "  m 整形 / 生  j/k  esc やめる"
}

func check(on bool) string {
	if on {
		return "[✓]"
	}
	return "[ ]"
}

func (*sendView) help(*Model) []string {
	return []string{" 返信を送る y 承認して送る  space 入れる / 外す  + レビュアーを足す  e 本文を直す  d 未レビューの差分  m 整形 / 生  j/k・ctrl+d/ctrl+u・ctrl+f/ctrl+b  esc やめる"}
}

// showsMD: the bodies drawn, and not the unreviewed diff in their place.
func (ss *sendView) showsMD(*Model) bool { return ss.drawn && !ss.showDiff }

// drafted reads the screen again with the reply's draft saved from its input (e).
func (ss *sendView) drafted(m *Model) tea.Cmd { return m.prepareRespond(ss.pv.Reapprove, "") }

// all are the screen's lines, unscrolled (they note the lines of the cursor and of +).
func (ss *sendView) all(m *Model, w int) []string {
	pv := ss.pv
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	out := []string{label("GitHub", "@"+pv.Viewer+" として送る")}
	// How the replies go (openspec/changes/archive/2026-12-06-review-others design-pending.md 4 章).
	if pv.IsPending() {
		out = append(out, label("送り方", "◉ 下書きのレビューに積む (pending)   ○ すぐ送る           p で切り替え"))
		pr := "GitHub の下書きのレビュー: なし (作ります)"
		if p := pv.PendingReview; p != nil {
			pr = "GitHub の下書きのレビュー: あり (コメント " + itoa(p.Comments) + " 件"
			if p.CommitOID != "" {
				pr += "、コミット " + shortOID(p.CommitOID) + " のもの"
			}
			pr += ") → 足します。Submit は GitHub で"
		}
		out = append(out, label("", pr))
	} else {
		out = append(out, label("送り方", "○ 下書きのレビューに積む (pending)   ◉ すぐ送る           p で切り替え"))
	}
	if pv.Push {
		out = append(out, label("push", pv.Head+"  GitHub "+shortOID(pv.GitHubOID)+" → 手元 "+shortOID(pv.LocalOID)+
			" ("+itoa(len(pv.Commits))+" コミット、fast-forward)"))
	} else {
		out = append(out, label("push", "なし (GitHub と手元が同じ "+shortOID(pv.LocalOID)+")"))
	}
	if ss.showDiff {
		return append(out, unreviewedLines(pv.UnreviewedOf, ss.diff, ss.diffErr, w)...)
	}
	if pv.Push {
		out = append(out, rule("push するコミット ("+itoa(len(pv.Commits))+")", w))
		for _, c := range pv.Commits {
			if c.Unreviewed {
				out = append(out, stWarn.Render(cut(" ⚠ "+shortOID(c.OID)+"  "+oneLine(c.Subject), w-30))+stDim.Render("  ← 最後に頼まれたあとのコミット (未レビュー)"))
				continue
			}
			out = append(out, cut("   "+shortOID(c.OID)+"  "+oneLine(c.Subject), w))
		}
		out = append(out, pushRunLines(pv.PushRuns, pv.MorePushRuns, w)...)
	}
	rows := ss.rows()
	ss.sel = max(min(ss.sel, len(rows)-1), 0)
	cursor := func(r sendRow, line string) string {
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
	how := ""
	if pv.IsPending() {
		how = " ─ 下書きのレビューに積む"
	}
	out = append(out, rule("返信 ("+itoa(len(pv.Replies))+")"+how+" ─ "+shown+" ─ space で外す", w))
	for i, r := range pv.Replies {
		who := "● あなたの下書き"
		if r.AuthorKind == "agent" {
			who = "◆ agent の下書き"
		}
		right := "(解決できない)"
		switch {
		case r.CanResolve:
			right = "解決も " + check(r.Resolve)
		case !r.Mine && r.Kind == "reply_thread":
			right = "(解決は立てた人)"
		case r.Kind == "comment_pr" && pv.IsPending():
			right = "→ 下書きのレビューの本文に置きます"
		}
		line := spread(" "+check(r.Selected)+" "+fit(r.Label, 24)+" "+who, right+" ", w)
		switch {
		case !r.CanSend:
			line = stDim.Render(cut(" [-] "+r.Label+"  "+r.Why, w))
		case blockedBody(pv, r):
			line = stDim.Render(cut(" [-] "+r.Label+"  "+pv.BodyWhy(), w))
		}
		out = append(out, cursor(sendRow{0, i}, line))
		out = append(out, mdLines(m, r.Body, "     ", w, !ss.drawn)...)
		if len(r.Hidden) > 0 {
			out = append(out, stWarn.Render(cut("     "+hiddenPartsWarn(r.Hidden), w)))
		}
	}
	if len(pv.Replies) == 0 {
		out = append(out, stDim.Render("   (なし)"))
	}
	if len(pv.Resolves) > 0 {
		at := ""
		if pv.IsPending() {
			at = " ─ すぐ届きます"
		}
		out = append(out, rule("解決だけ ("+itoa(len(pv.Resolves))+")"+at, w))
		for i, r := range pv.Resolves {
			line := " " + check(r.Selected) + " " + r.Label
			if !r.CanSend {
				line = stDim.Render(" [-] " + r.Label + "  " + r.Why)
			}
			out = append(out, cursor(sendRow{1, i}, cut(line, w)))
		}
	}
	n := pickedCount(pv.Reviewers, func(r readmodel.RespondReviewer) bool { return r.Selected })
	out = append(out, rule("レビューを頼む ("+itoa(n)+") ─ + で足す", w))
	for i, r := range pv.Reviewers {
		if r.State == "" || r.Requested {
			// The agent's proposals, the settings' names and those typed (design.md 9.2).
			why := r.Why
			if r.Requested {
				why = "頼み済み"
			}
			cur := len(rows) > 0 && rows[ss.sel] == (sendRow{2, i})
			if cur {
				ss.selLine = len(out)
			}
			out = append(out, reviewerLine(r.Login, r.Source, r.Team, r.Selected, r.CanPick(), why, cur, w))
			continue
		}
		why := ""
		if r.Left > 0 {
			why = "  未対応が " + itoa(r.Left) + " 件残るので、初めは選びません"
		}
		if mk := sourceMark(r.Source); mk != "" {
			why += "  " + mk
		}
		out = append(out, cursor(sendRow{2, i}, cut(" "+check(r.Selected)+" "+fit(termsafe.String(r.Login)+" ("+reviewWord(r.State)+")", 28)+why, w)))
	}
	if len(pv.Reviewers) == 0 {
		out = append(out, stDim.Render("   (なし。+ で足せます)"))
	}
	if ss.add != nil {
		ss.addLine = len(out)
		out = append(out, ss.add.lines(w)...)
	}
	notes := append([]string{}, pv.Warnings...)
	if pv.SubmitBlocked() {
		// A reply sent at once would go to the viewer's pending review all the same.
		notes = append(notes, app.ErrPendingExists.Error())
	}
	if pv.IsPending() {
		notes = append(notes, "解決とレビューの依頼はすぐ届きます。返信は GitHub で Submit するまで相手に見えません")
	}
	if why := pv.BodyWhy(); why != "" && hasConversation(pv) {
		notes = append(notes, why)
	}
	notes = append(notes, readmodel.RespondNotes(pv.Unreviewed)...)
	if n := pv.Ops(); n > outbox.MaxRespondOps {
		notes = append(notes, outbox.ErrTooManyOps.Error()+" (いま "+itoa(n)+")")
	}
	if len(notes) > 0 {
		out = append(out, rule("注意", w))
		for _, n := range notes {
			out = append(out, wrap(stWarn.Render(n), "   ", w)...)
		}
	}
	return out
}

func (ss *sendView) title(*Model) string {
	pv := ss.pv
	if pv.Reapprove {
		return "承認し直す ─ " + pv.Repo + " PR #" + itoa(pv.Number)
	}
	return "返信を送る ─ " + pv.Repo + " PR #" + itoa(pv.Number)
}

func (ss *sendView) lines(m *Model, w, room int) []string {
	lines := ss.all(m, w)
	if ss.add != nil && !ss.showDiff {
		ss.off = showLines(ss.off, ss.addLine, 2, room)
	} else if ss.selMoved() {
		if ss.selLine < ss.off {
			ss.off = ss.selLine
		} else if ss.selLine >= ss.off+room {
			ss.off = ss.selLine - room + 1
		}
	}
	return scrolled(lines, &ss.off, room)
}

// selMoved: the cursor's row is kept on the screen (always: the scroll follows it, and
// j/k past the rows scroll).
func (s *sendView) selMoved() bool { return !s.showDiff }

func (ss *sendView) key(m *Model, s string) tea.Cmd {
	if ss.busy {
		return nil
	}
	if ss.add == nil {
		switch s {
		case "esc", "q":
			m.drop(ss)
			m.setStatus("やめました")
			return nil
		}
	}
	if ss.add != nil {
		return m.nameKey(&ss.add, s, ss.pv.ChangeID, true, func(n review.ReviewerName) (bool, string) {
			for i := range ss.pv.Reviewers {
				r := &ss.pv.Reviewers[i]
				if r.Team != n.Team || !strings.EqualFold(r.Login, n.Name) {
					continue
				}
				switch {
				case r.Requested:
					return true, "頼み済みです: " + termsafe.String(r.Login)
				case !r.CanPick():
					return true, "選べない名前です: " + termsafe.String(r.Why)
				}
				r.Selected = true
				return true, ""
			}
			return false, ""
		})
	}
	rows := ss.rows()
	switch s {
	case "+":
		if !ss.showDiff {
			ss.add = &nameInput{}
		}
	case "j", "down":
		if ss.showDiff || ss.sel >= len(rows)-1 {
			ss.off++
		} else {
			ss.sel++
		}
	case "k", "up":
		if ss.showDiff || ss.sel == 0 {
			ss.off = max(ss.off-1, 0)
		} else {
			ss.sel--
		}
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		// The screen follows the cursor's row (selMoved), so the row moves as far too.
		step := pageStep(m.room(ss.keys(m)), s)
		ss.off = max(ss.off+step, 0)
		if !ss.showDiff && len(rows) > 0 {
			ss.sel = max(min(ss.sel+step, len(rows)-1), 0)
		}
	case "m":
		ss.drawn = !ss.drawn
	case "p":
		// The send mode, for this approval only: not written anywhere (design-pending.md 1 章).
		if ss.pv.IsPending() {
			ss.pv.SendMode = readmodel.SendSubmit
			m.setStatus("すぐ送ります")
			return nil
		}
		ss.pv.SendMode = readmodel.SendPending
		unpickBlocked(&ss.pv)
		m.setStatus("GitHub の下書きのレビューに積みます")
	case "space", " ":
		if len(rows) == 0 {
			return nil
		}
		switch r := rows[ss.sel]; r.kind {
		case 0:
			it := &ss.pv.Replies[r.i]
			if !it.CanSend {
				m.setStatus(it.Why)
				return nil
			}
			if !it.Selected && blockedBody(ss.pv, *it) {
				m.setStatus(ss.pv.BodyWhy())
				return nil
			}
			it.Selected = !it.Selected
		case 1:
			it := &ss.pv.Resolves[r.i]
			if !it.CanSend {
				m.setStatus(it.Why)
				return nil
			}
			it.Selected = !it.Selected
		case 2:
			it := &ss.pv.Reviewers[r.i]
			switch {
			case it.Requested:
				m.setStatus("頼み済みです")
				return nil
			case !it.CanPick():
				m.setStatus("この行は選べません: " + termsafe.String(it.Why))
				return nil
			}
			it.Selected = !it.Selected
		}
	case "e":
		if len(rows) == 0 || rows[ss.sel].kind != 0 {
			m.setStatus("直せるのは返信の本文です (返信の行で e)")
			return nil
		}
		it := ss.pv.Replies[rows[ss.sel].i]
		body := ""
		if m.ov != nil {
			for _, th := range m.ov.Threads {
				if d := th.Draft(); th.ID == it.ThreadID && d != nil {
					body = d.Body.String() // the input's text to begin with
				}
			}
		}
		return m.openInput(inputState{kind: inGHReply, thread: it.ThreadID, title: "返信の下書き (" + it.Label + ")",
			initial: body, header: "GitHub に送る返信 (承認するまで送りません)"})
	case "d":
		if ss.pv.Unreviewed == 0 && !ss.showDiff {
			m.setStatus("レビューしていないコミットはありません")
			return nil
		}
		ss.showDiff, ss.off = !ss.showDiff, 0
		if ss.showDiff && ss.diff == nil {
			id, from, p := ss.pv.ChangeID, ss.pv.UnreviewedOf, m.opt.Publish
			return func() tea.Msg {
				d, err := p.UnreviewedDiff(m.ctx, id, from)
				return respDiffMsg{d: d, err: err}
			}
		}
	case "y":
		if ss.loading {
			// The screen still shows the values before e: approving them would only be
			// refused as changed (#43).
			m.setStatus(readingAgain)
			return nil
		}
		if ss.pv.SubmitBlocked() {
			m.setErr(app.ErrPendingExists)
			return nil
		}
		if n := ss.pv.Ops(); n > outbox.MaxRespondOps {
			m.setErr(outbox.ErrTooManyOps)
			return nil
		}
		if !ss.pv.Push && ss.pv.Ops() == 0 {
			m.setErr(outbox.ErrNothingToSend)
			return nil
		}
		pv := ss.pv
		ss.busy = true
		m.setStatus("承認しています…")
		p := m.opt.Publish
		return func() tea.Msg {
			_, err := p.ApproveRespond(m.ctx, me, pv)
			return respApprovedMsg{id: pv.ChangeID, err: err}
		}
	}
	return nil
}

func (m *Model) gotRespApproved(msg respApprovedMsg) tea.Cmd {
	ss := viewOf[*sendView](m)
	again := ss != nil && ss.pv.Reapprove
	if ss != nil {
		ss.busy = false
	}
	if shownAgain(msg.err) {
		return m.prepareRespond(again, againNote(msg.err))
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

func (m *Model) gotRespDiff(msg respDiffMsg) {
	ss := viewOf[*sendView](m)
	if ss == nil {
		return
	}
	if msg.err != nil {
		ss.diffErr = termsafe.ErrorText(msg.err).String()
		return
	}
	d := msg.d
	ss.diff = &d
}

// hasConversation reports whether the screen has the conversation's reply.
func hasConversation(pv readmodel.RespondPreview) bool {
	for _, r := range pv.Replies {
		if r.Kind == string(outbox.KindComment) {
			return true
		}
	}
	return false
}

// blockedBody reports whether reply r is the conversation's, which cannot be stacked on a
// pending review there already (pv.BodyWhy says why).
func blockedBody(pv readmodel.RespondPreview, r readmodel.RespondItem) bool {
	return r.Kind == string(outbox.KindComment) && pv.BodyBlocked()
}

// unpickBlocked puts out the conversation's reply that cannot be stacked.
func unpickBlocked(pv *readmodel.RespondPreview) {
	for i := range pv.Replies {
		if blockedBody(*pv, pv.Replies[i]) {
			pv.Replies[i].Selected = false
		}
	}
}

// opName is an operation's name in the progress (design.md 5.4).
func opName(o readmodel.PublishOp, nth, of int) string {
	switch o.Kind {
	case "create_pr":
		return "PR の作成"
	case "pending_review":
		return "下書きのレビュー"
	case "review_body":
		return "本文"
	case "reply_thread":
		if of > 1 {
			return "返信 " + itoa(nth) + "/" + itoa(of)
		}
		return "返信"
	case "comment_pr":
		return "PR へのコメント"
	case "resolve_thread":
		if of > 1 {
			return "解決 " + itoa(nth) + "/" + itoa(of)
		}
		return "解決"
	case "request_reviews":
		// Who it asks (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1).
		if len(o.Reviewers) > 0 {
			names := make([]string, 0, len(o.Reviewers))
			for _, n := range o.Reviewers {
				names = append(names, oneLine(n))
			}
			return "レビューの依頼 (" + strings.Join(names, ", ") + ")"
		}
		return "レビューの依頼"
	case "merge_pr":
		return "merge"
	case "submit_review":
		return "レビュー"
	case "review_thread":
		if of > 1 {
			return "行のコメント " + itoa(nth) + "/" + itoa(of)
		}
		return "行のコメント"
	case "push_branch":
		return "push"
	case "update_pr":
		return "題と本文の書き換え"
	}
	return o.Kind
}

// responding reports whether the latest approval responds to the review (not one making
// the pull request).
func (m *Model) responding() bool {
	return m.ov != nil && len(m.ov.Outbox) > 0 && m.ov.Outbox[0].Approval == string(outbox.ApprovalRespond)
}

// reviewing reports whether the latest approval sends the review of another person's pull
// request (its replies and resolves too).
func (m *Model) reviewing() bool {
	return m.ov != nil && len(m.ov.Outbox) > 0 && m.ov.Outbox[0].Approval == string(outbox.ApprovalReview)
}
