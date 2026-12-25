package tui

import (
	"context"
	"errors"
	"reflect"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The confirmation screen of an agent's proposal of linking the change to the user's own
// pull request (#169, openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 1 章): B (L before L went forward in the history) opens it on what
// PrepareLink read on GitHub again; y approves (the link is signed and the change synced),
// d discards the proposal, esc goes back. When it does not open, it says why, and d still
// discards the proposal (the way out of a proposal that can never be approved).

// linkView is the screen link_pr (a view, view.go). sendingNow (cross.go) leaves its busy
// out: its approval is a write waited for as one (m.track), and counting it there too would
// change what is said, and when, on the way back to the repositories.
type linkView struct {
	confirmBase
	pv      readmodel.LinkPreview
	reasons []string // the screen did not open: why (none: it opened)
}

// linkProposed reports whether the open change has an agent's proposal of a link waiting.
func (m *Model) linkProposed() bool {
	return m.ov != nil && m.ov.LinkProposal != nil && m.ov.State == "open"
}

// linkLine is the overview's line of an agent's proposal of a link (design-ui.md 1.1), ""
// when there is none.
func (m *Model) linkLine(w int) string {
	if !m.linkProposed() {
		return ""
	}
	p := m.ov.LinkProposal
	return cut(tLinkLine.F(m.lang, p.PRNumber, oneLine(p.Head), oneLine(p.Base), oneLine(p.ProposedBy),
		p.ProposedAt.Local().Format("01/02 15:04")), w)
}

// prepareLink opens the screen link_pr of the open change.
func (m *Model) prepareLink() tea.Cmd {
	if m.opt.Sync == nil {
		return nil
	}
	return m.askConfirm(readmodel.ScreenLink, confirmAsk{})
}

// linkFlow is how the screen of a link goes (confirm_flow.go): never read again in place,
// and its approval is a write waited for (linkView).
func linkFlow() *confirmFlow {
	return &confirmFlow{
		view: reflect.TypeFor[*linkView](), reading: tLinkReading,
		open: func(_ *Model, msg confirmReadMsg, got confirmRead, _ confirmScreen) (confirmScreen, string, error) {
			var lb *app.LinkBlockedError
			switch {
			case errors.As(got.err, &lb):
				return &linkView{reasons: lb.Reasons}, msg.note, nil
			case errors.Is(got.err, app.ErrLinkUnregistered):
				// Not to be fixed by waiting: the screen says why, and d discards.
				return &linkView{reasons: []string{termsafe.ErrorText(got.err).String()}}, msg.note, nil
			case got.err != nil:
				return nil, "", got.err
			}
			return &linkView{pv: got.screen.(readmodel.LinkPreview)}, msg.note, nil
		},
		failed: func(m *Model, _ confirmScreen, err error) tea.Cmd {
			if errors.Is(err, context.Canceled) {
				m.status = ""
				return nil
			}
			// Offline, GitHub's limit, a proposal gone: said only, not a reason to discard.
			m.setErr(err)
			return m.reload()
		},
		refuse: func(_ *Model, v confirmScreen) bool { return v.(*linkView).reasons != nil },
		approve: func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error) {
			pv, sy := v.(*linkView).pv, m.opt.Sync
			return func(ctx context.Context) (readmodel.SyncResult, error) { return sy.ApproveLink(ctx, me, pv) }
		},
		tracked: true,
		ended:   linkEnded,
	}
}

func (lv *linkView) title(m *Model) string {
	if lv.reasons != nil {
		where := ""
		if m.ov != nil && m.ov.LinkProposal != nil {
			where = " " + gl().Rule + " PR #" + itoa(m.ov.LinkProposal.PRNumber)
		}
		return tLinkTitleNo.F(m.lang, where)
	}
	return tLinkTitle.F(m.lang, oneLine(lv.pv.Repo), lv.pv.Number)
}

func (lv *linkView) keys(m *Model) string {
	if lv.reasons != nil {
		return tLinkKeysNo.In(m.lang)
	}
	return tLinkKeys.In(m.lang)
}

func (*linkView) help(m *Model) []string { return helpOf(m, tLinkHelp) }

func (lv *linkView) lines(m *Model, w, room int) []string {
	return scrolled(lv.all(m, w), &lv.off, room)
}

// all are the screen's lines, unscrolled.
func (lv *linkView) all(m *Model, w int) []string {
	if lv.reasons != nil {
		return lv.blockedLines(m, w)
	}
	pv, l := lv.pv, m.lang
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	var out []string
	out = append(out, cut(label(tLinkRepo.In(l), oneLine(pv.Repo)), w))
	// Wrapped, not cut: the whole title is what y approves.
	out = append(out, wrap(label("PR", tLinkPR.F(l, pv.Number, oneLine(pv.Title))), "            ", w)...)
	out = append(out, cut(label(tLinkBranch.In(l), oneLine(pv.Head)+own(" → ")+oneLine(pv.Base)), w))
	out = append(out, cut(label("head", tLinkHeadNow.F(l, shortOID(pv.HeadOID))), w))
	if pv.Pushed {
		out = append(out, stWarn.Render(cut(label("", tLinkPushed.F(l, shortOID(pv.ProposedOID))), w)))
	}
	author := oneLine(pv.Author)
	if author == "" {
		author = tLinkUnknown.In(l)
	}
	out = append(out, cut(label(tLinkAuthor.In(l), tLinkAuthorLine.F(l, author, oneLine(pv.Viewer))), w))
	out = append(out, cut(label(tLinkProposal.In(l), tLinkProposedBy.F(l, oneLine(pv.ProposedBy), pv.ProposedAt.Local().Format("2006-01-02 15:04"))), w))
	if pv.Undone {
		out = append(out, stWarn.Render(cut(label("", tLinkUndone.In(l)), w)))
	}
	out = append(out, "")
	out = append(out, wrap(tLinkNothingSent.F(l, pv.Number), "  ", w)...)
	return out
}

// blockedLines are the screen's lines when it did not open: why, and the way out.
func (lv *linkView) blockedLines(m *Model, w int) []string {
	var out []string
	l := m.lang
	for _, r := range lv.reasons {
		out = append(out, wrap(tLinkReason.F(l, termsafe.String(r)), "  ", w)...)
	}
	if p := m.ov; p != nil && p.LinkProposal != nil {
		lp := p.LinkProposal
		out = append(out, cut(tLinkWas.F(l, lp.PRNumber, oneLine(lp.Head), oneLine(lp.Base), oneLine(lp.ProposedBy)), w))
	}
	out = append(out, "")
	// The way out of a proposal that does not open (a send held or failed, a pull request
	// changed or closed): while it waits, neither P nor L's search opens.
	out = append(out, wrap(tLinkWayOut.In(l), "  ", w)...)
	return out
}

func (lv *linkView) key(m *Model, s string) tea.Cmd {
	if lv.busy || m.confirmHeld(s, "y", "d") {
		return nil // (held: late_screen.go)
	}
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		lv.off++
		return nil
	case "k", "up":
		lv.off = max(lv.off-1, 0)
		return nil
	case "d":
		return m.discardLink(lv)
	case "B":
		// The proposal does not open: the head's pull requests, to choose one of.
		if lv.reasons == nil || m.opt.Sync == nil || m.ov == nil {
			return nil
		}
		m.pop()
		return m.findLink()
	case "y":
		return m.confirmYes(lv)
	}
	return nil
}

// discardLink asks, then discards the open change's proposal of a link.
func (m *Model) discardLink(lv *linkView) tea.Cmd {
	if m.opt.Sync == nil || m.ov == nil {
		return nil
	}
	id, sy := m.ov.ID, m.opt.Sync
	m.ask(tLinkDiscardAsk.In(m.lang), func() tea.Cmd {
		return m.write(tLinkDiscarded.In(m.lang), func(ctx context.Context) error { return sy.DiscardLinkProposal(ctx, me, id) },
			func(m *Model) { m.drop(lv) })
	})
	return nil
}

func linkEnded(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd {
	if v != nil {
		m.drop(v)
	}
	var ls *app.LinkedSyncError
	switch {
	case msg.err == nil:
	case errors.As(msg.err, &ls):
		// Linked; the sync after it failed: as after L.
		return tea.Batch(m.gotSync(syncMsg{id: msg.id, err: ls.Err, manual: true}), m.reload())
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New(tLinkChanged.In(m.lang)))
		return m.reload()
	default:
		// Refused before anything was written.
		m.setErr(msg.err)
		return m.reload()
	}
	return tea.Batch(m.gotSync(syncMsg{id: msg.id, res: msg.res, manual: true}), m.reload())
}
