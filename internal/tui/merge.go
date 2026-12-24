package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The screen to merge the pull request (openspec/changes/archive/2026-12-04-review-response design.md 5.5):
// it opens only when what the sync it runs reads says the pull request may be merged, and
// keeps what GitHub gave in memory; 1/2/3 choose the method, y approves and sends.

// mergeView is the screen to merge (a view, view.go).
type mergeView struct {
	pv   readmodel.MergePreview
	busy bool // approving
	off  int
	// The cleanup's part (merge_cleanup.go): why pv has none, the row under the cursor (-1
	// none), and whether to scroll to it.
	cleanErr error
	cur      int
	follow   bool
}

type (
	mergePrepMsg struct {
		prepAsk
		late.Reply[changeTicket, mergeRead]
	}
	mergeRead struct {
		pv  readmodel.MergePreview
		err error
		// cleanErr is why what may be cleaned up was not read: the merge goes on without.
		cleanErr error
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
	m.setStatus(tPullingGitHub.In(m.lang))
	ask := prepAsk{id: id, at: askedFor[*mergeView](m)}
	return func() tea.Msg {
		pv, err := p.PrepareMerge(m.ctx, me, id)
		got := mergeRead{pv: pv, err: err}
		if err == nil {
			got.pv.Cleanup, got.cleanErr = m.prepareClean(m.ctx, pv)
		}
		return mergePrepMsg{prepAsk: ask, Reply: late.Of(ask.ticket(), got)}
	}
}

func (m *Model) gotMergePrep(msg mergePrepMsg) tea.Cmd {
	got, ok := msg.Take(m.changeSlot())
	if !ok {
		m.notOpened(msg.at)
		return nil
	}
	if got.err != nil {
		m.setErr(got.err)
		return m.reload()
	}
	return m.openLate(msg.at, func(at *asked) tea.Cmd {
		ms := &mergeView{pv: got.pv, cleanErr: got.cleanErr}
		ms.firstClean()
		reopen(m, confirmOn[*mergeView](m, msg.id), ms)
		m.opened(at, ms)
		m.status = ""
		return m.reload()
	})
}

func (ms *mergeView) title(m *Model) string {
	pv := ms.pv
	head := own("merge ─ ")
	if pv.Reapprove {
		head = tMergeTitleAgain.In(m.lang)
	}
	head += pv.Repo + " PR #" + itoa(pv.Number)
	what := "  " + pv.Head + own(" → ") + pv.Base
	// Where what it shows comes from, when the line has the room (the lane goes after it).
	if whole := what + tMergeTitleRead.In(m.lang); cellWidth(m.laneTitle(ms, head+whole))+2 <= m.width {
		what = whole
	}
	return head + stDim.Render(what)
}

func (ms *mergeView) keys(m *Model) string {
	if ms.pv.Cleanup.Any() {
		return tMergeKeysClean.In(m.lang)
	}
	return tMergeKeys.In(m.lang)
}

func (*mergeView) help(m *Model) []string { return helpOf(m, tMergeHelp) }

func (ms *mergeView) lines(m *Model, w, room int) []string {
	all, at := ms.all(m.lang, w)
	if ms.follow && at >= 0 {
		ms.off, ms.follow = scrollSpan(ms.off, at, at+1, room, len(all)), false
	}
	return scrolled(all, &ms.off, room)
}

// all are the screen's lines, unscrolled, and the line of the cleanup's row under the
// cursor (-1 none).
func (ms *mergeView) all(l i18n.Lang, w int) ([]string, int) {
	pv := ms.pv
	label := func(k, v string) string { return " " + stDim.Render(fit(k, 10)) + " " + cut(v, w-12) }
	out := []string{
		label("GitHub", tMergeAs.F(l, pv.Viewer)),
		label("head", shortOID(pv.HeadOID)+" "+stDim.Render(tMergeHead.In(l))),
		label("base", pv.Base+" ("+pv.BaseRepo+")"),
	}
	review := decisionWord(l, pv.ReviewDecision)
	if review == "" {
		review = tMergeNoDecision.In(l)
	}
	if len(pv.Approvers) > 0 {
		var who []string
		for _, a := range pv.Approvers {
			who = append(who, "✓ github:"+a)
		}
		review += " (" + strings.Join(who, tMergeWhoSep.In(l)) + ")"
	}
	// Green is what is as it should be, and nothing else.
	good := func(ok bool, s string) string {
		if ok {
			return stAdd.Render(s)
		}
		return s
	}
	judge := tMergeCan.In(l)
	if pv.MergeState != "" {
		judge += " (" + pv.MergeState + ")"
	}
	ci := ciWords(l, readmodel.PRChecks{State: pv.ChecksState, Failing: termsafe.TextsOf(pv.FailedChecks)})
	out = append(out, label(tMergeReview.In(l), good(pv.ReviewDecision == "APPROVED", review)+stDim.Render("    CI ")+
		good(pv.ChecksState == "SUCCESS", ci)+"    "+good(pv.MergeState == "" || pv.MergeState == "CLEAN" || pv.MergeState == "HAS_HOOKS", judge)))
	var methods []string
	for _, x := range mergeMethods {
		if !pv.Allows(x.method) {
			continue
		}
		if pv.Method == x.method {
			methods = append(methods, stTreeFocus.Render("("+gl().New+") "+x.word))
			continue
		}
		methods = append(methods, "( ) "+x.word)
	}
	out = append(out, label(tMergeMethod.In(l), strings.Join(methods, "   ")+stDim.Render("        "+tMergeChoose.In(l))))
	clean, at := ms.cleanLines(l, w)
	if at >= 0 {
		at += len(out)
	}
	out = append(out, clean...)
	notes := append(ms.cleanNotes(l), pv.Notes...)
	if len(pv.Warnings)+len(notes) > 0 {
		out = append(out, rule(tPubNotesRule.In(l), w))
		for _, n := range pv.Warnings {
			out = append(out, wrap(stWarn.Render("⚠ "+n), "   ", w)...)
		}
		for _, n := range notes {
			out = append(out, wrap(stDim.Render(n), "   ", w)...)
		}
	}
	return out, at
}

func (ms *mergeView) key(m *Model, s string) tea.Cmd {
	if ms.busy || m.confirmHeld(s, "y", "1", "2", "3", "space", " ") {
		return nil // (held: late_screen.go)
	}
	switch s {
	case "esc", "q":
		m.pop()
		m.setStatus(tCancelled.In(m.lang))
		return nil
	case "j", "down":
		// The cleanup's rows first, then the screen's lines past them.
		if !ms.moveClean(1) {
			ms.off++
		}
	case "k", "up":
		if !ms.moveClean(-1) {
			ms.off = max(ms.off-1, 0)
		}
	case "space", " ":
		if !ms.pv.Cleanup.Selectable(ms.cur) {
			if ms.pv.Cleanup.Any() {
				m.setStatus(tCleanCannot.In(m.lang))
			}
			return nil
		}
		ms.pv.Cleanup.Toggle(ms.cur)
	case "1", "2", "3":
		for _, x := range mergeMethods {
			if x.key != s {
				continue
			}
			if !ms.pv.Allows(x.method) {
				m.setStatus(tMergeNotAllowed.F(m.lang, x.word))
				return nil
			}
			ms.pv.Method = x.method
		}
	case "y":
		pv := ms.pv
		ms.busy = true
		m.setStatus(tApproving.In(m.lang))
		p := m.opt.Publish
		return func() tea.Msg {
			_, err := p.ApproveMerge(m.ctx, me, pv)
			return mergeApprovedMsg{id: pv.ChangeID, err: err}
		}
	}
	return nil
}

func (m *Model) gotMergeApproved(msg mergeApprovedMsg) tea.Cmd {
	if ms := confirmOn[*mergeView](m, msg.id); ms != nil {
		ms.busy = false
		m.drop(ms)
		if msg.err == nil {
			m.merged = sentOf(ms.pv)
		}
	}
	switch {
	case errors.Is(msg.err, app.ErrChanged):
		m.setErr(errors.New(tMergeChanged.F(m.lang, i18n.Message(m.lang, app.ErrChanged))))
		return m.reload()
	case msg.err != nil:
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus(tMergeApproved.In(m.lang))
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
