package tui

// The comments' tab of the review screen (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 4
// 章): the open change's threads by their state (R3-2c) or by time (R3-2), with the marks
// of their state (review.ThreadStatus, as the overview's Thread.Status carries it).
//
// The marks are yugao's: they are drawn in their own columns from the thread's status,
// never from a comment's text. What a comment says (another person's text, which may
// begin with "● あなた:") is quoted in the last column, on one line, through termsafe.

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// commentsTab is the comments' tab (a view): the order, the mark filtered on, the thread
// under the cursor (by id, so that it stays on it when the threads are read again) and the
// scroll.
type commentsTab struct {
	byTime bool
	filter review.StatusMark // "": all
	cur    int
	sel    string
	off    int
}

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

// snippetBytes is how much of a comment the list reads for its one line: a comment of
// 64 KiB and more is never folded whole for each row drawn.
const snippetBytes = 512

// snippet is the first line of body, on one line, from its first snippetBytes bytes (cut
// on a character).
func snippet(body termsafe.Text) string {
	head, _ := body.CutBytes(snippetBytes)
	s, _, _ := strings.Cut(strings.TrimLeft(head.String(), " \n"), "\n")
	return oneLine(s)
}

// maxCommentDraw is how much of one comment is drawn (design.md 7.1): the rest is left to
// the browser (o).
const maxCommentDraw = 64 << 10

// commentLines are body drawn (or raw) to width after indent, up to maxCommentDraw bytes,
// with a note when it was cut.
func commentLines(m *Model, body termsafe.Text, indent string, width int) []string {
	head, cutOff := body.CutBytes(maxCommentDraw)
	out := mdLines(m, head, indent, width, m.raw)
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

// comEntry is one entry of the list: a group's heading, or a thread.
type comEntry struct {
	head string
	th   *readmodel.Thread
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
	group := func(head string, keep func(*readmodel.Thread) bool) {
		n := 0
		for i, th := range ths {
			if !done[i] && th.Anchor != nil && keep(th) {
				n++
			}
		}
		if n == 0 {
			return
		}
		out = append(out, comEntry{head: head + " (" + itoa(n) + ")"})
		for i, th := range ths {
			if !done[i] && th.Anchor != nil && keep(th) {
				done[i] = true
				out = append(out, comEntry{th: th})
			}
		}
	}
	for _, mk := range stateGroups {
		group(markNames[mk].In(m.lang), func(th *readmodel.Thread) bool { return hasMark(*th, mk) })
	}
	group(tComRest.In(m.lang), func(*readmodel.Thread) bool { return true })
	n := 0
	for _, th := range ths {
		if th.Anchor == nil {
			n++
		}
	}
	if n > 0 {
		out = append(out, comEntry{head: tComNoLine.In(m.lang) + " (" + itoa(n) + ")"})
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
func (c *commentsTab) settle(ths []*readmodel.Thread) {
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
	c.settle(ths)
	if c.cur < len(ths) {
		return ths[c.cur]
	}
	return nil
}

func (*commentsTab) title(m *Model) string {
	if m.ov == nil {
		return tComTitleBare.In(m.lang)
	}
	return oneLine(m.ov.Head) + " → " + oneLine(m.ov.Base) + "  " + tComTitle.F(m.lang, len(m.ov.Threads))
}

func (*commentsTab) keys(m *Model) string {
	if m.width < navWide {
		return tComKeysShort.In(m.lang)
	}
	return tComKeys.In(m.lang)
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
	c.settle(ths)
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
			return stCursor.Render(s)
		}
		return s
	}
	parts := []string{tComFilter.In(m.lang), label(c.filter == "", tComAll.F(m.lang, len(m.ov.Threads)))}
	for _, mk := range review.StatusMarks {
		parts = append(parts, label(c.filter == mk, markNames[mk].In(m.lang)+" "+itoa(counts[mk])))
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
	// What each entry takes (one line; by time, a line thread's code under it too), so that
	// only the entries in sight are drawn.
	code := func(th *readmodel.Thread) []string {
		if !c.byTime || th.Anchor == nil {
			return nil
		}
		return m.codeLines(*th, w-6)
	}
	heights := make([]int, len(entries))
	total, curLine, k := 0, 0, 0
	for i, e := range entries {
		heights[i] = 1
		if e.th != nil {
			if k == c.cur {
				curLine = total
			}
			k++
			if c.byTime {
				heights[i] += len(code(e.th))
			}
		}
		total += heights[i]
	}
	c.off = scrollTo(c.off, curLine, room, total)
	out := make([]string, 0, room)
	at, k := 0, 0
	for i, e := range entries {
		if at+heights[i] <= c.off {
			at += heights[i]
			if e.th != nil {
				k++
			}
			continue
		}
		if at >= c.off+room {
			break
		}
		at += heights[i]
		if e.th == nil {
			out = append(out, stHeader.Render(cut(" "+e.head, w-1)))
			continue
		}
		line := c.row(m, *e.th, w)
		if k == c.cur {
			line = cursorLine(line, w-1)
		}
		out = append(out, line)
		for _, l := range code(e.th) {
			out = append(out, stDim.Render("      "+ansi.Strip(l)))
		}
		k++
	}
	if skip := c.off - (at - len(out)); skip > 0 && skip < len(out) {
		out = out[skip:]
	}
	return out
}

// markCols are a thread's marks in their three columns (new, reply, fix), drawn from its
// status: the same cells whatever its comments say.
func markCols(th readmodel.Thread) string {
	cell := func(on bool, s string) string {
		if on {
			return s + " "
		}
		return "  "
	}
	reply := "  "
	switch {
	case hasMark(th, review.StatusUnreplied):
		reply = "! "
	case hasMark(th, review.StatusWaiting):
		reply = "… "
	case hasMark(th, review.StatusResolved):
		reply = "✓ "
	}
	return cell(hasMark(th, review.StatusNew), "●") + " " + reply + " " + cell(hasMark(th, review.StatusFixed), "+")
}

// row is a thread's line: the marks, the place, who started it and who spoke last, how
// long ago, and the last word quoted.
func (c *commentsTab) row(m *Model, th readmodel.Thread, w int) string {
	place := where(th)
	if th.Anchor == nil {
		place = tComNoLine.In(m.lang)
		if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
			place = "conversation"
		}
	}
	s := " " + markCols(th) + "  " + fit(place, 22) + " "
	last := lastWord(th)
	if w >= navWide {
		who := ""
		if len(th.Comments) > 0 {
			who = writerName(m.lang, th.Comments[0])
			if r := roleWord(m.lang, th.Role); r != "" && r != who {
				who += "(" + r + ")"
			}
		}
		if last != nil && len(th.Comments) > 1 {
			who += " → " + writerName(m.lang, *last)
		}
		s += fit(who, 26) + " "
	}
	if last != nil {
		s += fit(ago(m.opt.Now(), commentTime(*last)), 9) + " 「" + snippet(last.Body) + "」"
	} else if d := ghDraft(th); d != nil {
		s += fit("", 9) + " ✎ " + snippet(d.Body)
	}
	return cut(s, w-1)
}

// sideLines are the right column: the people of the pull request, and the thread selected.
func (c *commentsTab) sideLines(m *Model, th *readmodel.Thread, w int) []string {
	out := []string{stHeader.Render(cut(" "+tComPeople.In(m.lang), w-1))}
	seen := map[string]bool{}
	for _, th := range m.ov.Threads {
		for i, cm := range th.Comments {
			if len(seen) >= 6 {
				break
			}
			name := writerName(m.lang, cm)
			if seen[name] {
				continue
			}
			seen[name] = true
			role := ""
			if i == 0 {
				role = roleWord(m.lang, th.Role)
			}
			if cm.GitHub != nil && cm.GitHub.AuthorType == "Bot" {
				role = tRoleBot.In(m.lang)
			}
			out = append(out, cut("  "+name+" "+stDim.Render(role), w-1))
		}
	}
	out = append(out, "", stHeader.Render(cut(" "+tComSelected.In(m.lang), w-1)))
	if th == nil {
		return out
	}
	out = append(out, cut("  "+where(*th)+" ・ "+tComCount.N(m.lang, len(th.Comments), len(th.Comments)), w-1))
	var marks []string
	for _, mk := range review.StatusMarks {
		if hasMark(*th, mk) {
			s := markNames[mk].In(m.lang)
			if mk == review.StatusFixed && th.Touched != "" {
				s += " " + shortOID(th.Touched)
			}
			marks = append(marks, s)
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
		out = append(out, padCells(l, lw)+stDim.Render(" │ ")+cut(r, rw))
	}
	return out
}

// padCells is s (styled) cut or padded to w cells.
func padCells(s string, w int) string {
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
}

// step moves the cursor to the next (d 1) or previous (d -1) thread that has mark mk ("":
// any).
func (c *commentsTab) step(m *Model, d int, mk review.StatusMark) {
	ths := c.order(m)
	c.settle(ths)
	for i := c.cur + d; i >= 0 && i < len(ths); i += d {
		if mk == "" || hasMark(*ths[i], mk) {
			c.cur, c.sel = i, ths[i].ID
			return
		}
	}
	m.setStatus(tComNoNext.In(m.lang))
}

// filters are the marks f goes through, after "all".
var filters = append([]review.StatusMark{""}, review.StatusMarks...)

func (c *commentsTab) key(m *Model, s string) tea.Cmd {
	ths := c.order(m)
	c.settle(ths)
	move := func(i int) {
		if len(ths) == 0 {
			return
		}
		c.cur = max(min(i, len(ths)-1), 0)
		c.sel = ths[c.cur].ID
	}
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "j", "down", "}":
		move(c.cur + 1)
		return nil
	case "k", "up", "{":
		move(c.cur - 1)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		move(pageMove(c.cur, len(ths), m.room(c.keys(m)), s))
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
		c.off = 0
		return nil
	case "f":
		i := slices.Index(filters, c.filter)
		c.filter = filters[(i+1)%len(filters)]
		c.off = 0
		if c.filter == "" {
			m.setStatus(tComUnfiltered.In(m.lang))
		} else {
			m.setStatus(tComFiltered.F(m.lang, markNames[c.filter].In(m.lang)))
		}
		return nil
	case "F":
		c.filter, c.off = "", 0
		m.setStatus(tComUnfiltered.In(m.lang))
		return nil
	case "c":
		return m.openWholeComment()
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
		return m.diffAtThread(th)
	case "r":
		return m.replyTo(th)
	case "X":
		return m.resolveThread(th)
	}
	return nil
}

// replyTo opens the input of a reply to th: a GitHub thread's reply to send (a draft until
// it is approved), a local thread's comment.
func (m *Model) replyTo(th readmodel.Thread) tea.Cmd {
	if th.GitHub == nil {
		return m.openInput(inputState{kind: inReply, thread: th.ID, title: "返信 (" + short(th.ID) + ")"})
	}
	if !th.GitHub.CanReply {
		m.setErr(review.ErrCannotReply)
		return nil
	}
	initial := ""
	if d := th.Draft(); d != nil {
		initial = d.Body.String()
	}
	return m.openInput(inputState{kind: inGHReply, thread: th.ID, title: "返信の下書き (" + short(th.ID) + ")", initial: initial,
		header: "GitHub に送る返信 (承認するまで送りません)"})
}

// resolveThread resolves th, or takes it back: a GitHub thread when the replies are sent
// (only the one who started it), a local thread now.
func (m *Model) resolveThread(th readmodel.Thread) tea.Cmd {
	id := th.ID
	if g := th.GitHub; g != nil {
		if g.Subject == string(review.SubjectConversation) {
			m.setStatus("会話は解決できません")
			return nil
		}
		on := !g.ResolveChosen
		if on && !g.Mine {
			m.setStatus(review.ErrNotStarter.Error())
			return nil
		}
		if on && !g.CanResolve {
			m.setErr(review.ErrCannotResolve)
			return nil
		}
		status := "送るときに解決します"
		if !on {
			status = "送るときに解決しません"
		}
		return m.write(status, func(ctx context.Context) error {
			_, err := m.opt.Review.SetResolveOnSend(ctx, me, id, on)
			return err
		}, nil)
	}
	if onlyDrafts(th) {
		m.setStatus(tComNoDraftHere.In(m.lang))
		return nil
	}
	if th.State == "resolved" {
		return m.write("開き直しました", func(ctx context.Context) error {
			_, err := m.opt.Review.Reopen(ctx, me, id)
			return err
		}, nil)
	}
	return m.write("解決にしました", func(ctx context.Context) error {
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
