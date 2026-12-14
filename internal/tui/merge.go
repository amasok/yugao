package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to merge the pull request (openspec/changes/archive/2026-12-04-review-response design.md 5.5):
// it opens only when what the sync it runs reads says the pull request may be merged, and
// keeps what GitHub gave in memory; 1/2/3 choose the method, y approves and sends.

// mergeView is the screen to merge (a view, view.go).
type mergeView struct {
	pv   readmodel.MergePreview
	busy bool // approving
	off  int
}

type (
	mergePrepMsg struct {
		id  string
		pv  readmodel.MergePreview
		err error
	}
	mergeApprovedMsg struct {
		id  string
		err error
	}
)

// mergeMethods are the keys of the methods, in the order the screen shows them.
var mergeMethods = []struct{ key, method, word string }{
	{"1", outbox.MethodMerge, "merge commit"},
	{"2", outbox.MethodSquash, "squash"},
	{"3", outbox.MethodRebase, "rebase"},
}

// prepareMerge opens the screen to merge of the open change.
func (m *Model) prepareMerge() tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	id, p := m.ov.ID, m.opt.Publish
	m.setStatus("GitHub から取り込んでいます…")
	return func() tea.Msg {
		pv, err := p.PrepareMerge(m.ctx, me, id)
		return mergePrepMsg{id: id, pv: pv, err: err}
	}
}

func (m *Model) gotMergePrep(msg mergePrepMsg) tea.Cmd {
	if msg.id != m.changeID {
		return nil
	}
	if msg.err != nil {
		if onTop[*mergeView](m) {
			m.pop()
		}
		m.setErr(msg.err)
		return m.reload()
	}
	if onTop[*mergeView](m) {
		m.stack[len(m.stack)-1] = &mergeView{pv: msg.pv} // read again: the screen starts over
	} else {
		m.pushView(&mergeView{pv: msg.pv})
	}
	m.status = ""
	return m.reload()
}

func (ms *mergeView) title(*Model) string {
	pv := ms.pv
	if pv.Reapprove {
		return "merge (承認し直す) ─ " + pv.Repo + " PR #" + itoa(pv.Number) + "  " + pv.Head + " → " + pv.Base
	}
	return "merge ─ " + pv.Repo + " PR #" + itoa(pv.Number) + "  " + pv.Head + " → " + pv.Base
}

func (*mergeView) keys(*Model) string {
	return "y 承認して merge する  1/2/3 方法  esc やめる"
}

func (*mergeView) help(*Model) []string {
	return []string{" merge    y 承認して merge する  1/2/3 方法 (merge commit・squash・rebase)  j/k スクロール  esc やめる"}
}

func (ms *mergeView) lines(_ *Model, w, room int) []string {
	return scrolled(ms.all(w), &ms.off, room)
}

// all are the screen's lines, unscrolled.
func (ms *mergeView) all(w int) []string {
	pv := ms.pv
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	out := []string{
		label("GitHub", "@"+pv.Viewer+" として merge する"),
		label("head", shortOID(pv.HeadOID)+" (GitHub と手元が同じ。この head のときだけ merge します)"),
		label("base", pv.Base+" ("+pv.BaseRepo+")"),
	}
	review := decisionWord(pv.ReviewDecision)
	if review == "" {
		review = "判定なし"
	}
	if len(pv.Approvers) > 0 {
		var who []string
		for _, a := range pv.Approvers {
			who = append(who, "○ github:"+a)
		}
		review += " (" + strings.Join(who, "、") + ")"
	}
	judge := "merge できる"
	if pv.MergeState != "" {
		judge += " (" + pv.MergeState + ")"
	}
	out = append(out, cut(label("レビュー", review+"    CI "+ciWords(readmodel.PRChecks{State: pv.ChecksState, Failing: termsafe.TextsOf(pv.FailedChecks)})+
		"    "+judge), w))
	var methods []string
	for _, x := range mergeMethods {
		if !pv.Allows(x.method) {
			continue
		}
		mark := "( )"
		if pv.Method == x.method {
			mark = "(●)"
		}
		methods = append(methods, mark+" "+x.word)
	}
	out = append(out, spread(label("方法", strings.Join(methods, "   ")), "(1・2・3 で選ぶ) ", w))
	notes := append([]string{}, pv.Warnings...)
	if len(notes)+len(pv.Notes) > 0 {
		out = append(out, rule("注意", w))
		for _, n := range notes {
			out = append(out, wrap(stWarn.Render("⚠ "+n), "   ", w)...)
		}
		for _, n := range pv.Notes {
			out = append(out, wrap(n, "   ", w)...)
		}
	}
	return out
}

func (ms *mergeView) key(m *Model, s string) tea.Cmd {
	if ms.busy {
		return nil
	}
	switch s {
	case "esc", "q":
		m.pop()
		m.setStatus("やめました")
		return nil
	case "j", "down":
		ms.off++
	case "k", "up":
		ms.off = max(ms.off-1, 0)
	case "1", "2", "3":
		for _, x := range mergeMethods {
			if x.key != s {
				continue
			}
			if !ms.pv.Allows(x.method) {
				m.setStatus(x.word + " はこのリポジトリで許されていません")
				return nil
			}
			ms.pv.Method = x.method
		}
	case "y":
		pv := ms.pv
		ms.busy = true
		m.setStatus("承認しています…")
		p := m.opt.Publish
		return func() tea.Msg {
			_, err := p.ApproveMerge(m.ctx, me, pv)
			return mergeApprovedMsg{id: pv.ChangeID, err: err}
		}
	}
	return nil
}

func (m *Model) gotMergeApproved(msg mergeApprovedMsg) tea.Cmd {
	if ms := viewOf[*mergeView](m); ms != nil {
		ms.busy = false
		m.drop(ms)
	}
	switch {
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New(app.ErrChanged.Error() + "。M で開き直してください"))
		return m.reload()
	case msg.err != nil:
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus("承認しました。merge しています…")
	return tea.Batch(m.reload(), m.send())
}

// merging reports whether the latest approval merges the pull request.
func (m *Model) merging() bool {
	return m.ov != nil && len(m.ov.Outbox) > 0 && m.ov.Outbox[0].Approval == string(outbox.ApprovalMerge)
}

// stuckFor is stuck for a screen's again (openspec/changes/archive/2026-12-15-pr-edit design.md 4.5): a held
// or failed rewrite (edit_pr) is approved again only on the rewrite's screen (edit), and
// another approval's only on the others'.
func (m *Model) stuckFor(edit bool) bool {
	if !m.stuck() {
		return false
	}
	return (m.ov.Outbox[0].Approval == string(outbox.ApprovalEdit)) == edit
}
