package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to rewrite a published pull request's title and body (#166,
// openspec/changes/archive/2026-12-15-pr-edit design-ui.md 1.2): it opens on what PrepareEdit read on GitHub
// and the proposal; y approves and sends, e writes the proposal (the user's), d shows the
// diff or the after whole, x discards the proposal. When it does not open, it says why
// and, when the only reason is that GitHub changed after the proposal was made, e writes
// it again on GitHub's text.

// editView is the screen of a rewrite (a view, view.go).
type editView struct {
	pv      readmodel.EditPreview
	blocked *app.EditBlockedError // the screen did not open: why
	full    bool                  // d: the after's body whole, not the diff
	busy    bool                  // approving
	reads   int                   // the reads again on their way: y waits until the last is in
	off     int
}

type (
	editPrepMsg struct {
		id  string
		pv  readmodel.EditPreview
		err error
	}
	editApprovedMsg struct {
		id  string
		err error
	}
)

// editBase is what the input of a rewrite (inPREdit) is compared with on saving: GitHub's
// title and body (the body without the markers, CanonBody) and the fields the proposal
// changes now. A field the same as GitHub's is left out of the proposal, but one the
// proposal changes is written (back to GitHub's: taken out).
type editBase struct {
	title, body       string
	setTitle, setBody bool
}

// prepareEdit opens (or reads again) the screen of a rewrite of the open change.
func (m *Model) prepareEdit() tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	if ev, ok := m.top().(*editView); ok {
		ev.reads++
	}
	id, p := m.ov.ID, m.opt.Publish
	m.setStatus("GitHub から題と本文を読んでいます…")
	return func() tea.Msg {
		pv, err := p.PrepareEdit(m.ctx, me, id)
		return editPrepMsg{id: id, pv: pv, err: err}
	}
}

func (m *Model) gotEditPrep(msg editPrepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	old := viewOf[*editView](m)
	reads := 0
	if old != nil {
		reads = max(old.reads-1, 0) // another read again still on its way
	}
	var eb *app.EditBlockedError
	switch {
	case errors.As(msg.err, &eb):
		reopen(m, old, &editView{blocked: eb, reads: reads})
		m.status = ""
	case msg.err != nil:
		if old != nil {
			m.drop(old)
		}
		m.setErr(msg.err)
	default:
		reopen(m, old, &editView{pv: msg.pv, reads: reads})
		m.status = ""
	}
	return m.reload()
}

func (ev *editView) title(m *Model) string {
	where := ""
	switch {
	case ev.blocked == nil:
		where = ev.pv.Repo + " #" + itoa(ev.pv.Number)
	case m.ov != nil:
		where = oneLine(m.ov.Repo) + " #" + itoa(m.ov.PRNumber)
	}
	switch {
	case ev.blocked != nil:
		return "題と本文の書き換えを開けません ─ " + where
	case ev.pv.Reapprove:
		return "題と本文の書き換え (承認し直す) ─ " + where
	}
	return "題と本文の書き換え ─ " + where
}

func (ev *editView) keys(*Model) string {
	switch {
	case ev.blocked != nil && ev.blocked.Moved:
		return "e 今の GitHub の題と本文で書き直す  esc 戻る (案はそのまま)"
	case ev.blocked != nil:
		return "esc 戻る"
	}
	return "y 承認して送る  e 直す  d 差分/全文  x 案を捨てる  j/k スクロール  esc 戻る"
}

func (*editView) help(*Model) []string {
	return []string{
		" 書き換え   y 承認して送る  e 題と本文を直す (あなたの案になります)  d 差分 / 全文  x 案を捨てる  j/k スクロール  esc 戻る",
		"            開けないとき (案の後に GitHub で変わった): e 今の GitHub の題と本文で書き直す",
	}
}

func (ev *editView) lines(m *Model, w, room int) []string {
	return scrolled(ev.all(m, w), &ev.off, room)
}

// under keeps the screen in sight above the input (e): the proposal against GitHub's
// text when the screen did not open, else the screen.
func (ev *editView) under(m *Model, w, room int) []string {
	ls := ev.all(m, w)
	if len(ls) > room {
		ls = ls[:room]
	}
	return ls
}

// all are the screen's lines, unscrolled.
func (ev *editView) all(m *Model, w int) []string {
	if ev.blocked != nil {
		return ev.blockedLines(m, w)
	}
	pv := ev.pv
	label := func(k, v string) string { return " " + fit(k, 8) + " " + v }
	var out []string
	who := "なし (e で書けます)"
	if pv.HasProposal {
		who = oneLine(pv.ProposedBy) + " (" + pv.ProposedAt.Local().Format("01-02 15:04") + ")"
		if pv.ProposerKind == "user" {
			who += "  あなたの案です (エージェントは直せません)"
		}
	}
	out = append(out, cut(label("案", who), w))
	read := ""
	if !pv.ReadAt.IsZero() {
		read = "   GitHub を読んだ: " + pv.ReadAt.Local().Format("15:04:05")
	}
	out = append(out, cut(label("GitHub", "@"+oneLine(pv.Viewer)+" として書き換える"+read), w))
	for _, n := range pv.Warnings {
		out = append(out, wrap(stWarn.Render("⚠ "+n.String()), "   ", w)...)
	}
	out = append(out, "")
	if pv.SetTitle {
		out = append(out, label("題", "(書き換える)"))
		// Wrapped, not cut: the whole title is what y approves.
		for _, s := range wrap("   − "+oneLine(pv.BeforeTitle), "     ", w) {
			out = append(out, stDel.Render(s))
		}
		for _, s := range wrap("   + "+oneLine(pv.AfterTitle), "     ", w) {
			out = append(out, stAdd.Render(s))
		}
	} else {
		out = append(out, wrap(label("題", "(変えない) "+oneLine(pv.BeforeTitle)), "            ", w)...)
	}
	out = append(out, "")
	switch {
	case ev.full:
		out = append(out, rule("書き換えた後の本文 (全文、そのままの行。d で差分)", w))
		out = append(out, wrap(pv.AfterBody.String(), "   ", w)...)
	case pv.SetBody:
		out = append(out, rule("本文 (置き換える)  +"+itoa(pv.Added)+" −"+itoa(pv.Removed)+" 行", w))
		out = append(out, editDiffLines(pv.BodyDiff, w)...)
	default:
		out = append(out, label("本文", "(変えない)  d で全文"))
	}
	out = append(out, "")
	if pv.SetBody && pv.Markers > 0 {
		out = append(out, cut(" ⓘ yugao の印 "+itoa(pv.Markers)+" つを引き継ぎます", w))
	}
	if pv.SetBody && pv.CRLF {
		out = append(out, cut(" ⓘ GitHub の本文の改行 (CRLF) は LF で送ります", w))
	}
	if pv.Unchanged {
		out = append(out, cut(" 変わっていません (e で題と本文を書くと、案になります)", w))
	}
	return out
}

// blockedLines are the screen's lines when it did not open: why, and the proposal
// against GitHub's text as the last sync copied it.
func (ev *editView) blockedLines(m *Model, w int) []string {
	var out []string
	for _, r := range ev.blocked.Reasons {
		out = append(out, wrap("・"+termsafe.String(r), "  ", w)...)
	}
	ov := m.ov
	if ov == nil || ov.PREdit == nil {
		return out
	}
	e := ov.PREdit
	at := ""
	if !e.UpdatedAt.IsZero() {
		at = "、案を書いたのは " + e.UpdatedAt.Local().Format("01-02 15:04")
	}
	out = append(out, cut("  (案: "+oneLine(e.Author)+at+")", w))
	if !ev.blocked.Moved || ov.PR == nil || !ov.PR.External {
		return out
	}
	out = append(out, "", rule("今の GitHub → 案", w))
	if e.SetTitle {
		for _, s := range wrap(" 題 − "+oneLine(ov.PR.Title), "      ", w) {
			out = append(out, stDel.Render(s))
		}
		for _, s := range wrap(" 題 + "+oneLine(e.Title), "      ", w) {
			out = append(out, stAdd.Render(s))
		}
	}
	if e.SetBody {
		ls, _, _ := app.EditDiff(ov.PR.Body.String(), e.Body.String())
		out = append(out, editDiffLines(ls, w)...)
	}
	return out
}

// editDiffLines draws a body's diff lines, each wrapped to w.
func editDiffLines(ls []readmodel.EditLine, w int) []string {
	var out []string
	for _, l := range ls {
		mark, st := "  ", stDim
		switch l.Op {
		case "+":
			mark, st = "+ ", stAdd
		case "-":
			mark, st = "− ", stDel
		}
		for i, s := range wrap(l.Text.String(), "", max(w-5, 10)) {
			p := "   " + mark
			if i > 0 {
				p = "     "
			}
			if l.Op == " " {
				out = append(out, p+s)
				continue
			}
			out = append(out, st.Render(p+s))
		}
	}
	return out
}

func (ev *editView) key(m *Model, s string) tea.Cmd {
	if ev.busy {
		return nil
	}
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		ev.off++
		return nil
	case "k", "up":
		ev.off = max(ev.off-1, 0)
		return nil
	}
	if ev.blocked != nil {
		if s == "e" && ev.blocked.Moved {
			return m.rewriteOnGitHub()
		}
		return nil
	}
	pv := ev.pv
	switch s {
	case "d":
		ev.full = !ev.full
		ev.off = 0
	case "e":
		return m.openPREdit(pv.ChangeID, pv.AfterTitle.String()+"\n\n"+review.CanonBody(pv.AfterBody.String()),
			editBase{title: pv.BeforeTitle.String(), body: review.CanonBody(pv.BeforeBody.String()),
				setTitle: pv.SetTitle, setBody: pv.SetBody})
	case "x":
		if !pv.HasProposal {
			m.setStatus("捨てる案がありません")
			return nil
		}
		rv, id := m.opt.Review, pv.ChangeID
		if rv == nil {
			return nil
		}
		m.ask("題と本文の書き換えの案を捨てます。よろしいですか (y/N)", func() tea.Cmd {
			return m.write("書き換えの案を捨てました", func(ctx context.Context) error { return rv.DiscardEdit(ctx, me, id) },
				func(m *Model) {
					if ev := viewOf[*editView](m); ev != nil {
						m.drop(ev)
					}
				})
		})
	case "y":
		if ev.reads > 0 {
			m.setStatus(readingAgain)
			return nil
		}
		if pv.Unchanged {
			m.setErr(outbox.ErrEditUnchanged)
			return nil
		}
		ev.busy = true
		m.setStatus("承認しています…")
		p := m.opt.Publish
		return func() tea.Msg {
			_, err := p.ApproveEdit(m.ctx, me, pv)
			return editApprovedMsg{id: pv.ChangeID, err: err}
		}
	}
	return nil
}

// rewriteOnGitHub opens the input of a proposal on GitHub's title and body as the last
// sync copied them (design-ui.md 1.2: the proposal was made before GitHub changed). The
// proposal stays until the input is saved.
func (m *Model) rewriteOnGitHub() tea.Cmd {
	ov := m.ov
	if ov == nil || ov.PR == nil || !ov.PR.External || ov.PREdit == nil {
		m.setStatus("GitHub の題と本文を読み直しています。少し待ってから、もう一度押してください")
		return m.reload()
	}
	if ov.PR.BodyTruncated {
		m.setStatus("GitHub の本文が大きすぎて、書き直せません")
		return nil
	}
	return m.openPREdit(ov.ID, ov.PR.Title.String()+"\n\n"+ov.PR.Body.String(),
		editBase{title: ov.PR.Title.String(), body: ov.PR.Body.String(), setTitle: ov.PREdit.SetTitle, setBody: ov.PREdit.SetBody})
}

// openPREdit opens the input of the proposal of change id's rewrite with initial.
func (m *Model) openPREdit(id, initial string, base editBase) tea.Cmd {
	if m.opt.Review == nil {
		return nil
	}
	return m.openInput(inputState{kind: inPREdit, title: "題と本文を直す (1 行目が題、空行のあとが本文)",
		header:  "書き換えの案 (保存するとあなたの案になり、エージェントは直せません。y で承認するまで GitHub に送りません)",
		initial: initial, change: id, edit: base})
}

// savePREdit writes the proposal the input holds, as the user's (user:tui), and opens the
// screen again: a field back to GitHub's is taken out of the proposal.
func (m *Model) savePREdit(text string) tea.Cmd {
	title, body := splitDescription(text)
	if err := review.ValidateTitle(title); err != nil {
		m.setErr(err)
		return nil
	}
	if err := review.ValidateDescription(body); err != nil {
		m.setErr(err)
		return nil
	}
	base := m.input.edit
	var tp, bp *string
	if title != base.title || base.setTitle {
		tp = &title
	}
	if review.CanonBody(review.NormalizeNL(body)) != base.body || base.setBody {
		bp = &body
	}
	if tp == nil && bp == nil {
		m.input = nil
		m.setStatus("GitHub の題と本文と同じです。案は作りませんでした")
		return nil
	}
	m.input.saving = true
	id, rv := m.input.change, m.opt.Review
	return func() tea.Msg {
		_, err := rv.UpdateDescription(m.ctx, me, id, tp, bp)
		return doneMsg{status: "書き換えの案を書きました (あなたの案です。エージェントは直せません)", err: err, saved: true,
			after: func(m *Model) { m.input = nil },
			then:  func(m *Model) tea.Cmd { return m.prepareEdit() }}
	}
}

func (m *Model) gotEditApproved(msg editApprovedMsg) tea.Cmd {
	if ev := viewOf[*editView](m); ev != nil {
		ev.busy = false
		m.drop(ev)
	}
	switch {
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New(app.ErrChanged.Error() + "。E で開き直してください"))
		return m.reload()
	case msg.err != nil:
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus("承認しました。題と本文を書き換えています…")
	return tea.Batch(m.reload(), m.send())
}

// editing reports whether the latest approval rewrites the pull request's title and body.
func (m *Model) editing() bool {
	return m.ov != nil && len(m.ov.Outbox) > 0 && m.ov.Outbox[0].Approval == string(outbox.ApprovalEdit)
}

// editLine is the overview's line of the proposal of a rewrite (design-ui.md 1.1), "" when
// there is none.
func (m *Model) editLine(w int) string {
	ov := m.ov
	if ov == nil || ov.PREdit == nil || ov.State != "published" {
		return ""
	}
	e := ov.PREdit
	who := oneLine(e.Author)
	if e.AuthorKind == "user" {
		who += "、あなたの案。エージェントは直せません"
	}
	if a := ago(m.opt.Now(), e.UpdatedAt); a != "" {
		who += "、" + a
	}
	s := " ✎ 書き換えの案があります (" + who + ")"
	if e.Stale {
		s += " ・ 案の後に GitHub で変わりました"
	}
	return cut(s+" — E で確かめる", w)
}
