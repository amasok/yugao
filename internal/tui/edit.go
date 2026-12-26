package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The proposal to rewrite a published pull request's title and body (#166,
// openspec/changes/archive/2026-12-15-pr-edit design-ui.md 1.2): the input that writes it
// and the overview's line of it. It is approved as a row of what to send (send.go), which
// shows it whole.

// editBase is what the input of a rewrite (inPREdit) is compared with on saving: GitHub's
// title and body (the body without the markers, CanonBody) and the fields the proposal
// changes now. A field the same as GitHub's is left out of the proposal, but one the
// proposal changes is written (back to GitHub's: taken out).
type editBase struct {
	title, body       string
	setTitle, setBody bool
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

// rewriteOnGitHub opens the input of a proposal on GitHub's title and body as the last
// sync copied them (design-ui.md 1.2: the proposal was made before GitHub changed). The
// proposal stays until the input is saved.
func (m *Model) rewriteOnGitHub() tea.Cmd {
	ov := m.ov
	if ov == nil || ov.PR == nil || !ov.PR.External || ov.PREdit == nil {
		m.setStatus(tEditRereading.In(m.lang))
		return m.reload()
	}
	if ov.PR.BodyTruncated {
		m.setStatus(tEditTooBig.In(m.lang))
		return nil
	}
	return m.openPREdit(ov.ID, ov.PR.Title.String()+"\n\n"+ov.PR.Body.String(),
		editBase{title: ov.PR.Title.String(), body: ov.PR.Body.String(), setTitle: ov.PREdit.SetTitle, setBody: ov.PREdit.SetBody})
}

// firstPREdit opens the input of a rewrite of the title and the body, none being there yet,
// on GitHub's as the last sync copied them.
func (m *Model) firstPREdit() tea.Cmd {
	ov := m.ov
	switch {
	case m.prClosed():
		m.setErr(app.ErrPRNotOpen)
		return nil
	case ov.PR == nil || !ov.PR.External:
		m.setStatus(tEditRereading.In(m.lang))
		return m.reload()
	case ov.PR.BodyTruncated:
		m.setStatus(tEditTooBig.In(m.lang))
		return nil
	}
	return m.openPREdit(ov.ID, ov.PR.Title.String()+"\n\n"+ov.PR.Body.String(),
		editBase{title: ov.PR.Title.String(), body: ov.PR.Body.String()})
}

// openPREdit opens the input of the proposal of change id's rewrite with initial.
func (m *Model) openPREdit(id, initial string, base editBase) tea.Cmd {
	if m.opt.Review == nil {
		return nil
	}
	return m.openInput(inputState{kind: inPREdit, title: tEditInputTitle.In(m.lang),
		header:  tEditInputHeader.In(m.lang),
		initial: initial, change: id, edit: base})
}

// savePREdit writes the proposal the input holds, as the user's (user:tui), and opens what
// to send on it: a field back to GitHub's is taken out of the proposal.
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
		m.setStatus(tEditSame.In(m.lang))
		return nil
	}
	m.input.saving = true
	id, rv, lane, written := m.input.change, m.opt.Review, m.opt.Lane, tEditWritten.In(m.lang)
	at := m.askedHere()
	return func() tea.Msg {
		_, err := rv.SaveDescription(m.ctx, me, lane, id, tp, bp, app.TextsShown{Title: base.title, Body: base.body})
		return doneMsg{status: written, err: err, saved: true,
			after: func(m *Model) { m.input = nil },
			then: func(m *Model) tea.Cmd {
				return m.askedFrom(at, func(m *Model) tea.Cmd { return m.askToSend(sendEditKey, "") })
			}}
	}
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
	l := m.lang
	who := oneLine(e.Author)
	if e.AuthorKind == "user" {
		who += tEditLineYours.In(l)
	}
	if a := ago(l, m.opt.Now(), e.UpdatedAt); a != "" {
		who += tEditLineAgo.F(l, a)
	}
	s := tEditLine.F(l, who)
	if e.Stale {
		s += tEditLineStale.In(l)
	}
	return cut(s+tEditLineCheck.In(l), w)
}
