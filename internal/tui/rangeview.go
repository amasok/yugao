package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// rangeState is the range the diff screen shows (design.md 3.3): the whole change (the
// diff the overview reads too, m.diff), what changed since the user last handed it off or
// last sent to GitHub, or the fix commits of one thread.
type rangeState struct {
	mode   string     // app.RangeAll, app.RangeSinceReview, app.RangeSent or app.RangeThread
	thread string     // RangeThread: the thread whose fix commits are shown
	back   *rangeBack // RangeThread: where esc goes back to
	diff   *readmodel.Diff
	stats  [][2]int // RangeThread: each file's added and removed lines, counted when it was read
	key    string   // what diff was read for
	busy   string   // what is being read
	err    string
	want   string // the file to stay on once the range's diff is read (fileKey)
}

// rangeBack is the diff screen as it was before F.
type rangeBack struct {
	mode              string
	diff              *readmodel.Diff // the range's diff (read again on esc when it is old)
	key               string
	file, cursor, off int
	pop               bool // F was pressed on the thread screen: esc goes back to it
}

// shown is the diff the diff screen shows (nil while it is read).
func (m *Model) shown() *readmodel.Diff {
	if m.dview.rng.mode == "" || m.dview.rng.mode == app.RangeAll {
		return m.diff
	}
	return m.dview.rng.diff
}

// inRange reports whether the diff screen shows a range other than the whole change.
func (m *Model) inRange() bool { return m.dview.rng.mode != "" && m.dview.rng.mode != app.RangeAll }

// fileKey tells the files of a diff apart (a path comes once in a diff).
func fileKey(f *readmodel.DiffFile) string {
	if f == nil {
		return ""
	}
	return f.Path.String() // a key, never drawn
}

// rangeKey is what the range's diff depends on: the change's base and head, the head last
// handed off and the thread's fix commits.
func (m *Model) rangeKey() string {
	if m.ov == nil || !m.inRange() {
		return ""
	}
	k := m.dview.rng.mode + "/" + m.ov.BaseOID + ".." + m.ov.HeadOID
	switch m.dview.rng.mode {
	case app.RangeSinceReview:
		k += "/" + m.ov.ReviewedOID
	case app.RangeSent:
		k += "/" + m.ov.SentOID
	case app.RangeThread:
		k += "/" + m.dview.rng.thread
		if th := m.findThread(m.dview.rng.thread); th != nil {
			for _, fc := range th.FixCommits {
				k += "/" + fc.OID
				if fc.Lost {
					k += "!"
				}
			}
		}
	}
	return k
}

type (
	rangeMsg  = late.Reply[keyTicket, rangeRead]
	rangeRead struct {
		diff readmodel.Diff
		err  error
	}
)

// loadRange reads the range's diff when what it depends on changed since it was read.
func (m *Model) loadRange(force bool) tea.Cmd {
	key := m.rangeKey()
	if key == "" || (!force && key == m.dview.rng.key) || key == m.dview.rng.busy {
		return nil
	}
	m.dview.rng.busy = key
	in := app.DiffInput{Change: m.changeID, Range: m.dview.rng.mode}
	if in.Range == app.RangeThread {
		in.Thread = m.dview.rng.thread
	}
	q := m.opt.Query
	return func() tea.Msg {
		d, err := q.DiffRange(m.ctx, me, in)
		return late.Of(keyTicket(key), rangeRead{diff: d, err: err})
	}
}

func (m *Model) gotRange(msg rangeMsg) tea.Cmd {
	readEnded(&m.dview.rng.busy, msg)
	key := m.rangeKey()
	read, ok := msg.Take(keySlot(key))
	if !ok {
		return m.loadRange(false)
	}
	m.dview.rng.key = key
	if read.err != nil {
		m.dview.rng.err = termsafe.ErrorText(read.err).String()
		return nil
	}
	d := read.diff
	want := m.dview.rng.want
	if want == "" {
		want = fileKey(m.diffFile())
	}
	m.dview.rng.diff, m.dview.rng.err, m.dview.rng.want = &d, "", ""
	m.dview.rng.stats = nil
	if m.dview.rng.mode == app.RangeThread {
		m.dview.rng.stats = make([][2]int, len(d.Files))
		for i, f := range d.Files {
			add, del := fileStats(f)
			m.dview.rng.stats[i] = [2]int{add, del}
		}
	}
	m.dview.file = 0
	for i := range d.Files {
		if fileKey(&d.Files[i]) == want {
			m.dview.file = i
			break
		}
	}
	m.applyDiffWant() // (gone back to with this range, cross_waits.go)
	m.dview.clamp(m)
	return nil
}

// setRange shows the range mode, staying on the file on the screen when the range has it.
func (m *Model) setRange(mode string) tea.Cmd {
	f := m.diffFile()
	want := ""
	if f != nil {
		want = ":" + fileKey(f)
	}
	m.dview.rng.mode, m.dview.rng.diff, m.dview.rng.key, m.dview.rng.err, m.dview.rng.want = mode, nil, "", "", want
	m.dview.cursor, m.dview.off, m.dview.anchor = 0, 0, -1
	if mode == app.RangeAll {
		m.dview.rng.thread, m.dview.rng.back = "", nil
		m.dview.file = 0
		if m.diff != nil {
			for i := range m.diff.Files {
				if f != nil && m.diff.Files[i].Path == f.Path {
					m.dview.file = i
				}
			}
		}
		m.dview.clamp(m)
		return nil
	}
	return m.loadRange(true)
}

// nextRange is the range R goes to: the whole change → since the last hand-off → since the
// last sending → from the trunk (a layer of a stack with a layer under it,
// openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 1 章) → the whole change, without those the
// change has not.
func (m *Model) nextRange() string {
	mode := m.dview.rng.mode
	if mode == "" {
		mode = app.RangeAll
	}
	switch {
	case m.ov == nil || mode == app.RangeTrunk || mode == app.RangeThread:
	case mode == app.RangeAll && m.ov.ReviewedOID != "":
		return app.RangeSinceReview
	case mode != app.RangeSent && m.ov.SentOID != "":
		return app.RangeSent
	case m.canTrunk():
		return app.RangeTrunk
	}
	return app.RangeAll
}

// cycleRange is R (nextRange).
func (m *Model) cycleRange() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	next := m.nextRange()
	switch {
	case next == app.RangeSinceReview:
		m.setStatus(tRangeSince.F(m.lang, shortOID(m.ov.ReviewedOID)))
	case next == app.RangeSent:
		m.setStatus(tRangeSent.F(m.lang, shortOID(m.ov.SentOID)))
	case next == app.RangeTrunk:
		m.setStatus(tRangeTrunk.F(m.lang, m.trunkName(nil)))
	case !m.inRange():
		m.setStatus(tRangeNoSince.In(m.lang))
		return nil
	case m.stackShown() != nil:
		m.setStatus(tRangeLayerShort.In(m.lang))
	default:
		m.setStatus(tRangeAll.In(m.lang))
	}
	return m.setRange(next)
}

// showFixes is F: the diff of the fix commits of thread id, until esc.
func (m *Model) showFixes(id string, fromThread bool) tea.Cmd {
	th := m.findThread(id)
	if th == nil {
		return nil
	}
	if theirsThread(*th) {
		// Another person's pull request: the diff of the thread's file since it was made
		// (openspec/changes/archive/2026-12-06-review-others design-review.md 4.2).
		if m.fixKey(*th) == "" {
			m.setStatus(tRangeNoOrigin.In(m.lang))
			return nil
		}
	} else if len(th.FixCommits) == 0 {
		m.setStatus(tRangeNoFix.In(m.lang))
		return nil
	}
	if m.dview.rng.mode == app.RangeThread {
		// The fix commits' diff shows no threads, so F comes here only from a thread
		// screen opened before it: nothing to stack.
		m.setStatus(tDiffShowingFixes.In(m.lang))
		return nil
	}
	// esc goes back to the diff screen's range and place as they were (the diff screen
	// keeps them while the thread screen is open).
	back := &rangeBack{mode: m.dview.rng.mode, diff: m.dview.rng.diff, key: m.dview.rng.key,
		file: m.dview.file, cursor: m.dview.cursor, off: m.dview.off, pop: fromThread}
	m.dview.rng.thread = id
	cmd := m.setRange(app.RangeThread)
	m.dview.rng.back = back
	if fromThread {
		m.pushView(m.dview)
	}
	return tea.Batch(cmd, m.loadGit(false))
}

// leaveFixes is esc on the fix commits' diff: the range and the place before F.
func (m *Model) leaveFixes() tea.Cmd {
	b := m.dview.rng.back
	if b == nil {
		b = &rangeBack{mode: app.RangeAll}
	}
	m.dview.rng = rangeState{mode: b.mode, diff: b.diff, key: b.key}
	m.dview.file, m.dview.cursor, m.dview.off, m.dview.anchor = b.file, b.cursor, b.off, -1
	m.dview.clamp(m)
	// Only the diff F pushed on its own goes away: the same diff seen again in the review
	// screen's tab (the history) keeps the tabs.
	if b.pop && m.top() == view(m.dview) {
		m.pop()
	}
	return m.loadRange(false)
}

// rangeTitle is the range in the diff screen's header, in w cells: what it says less of
// where it does not fit goes from the end (openspec/changes/local-canvas design-review.md
// 4 章), and the shortest is given when none fits.
func (m *Model) rangeTitle(w int) string {
	forms := m.rangeTitles()
	for _, s := range forms {
		if cellWidth(s) <= w {
			return s
		}
	}
	return forms[len(forms)-1]
}

// rangeTitles are the forms of the range's title, the longest first.
func (m *Model) rangeTitles() []string {
	l, ov, d := m.lang, m.ov, m.dview.rng.diff
	switch m.dview.rng.mode {
	case app.RangeSinceReview:
		from := ov.ReviewedOID
		if d != nil {
			from = d.BaseOID
		}
		forms := []string{tRangeTitleSince.F(l, shortOID(from), shortOID(ov.HeadOID)), tRangeTitleSinceShort.In(l)}
		if n, ok := m.commitsSinceReview(); ok && n > 0 {
			counted := forms[0] + tSep.In(l) + tRangeCommits.N(l, n, n)
			forms = append([]string{counted}, forms...)
			if m.fixedSince(n) {
				forms = append([]string{counted + tSep.In(l) + tCardFixed.In(l)}, forms...)
			}
		}
		return forms
	case app.RangeSent:
		return m.sentTitles()
	case app.RangeThread:
		id := short(m.dview.rng.thread)
		if !m.ownFixRange() {
			return []string{tRangeTitleAfter.F(l, id)}
		}
		forms := []string{tRangeTitleFixShort.F(l, id)}
		if d != nil && len(d.FixCommits) > 0 {
			from, to := shortOID(d.BaseOID), shortOID(d.HeadOID)
			forms = append([]string{tRangeTitleFixCount.F(l, id, from, to, len(d.FixCommits)), tRangeTitleFix.F(l, id, from, to)}, forms...)
		}
		return forms
	}
	// A layer of a stack: "this layer only", or all from the trunk (diff_stack.go).
	if forms := m.stackRangeTitles(); forms != nil {
		return forms
	}
	return []string{tRangeTitleAll.F(l, oneLine(ov.Base)), tRangeAll.In(l)}
}

// fixedSince reports whether one of the change's newest n commits is a thread's fix commit.
func (m *Model) fixedSince(n int) bool {
	since := map[string]bool{}
	for _, c := range m.commits[max(len(m.commits)-n, 0):] {
		since[c.OID] = true
	}
	for _, th := range m.ov.Threads {
		for _, fc := range th.FixCommits {
			if !fc.Lost && since[fc.OID] {
				return true
			}
		}
	}
	return false
}

// ownFixRange reports whether the diff screen shows the fix commits of a thread of one's
// own change (F), not what changed since a thread on another person's pull request.
func (m *Model) ownFixRange() bool {
	if m.dview.rng.mode != app.RangeThread {
		return false
	}
	th := m.findThread(m.dview.rng.thread)
	return th == nil || !theirsThread(*th)
}

// rangeNoteLeast is the least room the line under the diff on its range is shown in.
const rangeNoteLeast = 12

// rangeNotes are the lines around the diff of a screen of w cells and room lines ("" none):
// above it, on the fix commits' diff, what it is and that it takes no comments; under it,
// since the last hand-off, what the range is.
func (m *Model) rangeNotes(w, room int) (above, under string) {
	l, d := m.lang, m.shown()
	switch {
	case m.ownFixRange() && room >= 2:
		note := tDiffFixNote.In(l)
		forms := []string{tDiffShowingFixes.In(l) + tSep.In(l) + note, tDiffShowingFixesShort.In(l) + tSep.In(l) + note, note}
		if th := m.findThread(m.dview.rng.thread); th != nil && m.treeWidth(w) == 0 {
			// No tree, so nothing under it that says where the thread is (fixSideLines).
			for i := range forms {
				forms[i] += tSep.In(l) + where(l, *th)
			}
		}
		for _, s := range append(forms, note) {
			if above = " " + s; cellWidth(above) <= w {
				break
			}
		}
		above = stDim.Render(cut(above, w))
	case m.dview.rng.mode == app.RangeSinceReview && room >= rangeNoteLeast && d != nil && len(d.Files) > 0:
		// Not when the whole change is shown instead (the head handed off is gone).
		if _, ok := m.commitsSinceReview(); ok {
			under = stDim.Render(cut(" "+tRangeSinceNote.F(l, len(d.Files)), w))
		}
	case m.sinceSent() && room >= rangeNoteLeast && len(d.Files) > 0:
		under = stDim.Render(cut(" "+tRangeSentNote.F(l, len(d.Files), len(m.unchangedSinceSent())), w))
	case room >= rangeNoteLeast:
		// A layer of a stack: what the line under the cursor is (diff_stack.go).
		under, _ = m.stackLineNote(w)
	}
	return above, under
}

// sinceNarrowed reports whether the diff screen shows less than the whole change on the
// base's side: since the last hand-off (and not the whole change instead), or fix commits.
func (m *Model) sinceNarrowed() bool {
	d := m.shown()
	return m.inRange() && d != nil && m.ov != nil && (m.dview.rng.mode == app.RangeThread || d.BaseOID != m.ov.BaseOID)
}

// fillFixSubjects writes the fix commits' subjects, which the overview reads without, from
// the change's commits.
func (m *Model) fillFixSubjects() {
	if m.ov == nil || len(m.commits) == 0 {
		return
	}
	subj := make(map[string]termsafe.Text, len(m.commits))
	for _, c := range m.commits {
		subj[c.OID] = c.Subject
	}
	fill := func(fcs []readmodel.FixCommit) {
		for j := range fcs {
			if fcs[j].Subject == "" {
				fcs[j].Subject = subj[fcs[j].OID]
			}
		}
	}
	for i := range m.ov.Threads {
		fill(m.ov.Threads[i].FixCommits)
		if p := m.ov.Threads[i].Plan; p != nil {
			fill(p.Fixes)
		}
	}
}

// fixedBy is, for each commit of the change, the threads it is a fix commit of.
func (m *Model) fixedBy() map[string][]readmodel.Thread {
	out := map[string][]readmodel.Thread{}
	if m.ov == nil {
		return out
	}
	for _, th := range m.ov.Threads {
		for _, fc := range th.FixCommits {
			out[fc.OID] = append(out[fc.OID], th)
		}
	}
	return out
}

// Refresh.

// refreshedMsg is the end of Review.Refresh.
type refreshedMsg struct {
	warnings []string
	err      error
	after    func(*Model) tea.Cmd
}

// refreshThen reads the open change's head again (Review.Refresh: the threads move to it,
// the fix commits are linked from the trailers), reads what the screens show, then runs
// after (nil: nothing). With no change open, it only reads again.
func (m *Model) refreshThen(after func(*Model) tea.Cmd) tea.Cmd {
	id := m.changeID
	if id == "" {
		m.setStatus(tReloaded.In(m.lang))
		cmd := tea.Batch(m.reload(), m.loadGit(true), m.loadRange(true))
		if after != nil {
			cmd = tea.Batch(cmd, after(m))
		}
		return cmd
	}
	m.setStatus(tReloading.In(m.lang))
	rv := m.opt.Review
	m.refreshing++ // (till refreshed)
	return func() tea.Msg {
		ws, err := rv.Refresh(m.ctx, me, id)
		return refreshedMsg{warnings: ws, err: err, after: after}
	}
}

func (msg refreshedMsg) apply(m *Model) tea.Cmd { return m.refreshed(msg) }

func (m *Model) refreshed(msg refreshedMsg) tea.Cmd {
	m.refreshing--
	switch {
	case msg.err != nil:
		m.setErr(msg.err)
	case len(msg.warnings) > 0:
		// A warning quotes a commit's trailer, which anyone could have written.
		s := tReloadedWarn.F(m.lang, termsafe.String(msg.warnings[0]))
		if len(msg.warnings) > 1 {
			s = tReloadedWarns.F(m.lang, termsafe.String(msg.warnings[0]), len(msg.warnings)-1)
		}
		m.status, m.isErr = s, true
	default:
		m.setStatus(tReloaded.In(m.lang))
	}
	m.dview.marks.epoch++ // (the marks of a layer's diff are read again)
	cmd := tea.Batch(m.reload(), m.loadGit(true), m.loadRange(true))
	if msg.after != nil {
		cmd = tea.Batch(cmd, msg.after(m))
	}
	return cmd
}
