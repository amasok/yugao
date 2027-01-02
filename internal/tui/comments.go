package tui

// The comments' tab of the review screen (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 4
// 章): the open change's threads by their state (R3-2c) or by time (R3-2), with the marks
// of their state (review.ThreadStatus, as the overview's Thread.Status carries it).
//
// The marks are yugao's: they are drawn in their own columns from the thread's status,
// never from a comment's text. What a comment says (another person's text, which may
// begin with "● あなた:") is drawn whole under its thread's row, in a frame headed by its
// writer from the author column (commentbox.go, #204), through termsafe.

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// commentsTab is the comments' tab (a view): the order, the mark filtered on, the thread
// under the cursor (by id, so that it stays on it when the threads are read again), the
// comment selected in it, and the scroll.
type commentsTab struct {
	byTime bool
	filter review.StatusMark // "": all
	cur    int
	sel    string
	ccur   int // the comment selected in the cursor's thread (n/p)
	// The scroll: the entry the view starts in and the line in it.
	top, topLine int
	// As last drawn: the room, and whether the comment selected goes on above or below it.
	room         int
	above, below bool
	// snap: the selection moved; the next draw shows its start (-1: j/k/n and the like) or
	// its end (1: p up onto a comment above), whatever the scroll was.
	snap int
	// drawnSel is the cursor's thread as last drawn: another one (a key, or the threads
	// read again without it) shows its start like snap -1.
	drawnSel string
	// As last drawn: the list's width, and whether a thread's row takes 2 lines (#206).
	listW int
	tall  bool
}

// showsMD: the comments are drawn as Markdown (#204).
func (*commentsTab) showsMD(*Model) bool { return true }

func (*commentsTab) hidesMD(*Model) bool { return true }

// stateGroups are the groups of the order by state, in the order shown: a thread is in the
// first whose mark it has.
var stateGroups = []review.StatusMark{review.StatusUnreplied, review.StatusNew, review.StatusWaiting,
	review.StatusFixed, review.StatusOthers, review.StatusResolved}

// markNames are the marks' names (the filter's labels and the groups' headings).
var markNames = map[review.StatusMark]i18n.Text{
	review.StatusNew: tMarkNew, review.StatusUnreplied: tMarkUnreplied, review.StatusWaiting: tMarkWaiting,
	review.StatusFixed: tMarkFixed, review.StatusResolved: tMarkResolved, review.StatusOthers: tMarkOthers,
}

// hasMark reports whether th's status has mark mk.
func hasMark(th readmodel.Thread, mk review.StatusMark) bool {
	return slices.Contains(th.Status, string(mk))
}

// writerName is who wrote c, from its author column (never its text): "you" for the user
// and the viewer's own GitHub comment, the login (without "github:") for another.
func writerName(l i18n.Lang, c readmodel.Comment) string {
	if c.AuthorKind == "user" || (c.GitHub != nil && c.GitHub.Mine) {
		return tRoleYou.In(l)
	}
	return oneLine(strings.TrimPrefix(c.Author.String(), "github:"))
}

// lastWord is th's last comment that is not a draft (nil: none).
func lastWord(th readmodel.Thread) *readmodel.Comment {
	for i := len(th.Comments) - 1; i >= 0; i-- {
		if !th.Comments[i].Draft {
			return &th.Comments[i]
		}
	}
	return nil
}

// commentTime is when c was written (zero when it does not read).
func commentTime(c readmodel.Comment) time.Time {
	t, _ := time.Parse(time.RFC3339, c.CreatedAt)
	return t
}

// maxCommentDraw is how much of one comment is drawn (design.md 7.1): the rest is left to
// the browser (o).
const maxCommentDraw = 64 << 10

// commentLines are body drawn (or raw) to width after indent, up to maxCommentDraw bytes,
// with a note when it was cut.
func commentLines(m *Model, body termsafe.Text, indent string, width int) []string {
	return commentLinesOf(m, body, indent, width, !m.hides())
}

func commentLinesOf(m *Model, body termsafe.Text, indent string, width int, whole bool) []string {
	head, cutOff := body.CutBytes(maxCommentDraw)
	out := mdLinesOf(m, head, indent, width, m.raw, whole)
	if cutOff {
		out = append(out, stDim.Render(cut(tBodyCut.In(m.lang), width)))
	}
	return out
}

// shownThreads are the open change's threads the filter keeps.
// They point into the overview (not copied: a change may have thousands).
func (c *commentsTab) shownThreads(m *Model) []*readmodel.Thread {
	if m.ov == nil {
		return nil
	}
	out := make([]*readmodel.Thread, 0, len(m.ov.Threads))
	for i := range m.ov.Threads {
		if c.filter == "" || hasMark(m.ov.Threads[i], c.filter) {
			out = append(out, &m.ov.Threads[i])
		}
	}
	return out
}

// comEntry is one entry of the list: a group's heading, or a thread (the other is nil).
type comEntry struct {
	*comGroup
	th *readmodel.Thread
}

// comGroup is a group's heading. (Apart from comEntry: a list may have thousands of those.)
type comGroup struct {
	head string
	mark review.StatusMark // the group's mark, whose color the heading has ("": none)
}

// markStyle is the color of the mark mk with its name (#363): a new reply and the user's
// turn, the others with none.
func markStyle(mk review.StatusMark) lipgloss.Style {
	switch mk {
	case review.StatusNew:
		return stNew
	case review.StatusUnreplied:
		return stThread
	}
	return lipgloss.NewStyle()
}

// entries are the list's entries in the order chosen: by state, the line threads in their
// groups and the threads on no line last; by time, every thread by its first comment.
func (c *commentsTab) entries(m *Model) []comEntry {
	ths := c.shownThreads(m)
	out := make([]comEntry, 0, len(ths)+len(stateGroups)+2)
	if c.byTime {
		slices.SortStableFunc(ths, func(a, b *readmodel.Thread) int { return firstTime(*a).Compare(firstTime(*b)) })
		for _, th := range ths {
			out = append(out, comEntry{th: th})
		}
		return out
	}
	done := make([]bool, len(ths))
	group := func(mk review.StatusMark, head string, keep func(*readmodel.Thread) bool) {
		n := 0
		for i, th := range ths {
			if !done[i] && th.Anchor != nil && keep(th) {
				n++
			}
		}
		if n == 0 {
			return
		}
		out = append(out, comEntry{comGroup: &comGroup{head + " (" + itoa(n) + ")", mk}})
		for i, th := range ths {
			if !done[i] && th.Anchor != nil && keep(th) {
				done[i] = true
				out = append(out, comEntry{th: th})
			}
		}
	}
	for _, mk := range stateGroups {
		group(mk, markNames[mk].In(m.lang), func(th *readmodel.Thread) bool { return hasMark(*th, mk) })
	}
	group("", tComRest.In(m.lang), func(*readmodel.Thread) bool { return true })
	n := 0
	for _, th := range ths {
		if th.Anchor == nil {
			n++
		}
	}
	if n > 0 {
		out = append(out, comEntry{comGroup: &comGroup{head: tComNoLine.In(m.lang) + " (" + itoa(n) + ")"}})
		for _, th := range ths {
			if th.Anchor == nil {
				out = append(out, comEntry{th: th})
			}
		}
	}
	return out
}

// firstTime is when th's first comment was written.
func firstTime(th readmodel.Thread) time.Time {
	if f := firstSay(th); f != nil {
		return f.CreatedAt // a thread made by a say (design-local.md 6.1)
	}
	if len(th.Comments) == 0 {
		return time.Time{}
	}
	return commentTime(th.Comments[0])
}

// order are the threads in the list's order (what the cursor moves over).
func (c *commentsTab) order(m *Model) []*readmodel.Thread {
	return threadsOf(c.entries(m))
}

// threadsOf are the threads of entries, in their order.
func threadsOf(entries []comEntry) []*readmodel.Thread {
	out := make([]*readmodel.Thread, 0, len(entries))
	for _, e := range entries {
		if e.th != nil {
			out = append(out, e.th)
		}
	}
	return out
}

// settle puts the cursor back on the thread it was on (sel), when it is still shown, and
// within the threads.
func (c *commentsTab) settle(m *Model, ths []*readmodel.Thread) {
	if m.ov == nil {
		return // (gone back to, the change not read yet: on sel once it is)
	}
	if c.sel != "" {
		for i := range ths {
			if ths[i].ID == c.sel {
				c.cur = i
				return
			}
		}
	}
	c.cur = max(min(c.cur, len(ths)-1), 0)
	if c.cur < len(ths) {
		c.sel = ths[c.cur].ID
	} else {
		c.sel = ""
	}
}

// selected is the thread under the cursor (nil: none).
func (c *commentsTab) selected(m *Model) *readmodel.Thread {
	ths := c.order(m)
	c.settle(m, ths)
	if c.cur < len(ths) {
		return ths[c.cur]
	}
	return nil
}

func (*commentsTab) title(m *Model) string {
	if m.ov == nil {
		return tComTitleBare.In(m.lang)
	}
	return oneLine(m.ov.Head) + " " + gl().RightArrow + " " + oneLine(m.ov.Base) + "  " + tComTitle.F(m.lang, len(m.ov.Threads))
}

// keys: design-screens.md 1.5, by the thread selected.
func (c *commentsTab) keys(m *Model) string {
	filter := tKeyFilter
	if c.filter != "" {
		filter = tKeyUnfilter
	}
	// The thread kept selected, found without ordering them all again (a change may have
	// thousands, and the line is made for each frame).
	sel := m.findThread(c.sel)
	if sel == nil || (c.filter != "" && !hasMark(*sel, c.filter)) {
		sel = c.selected(m)
	}
	if sel == nil {
		if c.filter != "" {
			return hintJoin(m.lang, tKeyUnfilter, tKeyWholeComment)
		}
		return hintJoin(m.lang, tKeyWholeComment)
	}
	th := *sel
	items := []i18n.Text{tKeyOpenThread}
	switch {
	case th.Question:
		items = append(items, tKeyTalk) // (never a reply to GitHub)
	case canReply(th):
		items = append(items, tKeyReplyIt)
	}
	if canResolve(th) {
		items = append(items, tKeyResolveIt)
	}
	switch {
	case th.Anchor != nil:
		items = append(items, tKeyToDiff)
	case th.About != nil:
		items = append(items, tBodyKeyOpen)
	}
	return hintJoin(m.lang, append(items, filter)...)
}

// canReply reports whether r writes on th (writeOn): a GitHub thread that takes a reply, a
// local thread of one's own change always (its talk with the agent, design-local.md 3 章),
// another local thread that is not drafts only.
func canReply(th readmodel.Thread) bool {
	if th.GitHub != nil {
		return th.GitHub.CanReply
	}
	return th.Talk != nil || !onlyDrafts(th)
}

// canResolve reports whether X resolves th or takes it back (resolveThread): a local
// thread with a word sent (a comment, or a word of its talk).
func canResolve(th readmodel.Thread) bool {
	if g := th.GitHub; g != nil {
		return g.Subject != string(review.SubjectConversation) && (g.ResolveChosen || (g.Mine && g.CanResolve))
	}
	return !onlyDrafts(th) || (th.Talk != nil && th.Talk.Says > 0)
}

func (*commentsTab) help(m *Model) []string { return helpOf(m, tComHelp) }

// comSideWide is the width from which the selected thread is told on the right.
const comSideWide = 120

// comSide is the right column's width.
const comSide = 34

func (c *commentsTab) lines(m *Model, w, room int) []string {
	if m.ov == nil {
		return []string{" " + tFixLoading.In(m.lang)}
	}
	head := c.filterBar(m, w)
	room = max(room-len(head), 1)
	lw := w
	if w >= comSideWide {
		lw = w - comSide - 3
	}
	entries := c.entries(m)
	ths := threadsOf(entries)
	c.settle(m, ths)
	body := c.listLines(m, entries, lw, room)
	if w >= comSideWide {
		var sel *readmodel.Thread
		if c.cur < len(ths) {
			sel = ths[c.cur]
		}
		body = sideBySide(body, c.sideLines(m, sel, comSide+1), lw-1, comSide, room)
	}
	return append(head, body...)
}

// filterBar is the line of the marks to filter on, with their numbers, and the column
// heads.
func (c *commentsTab) filterBar(m *Model, w int) []string {
	n := readmodel.ThreadStateCounts{}
	for _, th := range m.ov.Threads {
		for _, s := range th.Status {
			switch review.StatusMark(s) {
			case review.StatusNew:
				n.New++
			case review.StatusUnreplied:
				n.Unreplied++
			case review.StatusWaiting:
				n.Waiting++
			case review.StatusFixed:
				n.Fixed++
			case review.StatusResolved:
				n.Resolved++
			case review.StatusOthers:
				n.Others++
			}
		}
	}
	counts := map[review.StatusMark]int{review.StatusNew: n.New, review.StatusUnreplied: n.Unreplied,
		review.StatusWaiting: n.Waiting, review.StatusFixed: n.Fixed, review.StatusResolved: n.Resolved, review.StatusOthers: n.Others}
	label := func(on bool, s string) string {
		if on {
			return stSectionOn.Render(s) // the band of the section shown (#206)
		}
		return s
	}
	parts := []string{tComFilter.In(m.lang), label(c.filter == "", tComAll.F(m.lang, len(m.ov.Threads)))}
	for _, mk := range review.StatusMarks {
		s := markNames[mk].In(m.lang) + " " + itoa(counts[mk])
		if c.filter != mk && counts[mk] > 0 {
			s = markStyle(mk).Render(s)
		}
		parts = append(parts, label(c.filter == mk, s))
	}
	sort := tComSortState
	if c.byTime {
		sort = tComSortTime
	}
	bar := spread(" "+strings.Join(parts, "  "), stDim.Render(sort.In(m.lang)), w-1)
	return []string{bar}
}

// listLines are the list's lines, scrolled so that the cursor's thread shows.
// entries are the list's entries, the cursor settled on them.
func (c *commentsTab) listLines(m *Model, entries []comEntry, w, room int) []string {
	if len(m.ov.Threads) == 0 {
		return []string{tComNoThreads.In(m.lang)}
	}
	if c.sel == "" {
		return []string{tComNoneFilter.In(m.lang)}
	}
	c.listW, c.tall = w, tallRows(room)
	// The cursor's entry, and the part of it to keep in sight: the comment selected (the
	// first with the thread's row above it). Only the entries in sight and those between
	// the scroll's anchor and the cursor are drawn, not every thread of the change.
	ce, k := 0, 0
	for i, e := range entries {
		if e.th != nil {
			if k == c.cur {
				ce = i
				break
			}
			k++
		}
	}
	c.ccur = max(min(c.ccur, c.shownCount(*entries[ce].th)-1), 0)
	drawn := map[int][]string{}
	get := func(i int) []string {
		if ls, ok := drawn[i]; ok {
			return ls
		}
		ls, _ := c.entryLines(m, entries[i], w, i == ce)
		drawn[i] = ls
		return ls
	}
	cl, spans := c.entryLines(m, entries[ce], w, true)
	drawn[ce] = cl
	rs, re := 0, 1
	if len(spans) > 0 {
		rs, re = spans[c.ccur][0], spans[c.ccur][1]
		if c.ccur == 0 {
			rs = 0
		}
	}
	if rs == 0 && ce > 0 && entries[ce-1].th == nil {
		rs = -1 // the group's heading above the thread with it
	}
	// P: where the view starts, in lines from the cursor's entry's first.
	const far = 1 << 30
	c.top = max(min(c.top, len(entries)-1), 0)
	var p int
	switch {
	case c.snap > 0:
		p = far // p onto the last comment of the thread above: its end in sight
	case c.snap < 0 || c.top > ce || c.sel != c.drawnSel:
		p = -far // onto the thread: its row and the comment's start in sight
	case c.top == ce:
		p = c.topLine
	default:
		sum := 0
		for i := c.top; i < ce && sum-c.topLine <= room+len(cl); i++ {
			sum += len(get(i))
		}
		p = c.topLine - sum
	}
	p = max(min(p, max(rs, re-room)), min(rs, re-room))
	// Back to an anchor (an entry and a line in it); then up to fill the room when the
	// list ends before it.
	back := func(top, line, n int) (int, int, int) {
		moved := 0
		for n > 0 {
			if line >= n {
				return top, line - n, moved + n
			}
			moved, n = moved+line, n-line
			if top == 0 {
				return 0, 0, moved
			}
			top--
			line = len(get(top))
		}
		return top, line, moved
	}
	if p >= 0 {
		c.top, c.topLine = ce, p
	} else {
		var moved int
		c.top, c.topLine, moved = back(ce, 0, -p)
		p = -moved
	}
	collect := func() []string {
		out := make([]string, 0, room)
		for i, l := c.top, c.topLine; i < len(entries) && len(out) < room; i, l = i+1, 0 {
			if ls := get(i); l < len(ls) {
				out = append(out, ls[l:min(len(ls), l+room-len(out))]...)
			}
		}
		return out
	}
	out := collect()
	if short := room - len(out); short > 0 {
		var moved int
		c.top, c.topLine, moved = back(c.top, c.topLine, short)
		if moved > 0 {
			p -= moved
			out = collect()
		}
	}
	c.room, c.above, c.below, c.snap, c.drawnSel = room, rs < p, re > p+room, 0, c.sel
	return out
}

// entryLines are an entry's lines: a group's heading, or a thread's row (the cursor's
// marked), by time its code, and every comment of it whole in a frame (cur: the comment
// selected framed so), then a blank line; and where each comment's lines are.
func (c *commentsTab) entryLines(m *Model, e comEntry, w int, cur bool) ([]string, [][2]int) {
	if e.th == nil {
		return []string{markStyle(e.mark).Bold(true).Render(cut(" "+e.head, w-1))}, nil
	}
	var out []string
	if c.tall {
		out = c.tallRow(m, *e.th, w)
	} else {
		out = []string{c.row(m, *e.th, w)}
	}
	if cur {
		for i := range out {
			out[i] = selLine(out[i], w-1, i == 0)
		}
	}
	if c.byTime && e.th.Anchor != nil {
		for _, l := range m.codeLinesIn(*e.th, w-6, nil) { // (in grey: no colours of the code)
			out = append(out, stDim.Render("      "+ansi.Strip(l)))
		}
	}
	sel := -1
	if cur {
		sel = c.ccur
	}
	boxes, spans := m.boxLinesUpTo(*e.th, w-3, sel, c.shownCount(*e.th))
	for i := range spans {
		spans[i][0] += len(out)
		spans[i][1] += len(out)
	}
	for _, l := range boxes {
		out = append(out, "  "+l)
	}
	if r := ghDraft(*e.th); r != nil && r.WithdrawSuggested {
		out = append(out, "  "+stWarn.Render(cut(" "+tSugOnThread.In(m.lang), w-3)))
	}
	if e.th.Withdrawn && ghDraft(*e.th) == nil {
		out = append(out, "  "+stDim.Render(cut(" "+tWdOnThread.In(m.lang), w-3)))
	}
	return append(out, ""), spans
}

// shownCount is how many of th's comments the tab draws (and n/p go through).
func (*commentsTab) shownCount(th readmodel.Thread) int { return tabCommentCount(th) }

// stepComment selects the next (d 1) or previous (d -1) comment, across the threads; a
// comment taller than the room is scrolled through by half a room first.
func (c *commentsTab) stepComment(m *Model, ths []*readmodel.Thread, d int) {
	half := max(c.room/2, 1)
	switch {
	case d > 0 && c.below:
		c.topLine += half
		return
	case d < 0 && c.above:
		c.topLine -= half
		return
	}
	c.above, c.below = false, false
	switch {
	case d > 0 && c.ccur+1 < c.shownCount(*ths[c.cur]):
		c.ccur++
	case d > 0 && c.cur+1 < len(ths):
		c.cur, c.ccur = c.cur+1, 0
	case d < 0 && c.ccur > 0:
		c.ccur--
	case d < 0 && c.cur > 0:
		c.cur--
		c.ccur = max(c.shownCount(*ths[c.cur])-1, 0)
		c.snap = 1
	default:
		m.setStatus(tComNoNext.In(m.lang))
	}
	c.sel = ths[c.cur].ID
}

// markCols are a thread's marks in their three columns (new, reply, fix), drawn from its
// status: the same cells whatever its comments say.
func markCols(th readmodel.Thread) string {
	cell := func(mk review.StatusMark, s string) string {
		if hasMark(th, mk) {
			return markStyle(mk).Render(s) + " "
		}
		return "  "
	}
	reply := "  "
	switch {
	case hasMark(th, review.StatusUnreplied):
		reply = cell(review.StatusUnreplied, "!")
	case hasMark(th, review.StatusWaiting):
		reply = gl().Waiting + " "
	case hasMark(th, review.StatusResolved):
		reply = "✓ "
	}
	return cell(review.StatusNew, gl().New) + " " + reply + " " + cell(review.StatusFixed, "+")
}

// threadPlace is where a thread is, as its row says it.
func threadPlace(m *Model, th readmodel.Thread) string {
	if th.Anchor != nil || th.About != nil {
		return where(m.lang, th)
	}
	if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
		return "conversation"
	}
	return tComNoLine.In(m.lang)
}

// threadWho is who started th (with their part) and who spoke last, the names in their
// writers' colors.
func threadWho(m *Model, th readmodel.Thread) string {
	who := ""
	if len(th.Comments) > 0 {
		name := writerName(m.lang, th.Comments[0])
		who = paint(writerStyle(th.Comments[0]), name)
		if r := roleWord(m.lang, th.Role); r != "" && r != name {
			who += "(" + r + ")"
		}
	} else if f := firstSay(th); f != nil {
		who = paint(kindStyle(f.AuthorKind), sayWriter(m.lang, *f)) // a thread made by a say (design-local.md 6.1)
	}
	if last := lastWord(th); last != nil && len(th.Comments) > 1 {
		who += " " + gl().RightArrow + " " + paint(writerStyle(*last), writerName(m.lang, *last))
	}
	if th.Question {
		who += tSep.In(m.lang) + tQuestionOnlyShort.In(m.lang)
	}
	return who
}

// row is a thread's line: the marks, the place, who started it and who spoke last, how
// long ago, and how many comments (their text is drawn whole below it).
func (c *commentsTab) row(m *Model, th readmodel.Thread, w int) string {
	s := " " + markCols(th) + "  " + fit(threadPlace(m, th), 22) + " "
	last := lastWord(th)
	if w >= navWide {
		s += fit(threadWho(m, th), 26) + " "
	}
	if last != nil {
		s += fit(ago(m.lang, m.opt.Now(), commentTime(*last)), 9) + " " + tComCount.N(m.lang, len(th.Comments), len(th.Comments))
	} else if r := ghDraft(th); r != nil {
		s += fit("", 9) + " " + draftStyle(r).Render("✎")
	}
	return cut(s, w-1)
}

// tallRow is a thread's row on 2 lines (#206): the marks and the place, then dim who
// started it and who spoke last, how long ago, and how many comments.
func (c *commentsTab) tallRow(m *Model, th readmodel.Thread, w int) []string {
	head := cut(" "+markCols(th)+"  "+threadPlace(m, th), w-1)
	var when, count string
	if last := lastWord(th); last != nil {
		when = ago(m.lang, m.opt.Now(), commentTime(*last))
		count = tComCount.N(m.lang, len(th.Comments), len(th.Comments))
	} else if r := ghDraft(th); r != nil {
		count = draftStyle(r).Render("✎")
	}
	return []string{head, metaLine(strings.Repeat(" ", 11), w-1, threadWho(m, th), when, count)}
}

// maxPeople is how many people the right column names.
const maxPeople = 6

// person is one who wrote on the pull request's threads: the name and the part.
type person struct {
	name string
	role review.ThreadRole
}

// style is the color of p's name, as writerStyle's.
func (p person) style() lipgloss.Style {
	switch p.role {
	case review.RoleYou:
		return stYou
	case review.RoleAgent:
		return stProposal
	case review.RoleBot:
		return lipgloss.NewStyle()
	}
	return stAuthor
}

// people are those who wrote on the open change's threads, in the order met, maxPeople at
// most, each with the part told by the comment's writer (never by whose thread it is on).
// The user is named by the login, when it is known.
func (m *Model) people() []person {
	viewer, author := "", ""
	if pr := m.ov.PR; pr != nil {
		viewer = oneLine(pr.ViewerLogin)
		if pr.Author != nil {
			author = oneLine(pr.Author.Login)
		}
	}
	if !isTheirs(m.ov.BoardItem) {
		author = viewer // (the user's first: RoleOf)
	}
	var out []person
	for _, th := range m.ov.Threads {
		for _, cm := range th.Comments {
			if len(out) >= maxPeople {
				return out
			}
			p := person{name: writerName(m.lang, cm), role: review.RoleYou}
			if mine := cm.AuthorKind == "user" || cm.GitHub != nil && cm.GitHub.Mine; mine {
				if viewer != "" {
					p.name = viewer
				}
			} else {
				kind := ""
				if cm.GitHub != nil {
					kind = cm.GitHub.AuthorType
				}
				p.role = review.RoleOf(actor.Actor(cm.Author.String()), kind, viewer, author)
			}
			if !slices.ContainsFunc(out, func(o person) bool { return strings.EqualFold(o.name, p.name) }) {
				out = append(out, p)
			}
		}
	}
	return out
}

// sideLines are the right column: the people of the pull request, and the thread selected.
func (c *commentsTab) sideLines(m *Model, th *readmodel.Thread, w int) []string {
	out := []string{stHeader.Render(cut(" "+tComPeople.In(m.lang), w-1))}
	people := m.people()
	names, roles := 0, 0
	for _, p := range people {
		names = max(names, cellWidth(p.name))
		roles = max(roles, cellWidth(roleWord(m.lang, string(p.role))))
	}
	// The parts in one column; long names are cut for the longest of them.
	names = min(names, max(w-1-2-2-roles, 1))
	for _, p := range people {
		out = append(out, cut("  "+paint(p.style(), fit(p.name, names))+"  "+stDim.Render(roleWord(m.lang, string(p.role))), w-1))
	}
	out = append(out, "", stHeader.Render(cut(" "+tComSelected.In(m.lang), w-1)))
	if th == nil {
		return out
	}
	out = append(out, cut("  "+where(m.lang, *th)+tSep.In(m.lang)+tComCount.N(m.lang, len(th.Comments), len(th.Comments)), w-1))
	var marks []string
	for _, mk := range review.StatusMarks {
		if hasMark(*th, mk) {
			s := markNames[mk].In(m.lang)
			if mk == review.StatusFixed && th.Touched != "" {
				s += " " + shortOID(th.Touched)
			}
			marks = append(marks, markStyle(mk).Render(s))
		}
	}
	if len(marks) > 0 {
		out = append(out, cut("  "+strings.Join(marks, " "), w-1))
	}
	return out
}

// sideBySide puts right beside left: left's lines cut and padded to lw cells, a rule, and
// right's, room lines at most.
func sideBySide(left, right []string, lw, rw, room int) []string {
	n := min(max(len(left), len(right)), room)
	out := make([]string, 0, n)
	for i := range n {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		// (No wider on any terminal: a proposal on the right, which a takes once shown whole,
		// is not pushed off the screen.)
		out = append(out, fitWidest(padCells(l, lw), lw)+stDim.Render(" "+gl().Sep+" ")+cut(r, rw))
	}
	return out
}

// padCells is s (styled) cut or padded to w cells.
func padCells(s string, w int) string {
	if cellWidth(s) > w {
		s = truncCells(s, w, gl().Ellipsis)
	}
	return s + strings.Repeat(" ", max(w-cellWidth(s), 0))
}

// step moves the cursor to the next (d 1) or previous (d -1) thread that has mark mk ("":
// any).
func (c *commentsTab) step(m *Model, d int, mk review.StatusMark) {
	ths := c.order(m)
	c.settle(m, ths)
	for i := c.cur + d; i >= 0 && i < len(ths); i += d {
		if mk == "" || hasMark(*ths[i], mk) {
			c.cur, c.sel = i, ths[i].ID
			c.ccur, c.above, c.below, c.snap = 0, false, false, -1
			return
		}
	}
	m.setStatus(tComNoNext.In(m.lang))
}

// pageTarget is the thread key (ctrl+d/u/f/b) moves the cursor to: the farthest whose
// row is no more than half the list's height (a whole one for f/b) of lines from the
// cursor's, the next one at least (#206). The lines are those of the threads as drawn, not
// their count: a thread whose comments take a screen is a screen.
func (c *commentsTab) pageTarget(m *Model, key string) int {
	room := c.room
	if room <= 0 {
		room = m.frameRoom(c.keys(m))
	}
	step := pageStep(room, key)
	entries := c.entries(m)
	ths := threadsOf(entries)
	if c.listW <= 0 || len(ths) == 0 {
		return pageMove(c.cur, len(ths), room, key)
	}
	ce, k := -1, 0
	for i, e := range entries {
		if e.th != nil {
			if k == c.cur {
				ce = i
				break
			}
			k++
		}
	}
	if ce < 0 {
		return c.cur
	}
	height := func(i int) int {
		ls, _ := c.entryLines(m, entries[i], c.listW, false)
		return len(ls)
	}
	target, k, dist := c.cur, c.cur, 0
	if step > 0 {
		for i := ce; i+1 < len(entries); i++ {
			dist += height(i)
			if entries[i+1].th == nil {
				continue
			}
			k++
			if dist > step {
				break
			}
			target = k
		}
		if target == c.cur && c.cur+1 < len(ths) {
			target = c.cur + 1
		}
		return target
	}
	for i := ce - 1; i >= 0; i-- {
		dist += height(i)
		if entries[i].th == nil {
			continue
		}
		k--
		if dist > -step {
			break
		}
		target = k
	}
	if target == c.cur && c.cur > 0 {
		target = c.cur - 1
	}
	return target
}

// filters are the marks f goes through, after "all".
var filters = append([]review.StatusMark{""}, review.StatusMarks...)

func (c *commentsTab) key(m *Model, s string) tea.Cmd {
	ths := c.order(m)
	c.settle(m, ths)
	if s != "n" && s != "p" {
		c.snap = -1 // any key but n/p: the selection's start (with its thread's row) in sight
	}
	move := func(i int) {
		if len(ths) == 0 {
			return
		}
		c.cur = max(min(i, len(ths)-1), 0)
		c.sel = ths[c.cur].ID
		c.ccur, c.above, c.below, c.snap = 0, false, false, -1
	}
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "@":
		return m.openAskOn("", spotOn(c.selected(m)))
	case "n", "p":
		if len(ths) > 0 {
			d := 1
			if s == "p" {
				d = -1
			}
			c.stepComment(m, ths, d)
		}
		return nil
	case "j", "down", "}":
		move(c.cur + 1)
		return nil
	case "k", "up", "{":
		move(c.cur - 1)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		move(c.pageTarget(m, s))
		return nil
	case "home":
		move(0)
		return nil
	case "G", "end":
		move(len(ths) - 1)
		return nil
	case "]u":
		c.step(m, 1, review.StatusNew)
		return nil
	case "[u":
		c.step(m, -1, review.StatusNew)
		return nil
	case "]r":
		c.step(m, 1, review.StatusUnreplied)
		return nil
	case "[r":
		c.step(m, -1, review.StatusUnreplied)
		return nil
	case "s":
		c.byTime = !c.byTime
		c.top, c.topLine = 0, 0
		return nil
	case "f":
		i := slices.Index(filters, c.filter)
		c.filter = filters[(i+1)%len(filters)]
		c.top, c.topLine = 0, 0
		if c.filter == "" {
			m.setStatus(tComUnfiltered.In(m.lang))
		} else {
			m.setStatus(tComFiltered.F(m.lang, markNames[c.filter].In(m.lang)))
		}
		return nil
	case "F":
		c.filter, c.top, c.topLine = "", 0, 0
		m.setStatus(tComUnfiltered.In(m.lang))
		return nil
	case "C":
		return m.openWholeComment()
	case "c":
		m.keyMoved(tComMovedWhole, "C") // (what C is, before; c is a line's comment on the diff)
		return nil
	case "m":
		toggleRaw(m)
		return nil
	}
	if c.cur >= len(ths) {
		return nil
	}
	th := *ths[c.cur]
	switch s {
	case "enter":
		return m.openThread(th.ID)
	case "d":
		if th.About != nil {
			m.openBody(th.ID) // (its lines are the body's; esc comes back here)
			return nil
		}
		return m.diffAtThread(th)
	case "r":
		return m.writeOn(th, false) // a local thread's talk, or the reply
	case "X":
		return m.resolveThread(th)
	}
	return nil
}

// replyTo opens the input of a reply to th: a GitHub thread's reply to send (a draft until
// it is approved), a local thread's comment.
func (m *Model) replyTo(th readmodel.Thread) tea.Cmd {
	if th.GitHub == nil {
		return m.openInput(inputState{kind: inReply, thread: th.ID, title: tComReplyTitle.F(m.lang, short(th.ID))})
	}
	if !th.GitHub.CanReply {
		m.setErr(review.ErrCannotReply)
		return nil
	}
	initial := ""
	if d := th.Draft(); d != nil {
		initial = d.Body.String()
	}
	return m.openInput(inputState{kind: inGHReply, thread: th.ID, title: tRespReplyTitle.F(m.lang, short(th.ID)), initial: initial,
		header: tRespReplyHeader.In(m.lang)})
}

// resolveThread resolves th, or takes it back: a GitHub thread when the replies are sent
// (only the one who started it), a local thread now.
func (m *Model) resolveThread(th readmodel.Thread) tea.Cmd {
	id := th.ID
	if g := th.GitHub; g != nil {
		if g.Subject == string(review.SubjectConversation) {
			m.setStatus(tRespNoResolveConv.In(m.lang))
			return nil
		}
		on := !g.ResolveChosen
		if on && !g.Mine {
			m.setStatus(i18n.Message(m.lang, review.ErrNotStarter))
			return nil
		}
		if on && !g.CanResolve {
			m.setErr(review.ErrCannotResolve)
			return nil
		}
		status := tRespResolveOn.In(m.lang)
		if !on {
			status = tRespResolveOff.In(m.lang)
		}
		return m.write(status, func(ctx context.Context) error {
			_, err := m.opt.Review.SetResolveOnSend(ctx, me, id, on)
			return err
		}, nil)
	}
	if onlyDrafts(th) && (th.Talk == nil || th.Talk.Says == 0) {
		// (a local thread's talk is a word sent: its drafts of before do not stop it)
		m.setStatus(tComNoDraftHere.In(m.lang))
		return nil
	}
	if th.State == "resolved" {
		return m.write(tThReopened.In(m.lang), func(ctx context.Context) error {
			_, err := m.opt.Review.Reopen(ctx, me, id)
			return err
		}, nil)
	}
	return m.write(tThResolved.In(m.lang), func(ctx context.Context) error {
		_, err := m.opt.Review.Resolve(ctx, me, id)
		return err
	}, nil)
}

// diffAtThread shows the review screen's diff tab on th's line: the stack down to the
// review screen, the diff read when it is not yet.
func (m *Model) diffAtThread(th readmodel.Thread) tea.Cmd {
	a := th.Anchor
	if a == nil {
		m.setStatus(tComNoLineDiff.In(m.lang))
		return nil
	}
	path, line := a.Path, a.Line
	if a.Current != nil {
		path, line = a.Current.Path, a.Current.Line
	}
	if a.Side == "LEFT" || isOutdated(th) {
		line = 0
	}
	// The review screen under what is on top: nothing is closed when there is none.
	at := -1
	for i := len(m.stack) - 1; i >= 0; i-- {
		if _, ok := m.stack[i].(*tabsView); ok {
			at = i
			break
		}
	}
	if at < 0 {
		m.setStatus(tComNoLineDiff.In(m.lang))
		return nil
	}
	for len(m.stack) > at+1 {
		m.pop()
	}
	tabs := m.stack[at].(*tabsView)
	cmd := tabs.switchTo(m, tabDiff)
	d := m.dview
	d.want = &navPlace{kind: navDiff, change: m.changeID, file: path, line: line}
	m.applyDiffWant()
	return cmd
}
