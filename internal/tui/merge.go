package tui

import (
	"context"
	"errors"
	"reflect"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screen to merge the pull request (openspec/changes/archive/2026-12-04-review-response design.md 5.5):
// it opens only when what the sync it runs reads says the pull request may be merged, and
// keeps what GitHub gave in memory; 1/2/3 choose the method, y approves and sends.

// mergeView is the screen to merge (a view, view.go).
type mergeView struct {
	confirmBase
	pv readmodel.MergePreview
	// The cleanup's part (merge_cleanup.go): why pv has none, the row (CleanupPlan.Lines) under the cursor (-1
	// none), and whether to scroll to it.
	cleanErr error
	cur      int
	follow   bool
	// Of stacks (merge_stack.go): asked: approved, and GitHub is at it; upper: the pull
	// request only based on this one, which stays (nil: none).
	asked bool
	upper *readmodel.StackLayer
	// moved: yugao took the base as the change's by itself, and this is the first screen to
	// merge since (auto_follow.go; nil: neither).
	moved *readmodel.AutoFollow
	// blocked is why it cannot be merged yet: the screen says it, and takes no y
	// (merge_wait.go; nil: it can).
	blocked *app.MergeBlockedError
}

// mergeMethods are the keys of the methods, in the order the screen shows them.
var mergeMethods = []struct{ key, method, word string }{
	{"1", outbox.MethodMerge, "merge commit"},
	{"2", outbox.MethodSquash, "squash"},
	{"3", outbox.MethodRebase, "rebase"},
}

// prepareMerge opens the screen to merge of the open change.
func (m *Model) prepareMerge() tea.Cmd {
	if m.opt.Publish == nil {
		return nil
	}
	return m.askConfirm(readmodel.ScreenMerge, confirmAsk{})
}

// mergeFlow is how the screen to merge goes (confirm_flow.go): never read again in place,
// it is opened again.
func mergeFlow() *confirmFlow {
	return &confirmFlow{
		view: reflect.TypeFor[*mergeView](), reading: tPullingGitHub, reloads: true,
		more: func(ctx context.Context, m *Model, got confirmRead) confirmRead {
			pv := got.screen.(readmodel.MergePreview)
			pv.Cleanup, got.cleanErr = m.prepareClean(ctx, pv)
			got.screen = pv
			return got
		},
		open: func(m *Model, msg confirmReadMsg, got confirmRead, _ confirmScreen) (confirmScreen, string, error) {
			var why *app.MergeBlockedError
			if errors.As(got.err, &why) {
				return waitingMerge(m, msg.id, why), msg.note, nil
			}
			if got.err != nil {
				return nil, "", got.err
			}
			ms := &mergeView{pv: got.screen.(readmodel.MergePreview), cleanErr: got.cleanErr}
			ms.firstClean()
			ms.upper = m.upperOn(ms.pv)
			ms.moved = m.firstOnBase(ms.pv)
			return ms, msg.note, nil
		},
		failed: func(m *Model, _ confirmScreen, err error) tea.Cmd {
			m.setErr(err)
			return m.reload()
		},
		approve: func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error) {
			pv, p := v.(*mergeView).pv, m.opt.Publish
			return func(ctx context.Context) (readmodel.SyncResult, error) {
				_, err := p.ApproveMerge(ctx, me, pv)
				return readmodel.SyncResult{}, err
			}
		},
		ended: mergeEnded,
	}
}

func (ms *mergeView) title(m *Model) string {
	pv := ms.pv
	if pv.Stack != nil {
		return ms.stackTitle(m)
	}
	head := own("merge ─ ")
	if pv.Reapprove {
		head = tMergeTitleAgain.In(m.lang)
	}
	head += pv.Repo.String() + " PR #" + itoa(pv.Number)
	what := "  " + pv.Head.String() + own(" → ") + pv.Base.String()
	if ov := m.ov; ms.blocked != nil && ov != nil && ov.ID == pv.ChangeID {
		if room := m.width - cellWidth(m.laneTitle(ms, head+what)) - 3; room >= 8 {
			head += " " + cut(oneLine(ov.Title), room)
		}
	}
	// Where what it shows comes from, when the line has the room (the lane goes after it).
	if whole := what + tMergeTitleRead.In(m.lang); cellWidth(m.laneTitle(ms, head+whole))+2 <= m.width {
		what = whole
	}
	return head + stDim.Render(what)
}

func (ms *mergeView) keys(m *Model) string {
	switch {
	case ms.blocked != nil:
		return tMergeWaitKeys.In(m.lang)
	case ms.asked:
		return tMergeWaitingKeys.In(m.lang)
	case ms.pv.Stack != nil && ms.pv.Cleanup.Any():
		return tMergeStackKeysClean.N(m.lang, ms.pv.Stack.Merging, ms.pv.Stack.Merging)
	case ms.pv.Stack != nil:
		return tMergeStackKeys.N(m.lang, ms.pv.Stack.Merging, ms.pv.Stack.Merging)
	}
	if ms.pv.Cleanup.Any() {
		return tMergeKeysClean.In(m.lang)
	}
	return tMergeKeys.In(m.lang)
}

func (*mergeView) help(m *Model) []string { return helpOf(m, tMergeHelp) }

func (ms *mergeView) lines(m *Model, w, room int) []string {
	if ms.blocked != nil {
		return scrolled(ms.waitLines(m, w), &ms.off, room)
	}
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
	if pv.Stack != nil {
		return ms.stackLines(l, w)
	}
	label := func(k, v string) string { return " " + stDim.Render(fit(k, 10)) + " " + cut(v, w-12) }
	out := []string{
		label("GitHub", tMergeAs.F(l, pv.Viewer)),
		label("head", shortOID(pv.HeadOID)+" "+stDim.Render(tMergeHead.In(l))),
		label("base", pv.Base.String()+" ("+pv.BaseRepo.String()+")"),
	}
	out = append(out, ms.baseWarnLines(l, w)...)
	review := decisionWord(l, pv.ReviewDecision)
	if review == "" {
		review = tMergeNoDecision.In(l)
	}
	if len(pv.Approvers) > 0 {
		var who []string
		for _, a := range pv.Approvers {
			who = append(who, "✓ github:"+a.String())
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
	ci := ciWords(l, readmodel.PRChecks{State: pv.ChecksState, Failing: pv.FailedChecks})
	out = append(out, label(tMergeReview.In(l), good(pv.ReviewDecision == "APPROVED", review)+stDim.Render("    CI ")+
		good(pv.ChecksState == "SUCCESS", ci)+"    "+good(pv.MergeState == "" || pv.MergeState == "CLEAN" || pv.MergeState == "HAS_HOOKS", judge)))
	out = append(out, label(tMergeMethod.In(l), ms.methodLine(l)))
	clean, at := ms.cleanLines(l, w)
	if at >= 0 {
		at += len(out)
	}
	out = append(append(out, clean...), ms.upperLines(l, w)...)
	notes := ms.cleanNotes(l)
	for _, n := range pv.Notes {
		notes = append(notes, n.String())
	}
	if len(pv.Warnings)+len(notes) > 0 {
		out = append(out, rule(tPubNotesRule.In(l), w))
		for _, n := range pv.Warnings {
			out = append(out, wrap(stWarn.Render("⚠ "+n.String()), "   ", w)...)
		}
		for _, n := range notes {
			out = append(out, wrap(stDim.Render(n), "   ", w)...)
		}
	}
	return out, at
}

// methodLine is the methods the repository allows, the one chosen marked.
func (ms *mergeView) methodLine(l i18n.Lang) string {
	var methods []string
	for _, x := range mergeMethods {
		if !ms.pv.Allows(x.method) {
			continue
		}
		if ms.pv.Method == x.method {
			methods = append(methods, stTreeFocus.Render("("+gl().New+") "+x.word))
			continue
		}
		methods = append(methods, "( ) "+x.word)
	}
	return strings.Join(methods, "   ") + stDim.Render("        "+tMergeChoose.In(l))
}

func (ms *mergeView) key(m *Model, s string) tea.Cmd {
	if ms.blocked != nil {
		return ms.waitKey(m, s)
	}
	if ms.asked && (s == "esc" || s == "q") {
		m.pop() // (nothing is cancelled: GitHub is at it)
		return nil
	}
	if ms.busy || ms.asked && s != "j" && s != "k" && s != "down" && s != "up" ||
		m.confirmHeld(s, "y", "1", "2", "3", "space", " ", "J", "K") {
		return nil // (held: late_screen.go)
	}
	switch s {
	case "J":
		ms.chooseLayers(m, -1)
	case "K":
		ms.chooseLayers(m, 1)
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
		x, ok := ms.cleanAt()
		if !ok {
			if ms.pv.Cleanup.Any() {
				m.setStatus(tCleanCannot.In(m.lang))
			}
			return nil
		}
		ms.pv.Cleanup.ToggleLine(x)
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
		return m.confirmYes(ms)
	}
	return nil
}

func mergeEnded(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd {
	if ms, ok := v.(*mergeView); ok {
		if msg.err == nil && ms.pv.Stack != nil {
			ms.asked, ms.off = true, 0 // it stays until GitHub is done (mergeWaited)
			// Waited for closely whatever else waits, and sent again after a send on its way
			// that may have begun before the approval.
			m.followed, m.sendAgain = false, m.sending
		} else {
			m.drop(ms)
		}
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
// another approval's only on the others'. An operation that puts an artifact (artifact_pr)
// is never the overview's latest approval (app: opsState.latest), so one held or failed
// opens no reply, merge or rewrite again (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章).
func (m *Model) stuckFor(edit bool) bool {
	if !m.stuck() {
		return false
	}
	return (m.ov.Outbox[0].Approval == string(outbox.ApprovalEdit)) == edit
}
