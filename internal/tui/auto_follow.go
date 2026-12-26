package tui

import (
	"errors"
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Following GitHub with no one asked (#419, openspec/changes/archive/2026-12-26-send-all design-follow.md
// 1・2・4〜6 章): after a sync finds the base of a change moved, the base is aligned by itself
// (app.Sync.AutoFollow) unless an approval would be thrown away, said in one line, and
// listed on the overview.

var (
	tFollowed = i18n.New("PR #%d の base が %s に変わったので合わせました (前は %s)",
		"the base of PR #%d changed to %s, and was aligned (it was %s)")
	tFollowedMixed = i18n.New("PR #%d の base が %s に変わったので合わせました (前は %s)。積み直しが要ります (b)",
		"the base of PR #%d changed to %s, and was aligned (it was %s); it is to be stacked again (b)")
	tFollowApprovals = i18n.NewN("PR #%d の base が %s に変わりました。合わせると承認した %d 件を捨てます (b で見る)",
		"the base of PR #%d changed to %s; aligning it throws away %d approval (b shows it)",
		"the base of PR #%d changed to %s; aligning it throws away %d approvals (b shows them)")
	tFollowStopped = i18n.New("PR #%d の base が %s に変わりましたが、合わせていません: %s",
		"the base of PR #%d changed to %s, but it was not aligned: %s")
	tFollowedMany = i18n.NewN("%d つの PR を GitHub に合わせました", "%d pull request was aligned with GitHub", "%d pull requests were aligned with GitHub")
	tFollowedPart = i18n.New("%d つの PR を GitHub に合わせました ・ %d つは合わせていません (開いて b で見る)",
		"pull requests aligned with GitHub: %d · not aligned: %d (open one and press b)")
	tFollowStoppedMany = i18n.New("%d つの PR の base が GitHub で変わりましたが、合わせていません (開いて b で見る)",
		"the bases of %d pull requests changed on GitHub, but they were not aligned (open one and press b)")

	tFollowRule  = i18n.New("yugao が合わせたもの", "Aligned by yugao")
	tFollowBase  = i18n.New("base を %s から %s に", "base %s → %s")
	tFollowMore  = i18n.NewN("ほか %d 件 (enter で全部)", "%d more (enter shows all)", "%d more (enter shows all)")
	tFollowFewer = i18n.New("新しい %d 件だけにする (enter)", "show the newest %d only (enter)")

	tMergeBaseFollowed = i18n.New("base が %s から %s に変わっています", "the base changed from %s to %s")
)

// followedShown is how many of what yugao aligned the overview lists before enter.
const followedShown = 3

// followState is what waits to be followed, and what was told of it.
type followState struct {
	due     map[string]bool   // the changes to align, by id
	asked   map[string]string // the base each was last put in due for
	busy    bool
	send    bool           // a send waits for its end (Model.send)
	bases   map[int64]bool // the records a screen to merge warned of
	showAll bool           // the overview lists all of them

	// heads are the changes the user touched, whose branch is to be brought to GitHub's
	// head; stays, why it was not (follow_head.go).
	heads map[string]bool
	stays map[string]app.HeadFollowed
}

// followedMsg is the end of an alignment made by itself, then of the moves of the branches
// of the changes asked.
type followedMsg struct {
	got   []app.AutoFollowed
	asked []string
	heads []app.HeadFollowed
	err   error
}

// followDueFor puts change id, whose base moved, among those to follow (nil: it did not).
// synced: a sync just found it; else it is put in once for each base.
func (m *Model) followDueFor(id string, moved *readmodel.BaseMoved, synced bool) {
	f := &m.gh.follow
	if moved == nil {
		delete(f.due, id)
		delete(f.asked, id)
		return
	}
	if to := moved.To.String(); synced || f.asked[id] != to {
		if f.due == nil {
			f.due, f.asked = map[string]bool{}, map[string]string{}
		}
		f.due[id], f.asked[id] = true, to
	}
}

// followCmd aligns what waits, once every sync ended and while the user is at no screen to
// confirm, no question and no input: those wait till it is closed. The branches wait for a
// key of the user's too, when the change was opened from outside (unlooked).
func (m *Model) followCmd() tea.Cmd {
	f := &m.gh.follow
	paused := m.opt.Now().Before(m.gh.paused)
	if paused {
		clear(f.heads) // (once GitHub is read again, it is no longer the user who asked)
	}
	if len(f.due)+len(f.heads) == 0 || f.busy || m.opt.Sync == nil || m.peeking || len(m.gh.syncing) > 0 || m.inflight > 0 || m.sending ||
		paused || m.stopped(stopsOutside) || m.restackOpen() || m.lateScr != nil {
		return nil
	}
	ids, heads := slices.Collect(maps.Keys(f.due)), m.touched()
	if len(ids)+len(heads) == 0 {
		return nil
	}
	clear(f.due)
	f.busy = true
	s := m.opt.Sync
	return m.track(func() tea.Msg {
		msg := followedMsg{asked: heads}
		var berr, herr error
		if len(ids) > 0 {
			msg.got, berr = s.AutoFollow(m.ctx, me, ids)
		}
		if len(heads) > 0 { // (each looks at its base as it is by now)
			msg.heads, herr = s.FollowHeads(m.ctx, me, heads)
		}
		msg.err = errors.Join(berr, herr)
		return msg
	})
}

func (msg followedMsg) apply(m *Model) tea.Cmd { return m.gotFollowed(msg) }

// gotFollowed says what was aligned and what was not, in one line; an error on show stays.
func (m *Model) gotFollowed(msg followedMsg) tea.Cmd {
	f := &m.gh.follow
	f.busy = false
	var send tea.Cmd
	if f.send {
		f.send = false
		send = m.startSend()
	}
	m.gotHeads(msg.asked, msg.heads)
	if len(msg.got) == 0 && len(msg.heads) == 0 {
		return send // (failed, the next sync tries again)
	}
	if !m.isErr {
		m.setStatus(followedWords(m.lang, msg.got, msg.heads))
	}
	m.openHalf(msg.heads)
	m.gh.headKey = "" // (the branch here may have moved)
	return tea.Batch(m.reload(), send)
}

// restackOpen reports whether the screen to stack again is open: its commands are of the
// base as it was read.
func (m *Model) restackOpen() bool {
	return slices.ContainsFunc(m.stack, func(v view) bool { _, ok := v.(*restackView); return ok })
}

// followWords are what AutoFollow did, on one line.
func followWords(l i18n.Lang, got []app.AutoFollowed) string {
	if len(got) == 1 {
		x := got[0]
		from, to := oneLine(x.From), oneLine(x.To)
		switch {
		case x.Aligned && x.Mixed:
			return tFollowedMixed.F(l, x.Number, to, from)
		case x.Aligned:
			return tFollowed.F(l, x.Number, to, from)
		case x.Approvals > 0:
			return tFollowApprovals.N(l, x.Approvals, x.Number, to, x.Approvals)
		}
		return tFollowStopped.F(l, x.Number, to, i18n.Message(l, x.Err))
	}
	n := 0
	for _, x := range got {
		if x.Aligned {
			n++
		}
	}
	switch n {
	case len(got):
		return tFollowedMany.N(l, n, n)
	case 0:
		return tFollowStoppedMany.F(l, len(got))
	}
	return tFollowedPart.F(l, n, len(got)-n)
}

// followRows are the records the overview shows, and whether it has a row to show the
// rest, or fewer: the last row of its lists (overviewRows).
func (m *Model) followRows() (rows []readmodel.AutoFollow, more bool) {
	if m.ov == nil || !listsThreads(m.ov) {
		return nil, false
	}
	return m.ov.Followed, len(m.ov.Followed) > followedShown
}

// followRow is one record in words.
func followRow(l i18n.Lang, f readmodel.AutoFollow) string {
	if f.Kind == string(review.FollowHead) {
		return tFollowHead.N(l, f.Commits, shortOID(f.From.String()), shortOID(f.To.String()), f.Commits)
	}
	return tFollowBase.F(l, oneLine(f.From), oneLine(f.To))
}

// overviewRows is how many rows of the overview's lists j and k go through: the threads,
// and the row of what yugao aligned.
func (m *Model) overviewRows() int {
	n := len(m.selectable())
	if _, more := m.followRows(); more {
		n++
	}
	return n
}

// followLines are what yugao aligned, the newest first; last is the row of the rest ("":
// none).
func (m *Model) followLines(w int) (out []string, last string) {
	rows, more := m.followRows()
	if len(rows) == 0 {
		return nil, ""
	}
	l, now := m.lang, m.opt.Now()
	shown := rows
	switch {
	case more && m.gh.follow.showAll:
		last = "   " + tFollowFewer.F(l, followedShown)
	case more:
		shown = rows[:followedShown]
		last = "   " + gl().Ellipsis + " " + tFollowMore.N(l, len(rows)-followedShown, len(rows)-followedShown)
	}
	out = append(out, rule(tFollowRule.In(l), w))
	for _, f := range shown {
		out = append(out, cut("   "+followRow(l, f)+"  "+stDim.Render(ago(l, now, f.At)), w))
	}
	return out, last
}

// firstOnBase is what the screen to merge pv warns of: yugao took its base as the change's
// by itself, and no screen to merge said so yet (nil: none).
func (m *Model) firstOnBase(pv readmodel.MergePreview) *readmodel.AutoFollow {
	f, st := pv.BaseFollowed, &m.gh.follow
	if f == nil || st.bases[f.ID] {
		return nil
	}
	if st.bases == nil {
		st.bases = map[int64]bool{}
	}
	st.bases[f.ID] = true
	return f
}

// baseWarnLines are that warning, under the base (none: nothing to warn of).
func (ms *mergeView) baseWarnLines(l i18n.Lang, w int) []string {
	f := ms.moved
	if f == nil {
		return nil
	}
	return wrap(stWarn.Render("⚠ "+tMergeBaseFollowed.F(l, oneLine(f.From), oneLine(f.To))), "   ", w)
}
