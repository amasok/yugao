package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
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
	stale   bool                  // the title and body's screen was opened from it (c): read again once back
	off     int
}

type (
	editPrepMsg struct {
		id  string
		pv  readmodel.EditPreview
		err error
		// note is what to say once it opened; reread: asked for by a screen open then, which
		// does not open again when it was closed meanwhile. Else at is where it was asked for
		// (late_screen.go).
		note   string
		reread bool
		at     *asked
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

// prepareEdit opens (or reads again) the screen of a rewrite of the open change; note is
// said once it opened.
func (m *Model) prepareEdit(note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	ev := viewOf[*editView](m)
	// Not on show, it is under the group's screen: the item's is opened anew.
	reread := ev != nil && (m.top() == view(ev) || ev.stale)
	if reread {
		ev.reads++
	}
	id, p := m.ov.ID, m.opt.Publish
	m.setStatus(tEditReading.In(m.lang))
	at := askedFor[*editView](m)
	return func() tea.Msg {
		pv, err := p.PrepareEdit(m.ctx, me, id)
		return editPrepMsg{id: id, pv: pv, err: err, note: note, reread: reread, at: at}
	}
}

func (m *Model) gotEditPrep(msg editPrepMsg) tea.Cmd {
	old := confirmOn[*editView](m, msg.id)
	reread := msg.reread || msg.at == nil && old != nil
	switch {
	case !reread && msg.id != m.changeID:
		m.notOpened(msg.at)
		return nil
	case reread && old == nil:
		return m.reload() // closed meanwhile
	case reread && (old.stale || msg.reread && old.reads == 0):
		// Under the title and body's screen (c), and read again once back from it.
		if msg.reread {
			old.reads = max(old.reads-1, 0)
		}
		return m.reload()
	}
	ev := &editView{pv: msg.pv}
	var eb *app.EditBlockedError
	switch {
	case errors.As(msg.err, &eb):
		ev = &editView{blocked: eb}
	case msg.err != nil:
		if reread {
			m.drop(old)
		}
		m.setErr(msg.err)
		return m.reload()
	}
	if reread {
		ev.reads = max(old.reads-1, 0) // another read again still on its way
		m.swap(old, ev, msg.note == "" && ev.blocked == nil && reflect.DeepEqual(ev.pv, old.pv))
		m.noteStatus(msg.note)
		return m.reload()
	}
	return m.openLate(msg.at, func(at *asked) tea.Cmd {
		reopen(m, confirmOn[*editView](m, msg.id), ev)
		m.opened(at, ev)
		m.noteStatus(msg.note)
		return m.reload()
	})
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
		return tEditTitleBlocked.F(m.lang, where)
	case ev.pv.Reapprove:
		return tEditTitleAgain.F(m.lang, where)
	}
	return tEditTitle.F(m.lang, where)
}

func (ev *editView) keys(m *Model) string {
	switch {
	case ev.blocked != nil && ev.blocked.Moved:
		return tEditKeysMoved.In(m.lang)
	case ev.blocked != nil:
		return "" // only esc back (K3): "? all keys" alone
	}
	return tEditKeys.In(m.lang)
}

func (*editView) help(m *Model) []string { return helpOf(m, tEditHelp) }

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
	pv, l := ev.pv, m.lang
	label := func(k, v string) string { return " " + fit(k, 8) + " " + v }
	var out []string
	who := tEditNoProposal.In(l)
	if pv.HasProposal {
		who = oneLine(pv.ProposedBy) + " (" + pv.ProposedAt.Local().Format("01-02 15:04") + ")"
		if pv.ProposerKind == "user" {
			who += tEditYours.In(l)
		}
	}
	out = append(out, cut(label(tEditProposal.In(l), who), w))
	read := ""
	if !pv.ReadAt.IsZero() {
		read = tEditReadAt.F(l, pv.ReadAt.Local().Format("15:04:05"))
	}
	out = append(out, cut(label("GitHub", tEditAs.F(l, oneLine(pv.Viewer), read)), w))
	for _, n := range pv.Warnings {
		out = append(out, wrap(stWarn.Render("⚠ "+n.String()), "   ", w)...)
	}
	out = append(out, "")
	if pv.SetTitle {
		out = append(out, label(tEditTitleLabel.In(l), tEditRewrite.In(l)))
		// Wrapped, not cut: the whole title is what y approves.
		for _, s := range wrap("   − "+oneLine(pv.BeforeTitle), "     ", w) {
			out = append(out, stDel.Render(s))
		}
		for _, s := range wrap("   + "+oneLine(pv.AfterTitle), "     ", w) {
			out = append(out, stAdd.Render(s))
		}
	} else {
		const pad = "            "
		kept := wrap(label(tEditTitleLabel.In(l), tEditKeep.F(l, oneLine(pv.BeforeTitle))), pad, w)
		kept[0] = strings.TrimPrefix(kept[0], pad) // (the lines after the first are under it)
		out = append(out, kept...)
	}
	out = append(out, "")
	if notes := readmodel.BodyNotes(pv.BodyThreads); len(notes) > 0 {
		// Before the body, which may be long, as on the screen to publish.
		out = append(append(out, confirmNoteLines(l, notes, pv.BodyThreads, w)...), "")
	}
	switch {
	case ev.full:
		out = append(out, rule(tEditBodyWhole.In(l), w))
		out = append(out, wrap(pv.AfterBody.String(), "   ", w)...)
	case pv.SetBody:
		out = append(out, rule(tEditBodyRule.F(l, pv.Added, pv.Removed), w))
		out = append(out, editDiffLines(pv.BodyDiff, w)...)
	default:
		out = append(out, label(tEditBodyLabel.In(l), tEditBodyKeep.In(l)))
	}
	out = append(out, "")
	if pv.SetBody && pv.Markers > 0 {
		out = append(out, cut(tEditMarkers.N(l, pv.Markers, pv.Markers), w))
	}
	if pv.SetBody && pv.CRLF {
		out = append(out, cut(tEditCRLF.In(l), w))
	}
	if pv.Unchanged {
		out = append(out, cut(tEditUnchanged.In(l), w))
	}
	return out
}

// blockedLines are the screen's lines when it did not open: why, and the proposal
// against GitHub's text as the last sync copied it.
func (ev *editView) blockedLines(m *Model, w int) []string {
	var out []string
	l := m.lang
	for _, r := range ev.blocked.Reasons {
		out = append(out, wrap(tEditReason.F(l, termsafe.String(r)), "  ", w)...)
	}
	ov := m.ov
	if ov == nil || ov.PREdit == nil {
		return out
	}
	e := ov.PREdit
	at := ""
	if !e.UpdatedAt.IsZero() {
		at = tEditProposedAt.F(l, e.UpdatedAt.Local().Format("01-02 15:04"))
	}
	out = append(out, cut(tEditProposedBy.F(l, oneLine(e.Author), at), w))
	if !ev.blocked.Moved || ov.PR == nil || !ov.PR.External {
		return out
	}
	out = append(out, "", rule(tEditNowToProp.In(l), w))
	if e.SetTitle {
		for _, s := range wrap(tEditTitleDel.F(l, oneLine(ov.PR.Title)), "      ", w) {
			out = append(out, stDel.Render(s))
		}
		for _, s := range wrap(tEditTitleAdd.F(l, oneLine(e.Title)), "      ", w) {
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
	if m.confirmHeld(s, "y", "x") {
		return nil // (late_screen.go)
	}
	pv := ev.pv
	if ev.rereading() && (s == "e" || s == "c" || s == "x") {
		// The proposal shown may not be the one there now: accepted on c's screen, say.
		m.setStatus(tBodyReading.In(m.lang))
		return nil
	}
	switch s {
	case "d":
		ev.full = !ev.full
		ev.off = 0
	case "c":
		ev.stale = true
		m.openBody("")
	case "e":
		return m.openPREdit(pv.ChangeID, pv.AfterTitle.String()+"\n\n"+review.CanonBody(pv.AfterBody.String()),
			editBase{title: pv.BeforeTitle.String(), body: review.CanonBody(pv.BeforeBody.String()),
				setTitle: pv.SetTitle, setBody: pv.SetBody})
	case "x":
		if !pv.HasProposal {
			m.setStatus(tEditNoDiscard.In(m.lang))
			return nil
		}
		rv, id := m.opt.Review, pv.ChangeID
		if rv == nil {
			return nil
		}
		m.ask(tEditDiscardAsk.In(m.lang), func() tea.Cmd {
			return m.write(tEditDiscarded.In(m.lang), func(ctx context.Context) error { return rv.DiscardEdit(ctx, me, id) },
				func(m *Model) {
					if ev := viewOf[*editView](m); ev != nil {
						m.drop(ev)
					}
				})
		})
	case "y":
		if ev.rereading() {
			m.setStatus(tReadingAgain.In(m.lang))
			return nil
		}
		if pv.Unchanged {
			m.setErr(outbox.ErrEditUnchanged)
			return nil
		}
		return m.askUnresolved(pv.BodyThreads, ev, func() tea.Cmd { return ev.approve(m) })
	}
	return nil
}

// approve approves the rewrite the screen shows, and sends it.
func (ev *editView) approve(m *Model) tea.Cmd {
	pv, p := ev.pv, m.opt.Publish
	ev.busy = true
	m.setStatus(tApproving.In(m.lang))
	return func() tea.Msg {
		_, err := p.ApproveEdit(m.ctx, me, pv)
		return editApprovedMsg{id: pv.ChangeID, err: err}
	}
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

// openPREdit opens the input of the proposal of change id's rewrite with initial.
func (m *Model) openPREdit(id, initial string, base editBase) tea.Cmd {
	if m.opt.Review == nil {
		return nil
	}
	return m.openInput(inputState{kind: inPREdit, title: tEditInputTitle.In(m.lang),
		header:  tEditInputHeader.In(m.lang),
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
		m.setStatus(tEditSame.In(m.lang))
		return nil
	}
	m.input.saving = true
	id, rv, lane, written := m.input.change, m.opt.Review, m.opt.Lane, tEditWritten.In(m.lang)
	at := m.askedHere()
	return func() tea.Msg {
		_, err := rv.UpdateDescription(m.ctx, me, lane, id, tp, bp)
		return doneMsg{status: written, err: err, saved: true,
			after: func(m *Model) { m.input = nil },
			then: func(m *Model) tea.Cmd {
				return m.askedFrom(at, func(m *Model) tea.Cmd { return m.prepareEdit("") })
			}}
	}
}

func (m *Model) gotEditApproved(msg editApprovedMsg) tea.Cmd {
	if ev := confirmOn[*editView](m, msg.id); ev != nil {
		ev.busy = false
		m.drop(ev)
	}
	switch {
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New(tEditChanged.F(m.lang, i18n.Message(m.lang, app.ErrChanged))))
		return m.reload()
	case msg.err != nil:
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus(tEditApproved.In(m.lang))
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
