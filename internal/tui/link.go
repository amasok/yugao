package tui

import (
	"context"
	"errors"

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

// linkView is the screen link_pr (a view, view.go).
type linkView struct {
	pv      readmodel.LinkPreview
	reasons []string // the screen did not open: why (none: it opened)
	busy    bool     // approving
	off     int
}

type (
	linkPrepMsg struct {
		id  string
		pv  readmodel.LinkPreview
		err error
	}
	linkApprovedMsg struct {
		id  string
		res readmodel.SyncResult
		err error
	}
)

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
	return cut(" 取り込みの案: PR #"+itoa(p.PRNumber)+" ("+oneLine(p.Head)+" → "+oneLine(p.Base)+"・"+oneLine(p.ProposedBy)+"・"+
		p.ProposedAt.Local().Format("01/02 15:04")+")  B で確かめる", w)
}

// prepareLink opens the screen link_pr of the open change.
func (m *Model) prepareLink() tea.Cmd {
	if m.opt.Sync == nil || m.ov == nil {
		return nil
	}
	id, sy := m.ov.ID, m.opt.Sync
	m.setStatus("PR を読んでいます…")
	return func() tea.Msg {
		pv, err := sy.PrepareLink(m.ctx, me, id)
		return linkPrepMsg{id: id, pv: pv, err: err}
	}
}

func (m *Model) gotLinkPrep(msg linkPrepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	old := viewOf[*linkView](m)
	var lb *app.LinkBlockedError
	switch {
	case errors.As(msg.err, &lb):
		reopen(m, old, &linkView{reasons: lb.Reasons})
		m.status = ""
	case errors.Is(msg.err, app.ErrLinkUnregistered):
		// Not to be fixed by waiting: the screen says why, and d discards.
		reopen(m, old, &linkView{reasons: []string{termsafe.ErrorText(msg.err).String()}})
		m.status = ""
	case errors.Is(msg.err, context.Canceled):
		m.status = ""
	case msg.err != nil:
		// Offline, GitHub's limit, a proposal gone: said only, not a reason to discard.
		if old != nil {
			m.drop(old)
		}
		m.setErr(msg.err)
		return m.reload()
	default:
		reopen(m, old, &linkView{pv: msg.pv})
		m.status = ""
	}
	return nil
}

func (lv *linkView) title(m *Model) string {
	if lv.reasons != nil {
		where := ""
		if m.ov != nil && m.ov.LinkProposal != nil {
			where = " ─ PR #" + itoa(m.ov.LinkProposal.PRNumber)
		}
		return "PR を取り込めません (link_pr)" + where
	}
	return "PR を取り込む (link_pr) ─ " + oneLine(lv.pv.Repo) + " #" + itoa(lv.pv.Number)
}

func (lv *linkView) keys(*Model) string {
	if lv.reasons != nil {
		return "d 案を捨てる  esc 戻る"
	}
	return "y 承認して結ぶ  d 案を捨てる  j/k スクロール  esc 戻る"
}

func (*linkView) help(*Model) []string {
	return []string{
		" 取り込み   y 承認して結ぶ (GitHub には何も送りません)  d 案を捨てる  j/k スクロール  esc 戻る",
	}
}

func (lv *linkView) lines(m *Model, w, room int) []string {
	return scrolled(lv.all(m, w), &lv.off, room)
}

// all are the screen's lines, unscrolled.
func (lv *linkView) all(m *Model, w int) []string {
	if lv.reasons != nil {
		return lv.blockedLines(m, w)
	}
	pv := lv.pv
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	var out []string
	out = append(out, cut(label("リポジトリ", oneLine(pv.Repo)), w))
	// Wrapped, not cut: the whole title is what y approves.
	out = append(out, wrap(label("PR", "#"+itoa(pv.Number)+"「"+oneLine(pv.Title)+"」"), "            ", w)...)
	out = append(out, cut(label("ブランチ", oneLine(pv.Head)+" → "+oneLine(pv.Base)), w))
	out = append(out, cut(label("head", shortOID(pv.HeadOID)+" (GitHub の今)"), w))
	if pv.Pushed {
		out = append(out, stWarn.Render(cut(label("", "! 案の後に push されています (案 "+shortOID(pv.ProposedOID)+")"), w)))
	}
	author := oneLine(pv.Author)
	if author == "" {
		author = "(分かりません)"
	}
	out = append(out, cut(label("作った人", author+" (あなた: "+oneLine(pv.Viewer)+")"), w))
	out = append(out, cut(label("案", oneLine(pv.ProposedBy)+"・"+pv.ProposedAt.Local().Format("2006-01-02 15:04")), w))
	out = append(out, "")
	out = append(out, wrap(" GitHub には何も送りません。この変更と PR #"+itoa(pv.Number)+" を結び (署名)、すぐ取り込みます。", "  ", w)...)
	return out
}

// blockedLines are the screen's lines when it did not open: why, and the way out.
func (lv *linkView) blockedLines(m *Model, w int) []string {
	var out []string
	for _, r := range lv.reasons {
		out = append(out, wrap("・"+termsafe.String(r), "  ", w)...)
	}
	if p := m.ov; p != nil && p.LinkProposal != nil {
		lp := p.LinkProposal
		out = append(out, cut("  (案: PR #"+itoa(lp.PRNumber)+" "+oneLine(lp.Head)+" → "+oneLine(lp.Base)+"・"+oneLine(lp.ProposedBy)+")", w))
	}
	out = append(out, "")
	// The way out of a proposal that does not open (a send held or failed, a pull request
	// changed or closed): while it waits, neither P nor L's search opens.
	out = append(out, wrap(" d で案を捨てると、この変更は開いたまま残り、P で PR を出す・B で PR を探して結ぶ画面に戻れます。", "  ", w)...)
	return out
}

func (lv *linkView) key(m *Model, s string) tea.Cmd {
	if lv.busy {
		return nil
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
	case "y":
		if lv.reasons != nil {
			return nil
		}
		lv.busy = true
		m.setStatus("承認しています…")
		pv, sy := lv.pv, m.opt.Sync
		return m.track(func() tea.Msg {
			res, err := sy.ApproveLink(m.ctx, me, pv)
			return linkApprovedMsg{id: pv.ChangeID, res: res, err: err}
		})
	}
	return nil
}

// discardLink asks, then discards the open change's proposal of a link.
func (m *Model) discardLink(lv *linkView) tea.Cmd {
	if m.opt.Sync == nil || m.ov == nil {
		return nil
	}
	id, sy := m.ov.ID, m.opt.Sync
	m.ask("取り込みの案を捨てます。変更は開いたまま残ります (y/N)", func() tea.Cmd {
		return m.write("取り込みの案を捨てました", func(ctx context.Context) error { return sy.DiscardLinkProposal(ctx, me, id) },
			func(m *Model) { m.drop(lv) })
	})
	return nil
}

func (m *Model) gotLinkApproved(msg linkApprovedMsg) tea.Cmd {
	if lv := viewOf[*linkView](m); lv != nil {
		lv.busy = false
		m.drop(lv)
	}
	var ls *app.LinkedSyncError
	switch {
	case msg.err == nil:
	case errors.As(msg.err, &ls):
		// Linked; the sync after it failed: as after L.
		return tea.Batch(m.gotSync(syncMsg{id: msg.id, err: ls.Err, manual: true}), m.reload())
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New("PR が画面を開いた後に変わりました。B で開き直してください"))
		return m.reload()
	default:
		// Refused before anything was written.
		m.setErr(msg.err)
		return m.reload()
	}
	return tea.Batch(m.gotSync(syncMsg{id: msg.id, res: msg.res, manual: true}), m.reload())
}
