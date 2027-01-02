package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// turnText is whose turn it is, in words.
func (m *Model) turnText(it readmodel.BoardItem) string {
	switch it.State {
	case "published":
		return tTurnPublished.F(m.lang, it.PRNumber)
	case "closed":
		return tListClosed.In(m.lang)
	}
	if it.Turn == "agent" {
		if !it.HandedOffAt.IsZero() {
			return tTurnAgentSince.F(m.lang, ago(m.lang, m.opt.Now(), it.HandedOffAt), it.Round)
		}
		return tTurnAgent.F(m.lang, it.Round)
	}
	return paintTo(stThread, tTurnYou.F(m.lang, it.Round), tSep.In(m.lang))
}

// overviewView is the open change's overview. Like the diff (Model.dview), the Model keeps
// the open change's one (Model.oview): opening another change clears it in place.
type overviewView struct {
	off int // the scroll

	// The selected thread of the overview's lists (GitHub's first, then the local ones).
	sel      int
	selLine  int  // the line it was drawn on (-1: none)
	selMoved bool // the selection moved: the overview scrolls to it

	// On another person's pull request the description, which may be long, is read with j and
	// k: the selection takes the keys only while its row is on the screen (selOn), as the
	// last drawing had it (openspec/changes/archive/2026-12-23-review-parity design.md 3.3).
	selOn bool
	rowAt []int // the line of each row of the lists
	from  int   // the lines on the screen: [from, to)
	to    int

	side ovSide     // the columns shown (z, overview_split.go)
	kept *splitKept // the place to keep while the split moved is drawn (nil: none)
	// back is where it was scrolled to when it was left with ! (cross_waits.go), kept till a
	// key or the commits and the diff are read: shorter before, it would be scrolled up.
	back *ovBack
}

// ovBack is overviewView's scroll, and whether its selection took the keys.
type ovBack struct {
	off   int
	selOn bool
}

// listsThreads reports whether the overview of ov lists its threads over the whole width,
// GitHub's and the local ones, to go through with j and k: a published change, and another
// person's pull request while its change is open.
func listsThreads(ov *readmodel.Overview) bool {
	return ov != nil && (ov.State == "published" || ov.State == "open" && isTheirs(ov.BoardItem))
}

// onScreen reports whether the i-th row of the lists is on the screen.
func (o *overviewView) onScreen(i int) bool {
	return i >= 0 && i < len(o.rowAt) && o.rowAt[i] >= o.from && o.rowAt[i] < o.to
}

// pickSeen moves the selection among the n rows of another person's pull request, down or
// up: from the row selected while it is on the screen, else to the first (up: the last) row
// that is. false: none to go to, the key scrolls.
func (o *overviewView) pickSeen(down bool, n int) bool {
	if n == 0 {
		return false
	}
	step, first, last := 1, 0, n-1
	if !down {
		step, first, last = -1, n-1, 0
	}
	if o.selOn {
		if o.sel == last {
			return false
		}
		o.sel, o.selMoved = o.sel+step, true
		return true
	}
	for i := first; i >= 0 && i < n; i += step {
		if o.onScreen(i) {
			o.sel, o.selOn, o.selMoved = i, true, true
			return true
		}
	}
	return false
}

func newOverviewView() *overviewView { return &overviewView{selLine: -1} }

func (*overviewView) asksAgent() {}

// showsMD: the overview draws the change's description and the agent's summary.
func (*overviewView) showsMD(*Model) bool { return true }

func (*overviewView) hidesMD(*Model) bool { return true }

func (*overviewView) keys(m *Model) string { return m.overviewKeys() }

func (*overviewView) help(m *Model) []string { return m.withOpenHelp(helpOf(m, tOverviewHelp)) }

// clampSel keeps the selected thread among n (o nil: none).
func (o *overviewView) clampSel(n int) {
	if o != nil && o.sel >= n {
		o.sel = max(n-1, 0)
	}
}

// overviewKeys is the overview's keys' line (openspec key-hints design-screens.md 2.4): the
// state's own keys first, then the diff and the comments. @ is in the overview's box (@a)
// and in ?; A and q are in ? (K3).
func (m *Model) overviewKeys() string {
	items := m.withOpenHint(m.overviewKeysBody()) // (O first: the user's own setting)
	items = restackHint(m.ov, items)              // (b first when the layer is to be stacked again, restack.go)
	if m.artifactCounts() != nil && len(items) < hintMax-1 {
		items = append(items, tKeyArtifacts) // (pr-artifacts design-tui.md 4.1: where there is room)
	}
	return hintJoin(m.lang, items...)
}

// overviewKeysBody are the items of the overview's keys' line, five at most (the sixth is
// "? all keys"). C (a comment on the whole change) joins where it is written and there is
// room (canWholeComment).
func (m *Model) overviewKeysBody() []i18n.Text {
	ov := m.ov
	diff := []i18n.Text{tKeyDiffOnly, tKeyCommentsOnly}
	whole := func(items []i18n.Text) []i18n.Text {
		if m.canWholeComment() && len(items) < hintMax-1 && !slices.Contains(items, tKeyWholeComment) {
			return append(items, tKeyWholeComment)
		}
		return items
	}
	retry := func(t i18n.Text) []i18n.Text { return append([]i18n.Text{t, tKeyRetry, tKeyDiscard}, diff...) }
	if ov != nil && ov.State == "closed" && m.opt.Publish != nil && m.merging() && m.stuck() {
		// Merged, with GitHub's branch not deleted (#258).
		return append(append([]i18n.Text{tKeyRetry, tKeyDiscard}, diff...), tKeyRaw)
	}
	if ov == nil || (ov.State != "open" && ov.State != "published") {
		return append(diff, tKeyRaw)
	}
	if ov.State == "published" {
		unverified := ov.GH != nil && ov.GH.LinkUnverified
		switch {
		case m.prClosed() || unverified || ov.BaseMoved != nil: // base moved: nothing is sent; b aligns it, X closes (#367)
			items := []i18n.Text{tKeyClose}
			switch {
			case unverified:
				items = append(items, tKeyRelink)
			case !m.prClosed():
				items = []i18n.Text{tKeyAlign, tKeyClose}
			}
			return whole(append(append(items, diff...), tKeyOpenPR))
		case ov.Turn == "agent":
			return m.withNudge(whole(append(append([]i18n.Text{tKeyTakeBack, tKeyOpenThread}, diff...), tKeyOpenPR)))
		}
		if m.opt.Publish != nil && m.stuck() {
			switch {
			case m.merging():
				return retry(tKeyReapproveM)
			case m.editing():
				return retry(tKeyReapproveE)
			}
			return retry(tKeyReapproveS)
		}
		if m.opt.Publish != nil && m.mergeApproved() {
			// Approved and ready: what is left is the merge, and what was put in to send and
			// is not sent (in the room of o; S without any, and enter, are in ?).
			items := append([]i18n.Text{tKeyMerge}, diff...)
			if m.putInToSend() && !m.unfinishedOutbox() {
				return slices.Insert(items, 1, tKeySendReplies)
			}
			if m.paste[ov.ID] != "" {
				return append(items, tKeyCopyPaste)
			}
			return append(items, tKeyOpenPR)
		}
		var items []i18n.Text
		if m.opt.Publish != nil && !m.unfinishedOutbox() {
			items = append(items, tKeySendReplies)
		}
		items = append(append(items, tKeyOpenThread), diff...)
		if m.paste[ov.ID] != "" {
			items = append(items, tKeyCopyPaste)
		} else {
			items = append(items, tKeyHandShort)
		}
		return whole(items)
	}
	if isTheirs(ov.BoardItem) {
		items := append(diff, tKeyWholeComment)
		if ov.Turn == "agent" {
			items = append(items, tKeyTakeBack)
		} else {
			items = append(items, tKeyHandShort)
		}
		newPush := ov.GH != nil && ov.GH.FetchNeeded
		switch {
		case !newPush && len(m.ghListed()) > 0:
			items = append(items, tKeyOpenThread) // (F is in ?)
		case m.opt.Sync != nil:
			items = append(items, tKeyNewPush)
		}
		if ov.Turn == "agent" {
			return m.withNudge(items)
		}
		return items
	}
	if ov.Turn == "agent" {
		return m.withNudge(append(append([]i18n.Text{tKeyTakeBack}, diff...), tKeyWholeComment))
	}
	var items []i18n.Text
	if m.opt.Publish != nil {
		switch {
		case m.stuck():
			return retry(tKeyReapproveP)
		case len(ov.Outbox) == 0 || !m.unfinishedOutbox():
			items = append(items, tKeyPublish)
		}
	}
	return append(append(items, diff...), tKeyHandShort, tKeyWholeComment)
}

// putInToSend reports whether a reply or a resolution is put in to send, not sent yet.
func (m *Model) putInToSend() bool {
	return slices.ContainsFunc(m.ov.Threads, func(th readmodel.Thread) bool {
		d := th.Draft()
		return d != nil && d.Picked || th.GitHub != nil && th.GitHub.ResolveOnSend
	})
}

// unfinishedOutbox reports whether the latest approval has an operation not finished.
func (m *Model) unfinishedOutbox() bool {
	for _, o := range m.ov.Outbox {
		if o.State != "done" && o.State != "discarded" {
			return true
		}
	}
	return false
}

// fileStats are a diff file's added and removed lines.
func fileStats(f readmodel.DiffFile) (add, del int) {
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case "add":
				add++
			case "del":
				del++
			}
		}
	}
	return add, del
}

// fileStat is file i's added and removed lines, counted once when the diff was read.
func (m *Model) fileStat(i int) (add, del int) {
	if i < len(m.stats) {
		return m.stats[i][0], m.stats[i][1]
	}
	return fileStats(m.diff.Files[i])
}

// unresolvedIn is how many unresolved threads point at path now.
func (m *Model) unresolvedIn(path termsafe.Text) int {
	n := 0
	if m.ov == nil {
		return 0
	}
	for _, th := range m.ov.Threads {
		if th.Anchor != nil && th.State != "resolved" && threadPath(th) == path {
			n++
		}
	}
	return n
}

// commitsSinceReview is how many of the change's commits came after the head the user last
// handed off: those after it in the list (oldest first), all of them when it is the
// merge-base. ok is false before the first hand-off and when that head is not in the
// history (it was rewritten). The list is in date order: with merges the number is near,
// not exact (it runs no git of its own on every redraw).
func (m *Model) commitsSinceReview() (n int, ok bool) {
	if m.ov == nil || m.ov.ReviewedOID == "" {
		return 0, false
	}
	if m.ov.ReviewedOID == m.ov.BaseOID {
		return len(m.commits), true
	}
	for i, c := range m.commits {
		if c.OID == m.ov.ReviewedOID {
			return len(m.commits) - 1 - i, true
		}
	}
	return 0, false
}

// overviewLines are the overview's tab (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 2 章):
// on the left the PR's description, on the right the rest (GitHub, CI, the reviewers, the
// approval, the files), folded to its width; the split is moved, or one of the two shown
// alone, in overview_split.go. Under a width of 100 the right comes below the left. Below
// both, the whole width: a published change's rounds, the thread lists (listsThreads), and
// the commits. o's selected thread line (selLine) and the rows' lines (rowAt) are where they
// are in what is returned.
func (m *Model) overviewLines(o *overviewView, w int) []string {
	var body []string
	local := beforePR(m.ov)
	switch {
	case w < navWide:
		if local {
			// How the review goes before the description, which may be long (local-canvas
			// design-review.md 1.1).
			body = append(append(m.overviewHead(w), m.ovStackLines(w, false)...), m.reviewStatusLines(w, m.opt.Now())...)
			body = append(append(body, m.overviewDesc(w)...), m.overviewSent(w)...)
			body = append(append(body, m.commitLines(w, true)...), m.askBox(w, m.opt.Now())...)
			body = append(body, m.filesAndThreads(w)...)
		} else {
			// The stack before the description, which may be long (as the local one's).
			body = append(append(m.overviewHead(w), m.ovStackLines(w, false)...), m.overviewDesc(w)...)
			body = append(body, m.overviewRight(w)...)
		}
	case o.side != ovBoth:
		body = m.overviewAlone(o.side, w)
	default:
		lw, rw := splitWidths(w, m.splitAt(w))
		left, right := m.overviewLeft(lw), m.rightColumn(rw)
		for i := 0; i < max(len(left), len(right)); i++ {
			var l, r string
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			body = append(body, fitWidest(fit(l, lw), lw)+stDim.Render(gl().Sep)+cut(r, rw))
		}
	}
	if a := m.autoLinkLines(w); len(a) > 0 {
		body = append(a, body...)
	}
	for i := range body {
		body[i] = strings.ReplaceAll(body[i], nbsp, " ") // (keepWords': the lines are folded)
	}
	o.selLine, o.rowAt = -1, nil
	if local {
		return body // (its commits are above)
	}
	if m.ov.State == "published" {
		body = append(body, m.roundLines(w)...)
	}
	if listsThreads(m.ov) {
		at := len(body)
		body = append(body, m.ghThreadLines(o, w)...)
		if o.selLine >= 0 {
			o.selLine += at
		}
		for i := range o.rowAt {
			o.rowAt[i] += at
		}
	}
	// The commits are as wide as the screen: a fix commit names its thread after it.
	return append(append(body, m.commitLines(w, false)...), m.nextLines(w)...)
}

// prDescription is the PR's title and description to show on the overview: the PR's as the
// last sync copied them (pr_snapshots), the change's own before it has a PR. read is false
// for a PR not read yet; from names who wrote it ("" for the user, or for no PR).
func (m *Model) prDescription() (title, body termsafe.Text, from string, fromPR, read bool) {
	ov := m.ov
	hasPR := ov.State == "published" || isTheirs(ov.BoardItem)
	if !hasPR {
		return ov.Title, ov.Body, "", false, true
	}
	pr := ov.PR
	if pr == nil {
		return ov.Title, "", "", true, false
	}
	title, body = pr.Title, pr.Body
	if title == "" {
		title = ov.Title
	}
	if body == "" && pr.Title == "" {
		body = ov.Body // a sync before the copy of the title and body (#166)
	}
	if pr.Author != nil {
		from = oneLine(pr.Author.Login)
	}
	return title, body, from, true, true
}

// overviewLeft is the overview's left column of w cells: the title, the branches, the PR's
// description (drawn, or raw with m) and the agent's summary.
func (m *Model) overviewLeft(w int) []string {
	return append(m.overviewHead(w), m.overviewDesc(w)...)
}

// overviewHead is the change's title, its branches and size, who started it and its
// references, each in its color, and a blank line that sets them apart from what comes
// after (#313, openspec/changes/archive/2026-12-24-overview-reading design.md 2). The lines are folded first
// and styled one by one, so that a line folded keeps its color.
func (m *Model) overviewHead(w int) []string {
	ov := m.ov
	title, _, _, _, _ := m.prDescription()
	part := func(s string, st lipgloss.Style) headPart { return headPart{text: s, style: st} }
	sep := headPart{text: tSep.In(m.lang), style: stDim, sep: true}
	state := []headPart{part(oneLine(ov.Head), stHunk), part(own(" → "), stDim), part(oneLine(ov.Base), stHunk)}
	if m.diff != nil {
		add, del := 0, 0
		for _, s := range m.stats {
			add, del = add+s[0], del+s[1]
		}
		state = append(state, sep, part("+"+itoa(add), stAdd), part(" ", stDim), part("−"+itoa(del), stDel))
		if m.stackShown() != nil {
			state = append(state, sep, part(tStackThisLayer.In(m.lang), stDim))
		}
	}
	made := styled(whoStyle(ov.BoardItem).Render, foldHead(whoMade(m.lang, ov.BoardItem), w-1))
	out := styled(stTitle.Render, foldHead(oneLine(title), w-1))
	if beforePR(ov) {
		state = append([]headPart{part(tOvBeforePR.In(m.lang), stDim), sep}, state...)
		out = append(append(out, headLine(state, w-1)...), made...)
	} else {
		out = append(append(out, made...), headLine(state, w-1)...)
	}
	if refs := refsLine(m.lang, ov.ChangeSummary, w-1); refs != "" {
		out = append(out, refs) // (#216, design.md 6.1)
	}
	return append(out, "")
}

// foldHead is s, plain text on one line, folded to lines of at most w cells: the first after
// a space, the next put in by three. The spaces are put after the folding, so that a text with
// no space to fold at (Japanese) is not folded at them.
func foldHead(s string, w int) []string {
	s = strings.TrimSpace(s)
	line, _, _ := strings.Cut(wrapCells(s, max(w-1, 2)), "\n")
	out := []string{" " + line}
	rest := strings.TrimSpace(strings.TrimPrefix(s, line))
	if rest == "" || line == "" {
		return out
	}
	for _, l := range strings.Split(wrapCells(rest, max(w-3, 2)), "\n") {
		out = append(out, "   "+strings.TrimLeft(l, " "))
	}
	return out
}

// headPart is a piece of a line of the overview's head: plain text on one line, and its
// style. The spaces at its ends separate it from its neighbors.
type headPart struct {
	text  string
	style lipgloss.Style
	sep   bool // it only separates its neighbors: left out where the line is folded
}

// headLine is parts put from the left in lines of at most w cells, after a space. A part
// that does not fit goes to the next line, put in by three spaces as reflow does; one longer
// than a line is broken anywhere. A line folded to does not begin with a part's own spaces,
// and a line folded does not end with a separator.
func headLine(parts []headPart, w int) []string {
	const first, next = 1, 3
	var out []string
	line, at := strings.Repeat(" ", first), first
	empty := true // nothing but the indent is on line
	put := func(s string, st lipgloss.Style) {
		line, at, empty = line+st.Render(s), at+cellWidth(s), false
	}
	fold := func() {
		out = append(out, line)
		line, at, empty = strings.Repeat(" ", next), next, true
	}
	var held *headPart // the separator put with the part after it, or not at all (#413)
	for _, p := range parts {
		if p.sep {
			held = &p
			continue
		}
		if held != nil {
			if !empty && at+cellWidth(held.text)+cellWidth(strings.TrimRight(p.text, " ")) <= w {
				put(held.text, held.style)
			} else if !empty {
				fold()
			}
			held = nil
		}
		text := p.text
		if empty {
			text = strings.TrimLeft(text, " ")
		}
		if at+cellWidth(text) > w {
			if s := strings.TrimRight(text, " "); at+cellWidth(s) <= w {
				text = s // the part after it is folded
			} else {
				if !empty {
					fold()
				}
				text = strings.TrimLeft(text, " ")
			}
		}
		for at+cellWidth(text) > w {
			piece, _, _ := strings.Cut(hardwrapCells(text, max(w-at, 2), true), "\n")
			if piece == "" || len(piece) >= len(text) {
				break
			}
			put(piece, p.style)
			fold()
			text = text[len(piece):]
		}
		if text != "" {
			put(text, p.style)
		}
	}
	return append(out, line)
}

// overviewDesc is the change's description under its heading (drawn, or raw with m) and the
// agent's summary.
func (m *Model) overviewDesc(w int) []string {
	ov := m.ov
	_, desc, from, fromPR, read := m.prDescription()
	head := tOvChangeBody.In(m.lang)
	if fromPR {
		head = tOvDescription.In(m.lang)
		if from != "" {
			head = tOvDescOf.F(m.lang, from)
		}
	}
	hint := tOvDrawnHint.In(m.lang)
	if m.raw {
		hint = tOvRawHint.In(m.lang)
	}
	var threads []string
	if beforePR(ov) {
		// What the text is and c, which writes on it, come first: with little room m's hint
		// goes, then what the draft is of (both keys are in ?).
		long, short, write := tOvDraftBody.In(m.lang), tOvDraftShort.In(m.lang), tOvWriteHint.In(m.lang)
		drawn := hint
		head, hint = short, ""
		for _, s := range []string{long + write + drawn, long + write, short + write} {
			if cellWidth(s)+3 <= w-1 {
				head = s
				break
			}
		}
		if open, waiting := m.bodyThreads(); open > 0 {
			line := tOvBodyThreads.F(m.lang, open)
			if waiting > 0 {
				line = tOvBodyThreadsProp.F(m.lang, open, gl().Agent, waiting)
			}
			threads = []string{cut(line, w-1)}
		}
	}
	body := append([]string{rule(head+hint, w-1)}, threads...)
	switch {
	case !read:
		body = append(body, stDim.Render(cut(tOvNotRead.In(m.lang), w-1)))
	case desc == "":
		body = append(body, stDim.Render(cut(tOvNoBody.In(m.lang), w-1)))
	default:
		body = append(body, mdLines(m, desc, "  ", w-1, m.raw)...)
	}
	if ov.LastRoundMessage != "" {
		body = append(body, " "+gl().Agent+" "+tOvAgentSummary.F(m.lang, ov.LastRound))
		lines := mdLines(m, ov.LastRoundMessage, "   ", w-1, m.raw)
		if len(lines) > 4 {
			lines = append(lines[:4], "   "+gl().Ellipsis)
		}
		body = append(body, lines...)
	}
	return body
}

// isRule is whether plain is a line rule drew: in the ASCII set, whose line "-" begins
// other lines too, one that ends in the line as well (a rule is drawn across).
func isRule(plain string) bool {
	r := gl().Rule
	if !strings.HasPrefix(plain, r) {
		return false
	}
	return !gl().ascii || strings.HasSuffix(strings.TrimRight(plain, " "), r+r)
}

// reflowWidth is the width the lines of a column are made at before reflow folds them to
// the column: wide enough that nothing of them is cut.
const reflowWidth = 400

// reflow is lines folded to w cells: a rule made again across w (its title kept), a longer
// line wrapped, its next lines put in by three spaces; the spaces at a line's end dropped.
// The lines are the screens' own (their text terminal-safe already, their colors yugao's).
func reflow(lines []string, w int) []string {
	var out []string
	for _, l := range lines {
		plain := ansi.Strip(l)
		if isRule(plain) {
			r := gl().Rule
			title := strings.TrimSpace(strings.TrimRight(plain, r+" "))
			title = strings.TrimSpace(strings.TrimPrefix(title, r))
			out = append(out, rule(title, w))
			continue
		}
		if strings.TrimSpace(plain) == "" {
			out = append(out, "")
			continue
		}
		if cellWidth(l) <= w {
			out = append(out, l)
			continue
		}
		l = strings.TrimRight(l, " ")
		if cellWidth(l) <= w {
			out = append(out, l)
			continue
		}
		wrapped := wrapCells(l, w)
		for i, p := range strings.Split(wrapped, "\n") {
			if i > 0 {
				p = "   " + strings.TrimLeft(p, " ")
				// Put in, it may be too long again: folded between words where it can be.
				for j, q := range strings.Split(wrapCells(p, w), "\n") {
					if j > 0 {
						q = "   " + strings.TrimLeft(q, " ")
					}
					if strings.TrimSpace(ansi.Strip(q)) != "" {
						out = append(out, strings.Split(hardwrapCells(q, w, true), "\n")...)
					}
				}
				continue
			}
			out = append(out, p)
		}
	}
	return out
}

// overviewRight is the overview's right column of w cells: the pull request on GitHub (its
// state, CI, the reviewers), the approval and what was sent, the files and, before the PR,
// the local threads.
func (m *Model) overviewRight(w int) []string {
	ov := m.ov
	body := m.askBox(w, m.opt.Now())
	published := ov.State == "published"
	if published {
		if ov.PRURL != "" {
			body = append(body, cut("   ⟨"+oneLine(ov.PRURL)+"⟩", w))
		}
		if l := m.editLine(w); l != "" {
			body = append(body, l)
		}
		if m.publishSent() {
			// What was just sent comes first (local-canvas design-publish.md 2 章).
			return append(append(append(body, m.overviewSent(w)...), m.ghLines(w)...), m.filesAndThreads(w)...)
		}
		body = append(body, m.ghLines(w)...)
	}
	return append(append(body, m.overviewSent(w)...), m.filesAndThreads(w)...)
}

// overviewSent is what the overview says of a pull request linked, of what was sent and of
// what is wrong with reading git.
func (m *Model) overviewSent(w int) []string {
	ov := m.ov
	var body []string
	if l := m.linkLine(w); l != "" {
		body = append(body, l)
	}
	if isTheirs(ov.BoardItem) {
		body = append(body, m.theirsLines(w)...)
	}
	body = append(body, m.overviewOutbox(w)...)
	switch {
	case m.gitErr != "":
		body = append(body, m.gitErrLine(w)...)
	case m.diff == nil:
		body = append(body, tOvLoadingDiff.In(m.lang))
	}
	return body
}

// commitsShown is how many of the commits the overview lists: the older ones are counted.
const commitsShown = 8

// commitLines are the overview's commits, the newest first, each with when it was made and
// a fix commit with its threads: after it, or (stacked: a narrow column) under it.
func (m *Model) commitLines(w int, stacked bool) []string {
	var body []string
	title := tOvCommits.F(m.lang, len(m.commits))
	if n, ok := m.commitsSinceReview(); ok {
		title = tOvCommitsSince.F(m.lang, len(m.commits), n) // design.md 3.2
	}
	body = append(body, rule(title, w))
	fixes := m.fixedBy()
	cs := slices.Clone(m.commits)
	slices.Reverse(cs)
	older := 0
	if len(cs) > commitsShown+1 {
		cs, older = cs[:commitsShown], len(cs)-commitsShown
	}
	// The times are a column right of the subjects: as wide as the longest of each, the
	// subjects cut to leave the times (and, after them, the fixed threads) their room.
	now := m.opt.Now()
	whens := make([]string, len(cs))
	subject, when, fixed := 0, 0, false
	for i, c := range cs {
		if !c.At.After(now) {
			whens[i] = ago(m.lang, now, c.At)
		}
		subject, when = max(subject, cellWidth(oneLine(c.Subject))), max(when, cellWidth(whens[i]))
		fixed = fixed || len(fixes[c.OID]) > 0
	}
	const before = 3 + 7 + 2 // the margin, the id, the gap
	room := w - before
	if fixed && !stacked {
		room = max(w/2, 20) - before
	}
	if when > 0 {
		room -= when + 2
	}
	subject = min(subject, max(room, 4))
	for i, c := range cs {
		line := "   " + shortOID(c.OID) + "  " + fit(c.Subject, subject)
		if when > 0 {
			line += "  " + fit(whens[i], when)
		}
		// A fix commit points at its threads (design.md 3.2).
		to := ""
		if ths := fixes[c.OID]; len(ths) > 0 {
			to = gl().RightArrow + " " + short(ths[0].ID) + " " + firstLine(ths[0])
			if len(ths) > 1 {
				more := " " + tOvMoreThreads.F(m.lang, len(ths)-1)
				if stacked {
					to = cut(to, w-before-cellWidth(more))
				}
				to += more
			}
		}
		switch {
		case to == "":
			line = strings.TrimRight(line, " ")
		case !stacked:
			line += "  " + to
		}
		body = append(body, cut(line, w))
		if to != "" && stacked {
			body = append(body, cut(strings.Repeat(" ", before)+to, w))
		}
	}
	if older > 0 {
		body = append(body, stDim.Render("   "+gl().Ellipsis+" "+tOvMoreCommits.F(m.lang, older)))
	}
	return body
}

// filesAndThreads are the overview's files (whose heading names the diff's tab) and, where
// the overview has no lists of the threads below (listsThreads), the local threads.
func (m *Model) filesAndThreads(w int) []string {
	ov := m.ov
	var body, files, threads []string
	nfiles := 0
	if m.diff != nil {
		nfiles = len(m.diff.Files)
		for i, f := range m.diff.Files {
			add, del := m.fileStat(i)
			p := oneLine(f.Path)
			if f.OldPath != "" {
				p = oneLine(f.OldPath) + own(" → ") + p
			}
			files = append(files, "   "+statusLetter(f.Status)+" "+p+"  +"+itoa(add)+" -"+itoa(del))
		}
	}
	// Counted as the CLI counts them (review show): an addressed thread is not unresolved.
	unresolved, addressed := 0, 0
	place := 14 // the places' column: a file's name and its line are not cut
	for _, th := range ov.Threads {
		if !th.IsGitHub() {
			place = max(place, min(cellWidth(where(m.lang, th)), 30))
		}
	}
	for _, th := range ov.Threads {
		if th.IsGitHub() {
			continue // in the GitHub part
		}
		switch {
		case onlyDrafts(th):
		case th.State == "open":
			unresolved++
		case th.State == "addressed":
			addressed++
		}
		threads = append(threads, " "+threadStyle(th).Render(threadMark(th))+" "+short(th.ID)+" "+fit(cutFront(where(m.lang, th), place), place)+" "+fit(firstLine(th), 16)+" "+
			paint(threadStyle(th), threadState(m.lang, th)))
	}
	ftitle := tOvFilesTab.F(m.lang, nfiles)
	ttitle := tOvThreads.F(m.lang, unresolved, len(threads))
	if addressed > 0 {
		ttitle = tOvThreadsAddressed.F(m.lang, unresolved, addressed, len(threads))
	}
	if listsThreads(ov) {
		// The threads are listed below, GitHub's and the local ones apart.
		body = append(body, rule(ftitle, w))
		for _, f := range files {
			body = append(body, cut(f, w))
		}
		return body
	}
	body = append(body, rule(ftitle, w))
	for _, f := range files {
		body = append(body, cut(f, w))
	}
	body = append(body, rule(ttitle, w))
	for _, t := range threads {
		body = append(body, cut(t, w))
	}
	return body
}

// title is the branches, the repository and whose turn it is.
func (*overviewView) title(m *Model) string {
	w := max(m.width, 20)
	if m.ov == nil {
		return tLoading.In(m.lang)
	}
	ov := m.ov
	head := oneLine(ov.Head) + own(" → ") + oneLine(ov.Base)
	if m.opt.LocalBaseMark != "" {
		head += " (" + m.opt.LocalBaseMark + ")"
	}
	if ov.Repo != "" {
		head += " (" + oneLine(ov.Repo) + ")"
	}
	if ov.PR != nil && ov.PR.ViewerLogin != "" {
		head += "  @" + oneLine(ov.PR.ViewerLogin)
	}
	if beforePR(ov) {
		return m.localTitle(head, w-1)
	}
	if ov.State == "published" && !isTheirs(ov.BoardItem) {
		return m.publishedTitle(head, w-1)
	}
	return spread(head, m.turnText(ov.BoardItem), w-1)
}

func (o *overviewView) lines(m *Model, w, room int) []string {
	if m.ov == nil {
		return nil
	}
	lines := m.overviewLines(o, w)
	o.keepPlace(m)
	// The selected thread stays on the screen.
	if l := o.selLine; listsThreads(m.ov) && l >= 0 && o.selMoved {
		o.selMoved = false
		if l < o.off {
			o.off = l
		} else if l >= o.off+room {
			o.off = l - room + 1
		}
	}
	if b := o.back; b != nil {
		o.off, o.selOn = b.off, b.selOn
		if m.diff != nil || m.gitErr != "" {
			o.back = nil
		}
	}
	o.off = max(min(o.off, len(lines)-room), 0)
	o.from, o.to = o.off, o.off+room
	if listsThreads(m.ov) && isTheirs(m.ov.BoardItem) {
		// The selection goes out with its row, and is there at first when the lists show
		// without scrolling.
		seen := o.onScreen(o.sel)
		o.selOn = seen && (o.selOn || o.off == 0)
		if o.selOn {
			lines[o.selLine] = selLine(lines[o.selLine], w, true)
		}
	}
	return lines[o.off:]
}

func (o *overviewView) key(m *Model, s string) tea.Cmd {
	o.back = nil
	switch s {
	case "<", ">", "=": // (pressed again before the drawing: the place is still the first one's)
	default:
		o.kept = nil
	}
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "A":
		return m.askChange()
	case "@":
		return m.openAsk("")
	case "a":
		return m.openArtifacts()
	}
	if m.ov != nil {
		if cmd, ok := m.ghOverviewKey(o, s); ok {
			return cmd
		}
	}
	switch s {
	case "j", "down":
		o.off++
		return nil
	case "k", "up":
		o.off = max(o.off-1, 0)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		o.off = max(o.off+pageStep(m.roomInTab(o.keys(m)), s), 0)
		return nil
	case "home":
		o.off, o.selMoved = 0, false
		return nil
	case "G", "end":
		o.off, o.selMoved = 1<<30, false
		return nil
	case "m":
		toggleRaw(m)
		return nil
	case "<", ">", "=", "z":
		return o.splitKey(m, s)
	}
	ov := m.ov
	if ov == nil {
		return nil
	}
	if s == "O" {
		m.openKey() // the user's command (opencmd.go)
		return nil
	}
	if isTheirs(ov.BoardItem) {
		// Another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md):
		// F fetches its new push, g syncs it; what is one's own PR's is not offered.
		switch s {
		case "F":
			if ov.State != "open" {
				m.setStatus(tNotOpen.In(m.lang))
				return nil
			}
			return m.fetchTheirs(ov.ID)
		case "S":
			return m.sendTheirs("")
		case "r", "x", "o":
			if cmd, ok := m.publishOverviewKey(s); ok {
				return cmd
			}
			return nil
		case "E":
			m.setStatus(tOvEditOwnOnly.In(m.lang))
			return nil
		case "P", "B", "M":
			m.setStatus(tOvNotOnTheirs.In(m.lang))
			return nil
		}
	}
	if cmd, ok := m.publishOverviewKey(s); ok {
		return cmd
	}
	if cmd, ok := m.ffOverviewKey(s); ok {
		return cmd
	}
	switch s {
	case "d":
		// The diff's tab of the review screen (tabs.go): the stack does not grow.
		if t, ok := m.top().(*tabsView); ok {
			return t.switchTo(m, tabDiff)
		}
		m.pushView(m.dview)
		return tea.Batch(m.loadGit(false), m.loadRange(false))
	case "t":
		// The threads are the comments' tab now (tasks.md 4.4).
		if t, ok := m.top().(*tabsView); ok {
			return t.switchTo(m, tabComments)
		}
		tabs := m.newTabs(tabComments)
		m.pushView(tabs)
	case "C":
		return m.openWholeComment()
	case "R":
		// The references outside (refs.go): any change, another person's and a closed one too.
		return m.openRefs()
	case "s":
		return m.askHandOff()
	case "T":
		if !m.localWritable() || ov.Turn != "agent" {
			m.setStatus(tOvTakeBackOnly.In(m.lang))
			return nil
		}
		id := ov.ID
		m.tookBack[id] = true // the turn coming back is not the agent's request
		return m.write(tOvTookBack.In(m.lang), func(ctx context.Context) error {
			return m.opt.Review.TakeBack(ctx, me, id)
		}, nil)
	case "X":
		if ov.State != "open" {
			m.setStatus(tNotOpen.In(m.lang))
			return nil
		}
		id := ov.ID
		m.ask(tOvAskClose.In(m.lang), func() tea.Cmd {
			return m.write(tOvClosed.In(m.lang), func(ctx context.Context) error {
				return m.opt.Review.Close(ctx, me, id)
			}, nil)
		})
	}
	return nil
}

// localWritable reports whether the open change takes the local exchange: open, or
// published with its pull request not closed (design.md 4.1).
func (m *Model) localWritable() bool {
	return m.ov != nil && (m.ov.State == "open" || (m.ov.State == "published" && !m.prClosed()))
}

// pasteLine is what the user pastes to a new agent session after handing a published
// change (design.md 4.6).
func pasteLine(l i18n.Lang, ov *readmodel.Overview) string {
	return tPasteLine.F(l, oneLine(ov.Head), ov.ID, oneLine(ov.Head))
}

// askTakeBack asks, on the agent's turn, before taking the turn back and going on to the
// confirmation screen open brings up (openspec/changes/archive/2026-12-24-turn-return design.md
// 1.2・4 章). timed and untimed are the question with and without how long ago it was handed
// over. What came from the agent's side (a screen asked for from outside) does not ask:
// refuse is said and the turn stays.
func (m *Model) askTakeBack(timed, untimed i18n.Text, refuse error, open func(*Model) tea.Cmd) tea.Cmd {
	ov, l := m.ov, m.lang
	if m.remoteConfirm != "" {
		m.setErr(refuse)
		return nil
	}
	waiting := ov.NeedsAgent
	if ov.State == "published" || isTheirs(ov.BoardItem) {
		for _, th := range m.ghThreads() {
			if th.NeedsAgent {
				waiting++
			}
		}
	}
	text := untimed.F(l, waiting)
	if !ov.HandedOffAt.IsZero() {
		text = timed.F(l, ago(l, m.opt.Now(), ov.HandedOffAt), waiting)
	}
	id, round, taken := ov.ID, ov.Round, tOvTookBack.In(l)
	m.ask(text, func() tea.Cmd {
		// The turn coming back is not the agent's request; marked before the write, as T does,
		// for the list may be read again first.
		marked := !m.tookBack[id] // (not by a y before this one, still being written)
		m.tookBack[id] = true
		at := m.askedHere()
		return m.track(func() tea.Msg {
			took, err := m.opt.Review.TakeBackRound(m.ctx, me, id, round)
			if err != nil {
				return doneMsg{err: err}
			}
			done := doneMsg{then: func(m *Model) tea.Cmd {
				if m.changeID != id || m.ov == nil {
					return nil // the user went on to another change
				}
				return m.askedFrom(at, open)
			}}
			if took {
				done.status = taken
			} else if marked {
				// It had come back already: the next request is told of again.
				done.after = func(m *Model) { delete(m.tookBack, id) }
			}
			return done
		})
	})
	return nil
}

// askHandOff asks before handing the drafts and the threads that wait for the agent
// (design.md 3.6); for a published change, it lists the GitHub threads not handed too. On the
// agent's turn it asks to take the turn back and hand them over again.
func (m *Model) askHandOff() tea.Cmd {
	ov := m.ov
	if !m.localWritable() {
		if ov != nil && ov.State == "published" {
			m.setErr(app.ErrPRNotOpen)
		} else {
			m.setStatus(tNotOpen.In(m.lang))
		}
		return nil
	}
	ghNeeds, outsiders, bots, own := 0, 0, 0, 0
	if ov.State == "published" {
		for _, th := range m.ghThreads() {
			g := th.GitHub
			switch {
			case th.NeedsAgent:
				ghNeeds++
			case g == nil || th.State != "open" || g.Gone || !g.Held || g.Hold == string(review.HoldHold):
			case g.HoldReason == "bot":
				bots++
			case g.HoldReason == "outsider":
				outsiders++
			case g.HoldReason == "own":
				own++
			}
		}
	}
	if ov.Drafts == 0 && ov.NeedsAgent == 0 && ghNeeds == 0 {
		m.setStatus(tOvHandNothing.In(m.lang))
		return nil
	}
	l := m.lang
	var parts []string
	if ov.Drafts > 0 {
		parts = append(parts, tHandDrafts.N(l, ov.Drafts, ov.Drafts))
	}
	if ov.NeedsAgent > 0 {
		parts = append(parts, tHandWaiting.N(l, ov.NeedsAgent, ov.NeedsAgent))
	}
	if ghNeeds > 0 {
		parts = append(parts, tHandGitHub.N(l, ghNeeds, ghNeeds))
	}
	var kept []string
	if outsiders > 0 {
		kept = append(kept, tKeptOutsiders.N(l, outsiders, outsiders))
	}
	if bots > 0 {
		kept = append(kept, tKeptBots.N(l, bots, bots))
	}
	if own > 0 {
		kept = append(kept, tKeptOwn.N(l, own, own))
	}
	what, left := strings.Join(parts, tHandAnd.In(l)), strings.Join(kept, tHandKeptSep.In(l))
	again, since := ov.Turn == "agent", ago(l, m.opt.Now(), ov.HandedOffAt)
	var text string
	switch timed := !ov.HandedOffAt.IsZero(); {
	case !again && left == "":
		text = tHandAsk.F(l, what)
	case !again:
		text = tHandAskKept.F(l, what, left)
	case timed && left == "":
		text = tHandAgain.F(l, since, what)
	case timed:
		text = tHandAgainKept.F(l, since, what, left)
	case left == "":
		text = tHandAgainNoTime.F(l, what)
	default:
		text = tHandAgainKeptNoTime.F(l, what, left)
	}
	id, round, published := ov.ID, ov.Round, ov.State == "published"
	line := pasteLine(l, ov)
	m.ask(text, func() tea.Cmd {
		tell := m.nudgeStarter()
		return m.write(tHandedOff.In(l), func(ctx context.Context) error {
			var err error
			if again {
				_, err = m.opt.Review.HandOffAgain(ctx, me, id, round)
			} else {
				_, err = m.opt.Review.HandOff(ctx, me, id)
			}
			if err == nil {
				tell(ctx, "")
			}
			return err
		}, func(m *Model) {
			m.handedOff = m.status // the status this hand-off put (doneMsg sets it first)
			if published {
				if m.paste == nil {
					m.paste = map[string]string{}
				}
				m.paste[id] = line
				delete(m.pasteAsk, id)
			}
			m.nudgeAgain(id)
		})
	})
	return nil
}
