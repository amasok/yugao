package tui

import (
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The dashboard's section 3, the local changes (openspec/changes/local-canvas
// design-dash.md): its table, one line a row, with the talk with the agent in one column,
// and what the preview's overview says of a row. The other sections keep dashCols.

var (
	tLocalColBranch = i18n.New("ブランチ", "branch")
	tLocalColAgent  = i18n.New("agent", "agent")
	tLocalOpen      = i18n.New("未解決 %s", "open %s")
	tLocalDone      = i18n.New("✓ 済み", "✓ done")
	// tMarkAgentWaiting is the legend's name of the mark of an agent's answer awaited: its …
	// is that mark (glyph.go waitingNames).
	tMarkAgentWaiting = i18n.New("…agent の返事待ち", "…awaiting the agent")
	tLocalLegend      = i18n.New("◆受け入れ待ちの案  ●agent の答えが来た  …agent の返事待ち  ◉見張り中",
		"◆to accept  ●the agent answered  …awaiting the agent  ◉watched")
	tLocalNoNew = i18n.New("● のある変更はほかにありません", "no other change has a word of an agent not read (●)")

	tPrevBeforePR  = i18n.New("PR の前 (あなたの変更)", "before the pull request (your change)")
	tPrevYourTurn  = i18n.New("あなたの番", "your turn")
	tPrevAgentTurn = i18n.New("agent の番", "the agent's turn")
	tPrevCommits   = i18n.NewN("コミット %d", "%d commit", "%d commits")

	tPrevAgent    = i18n.New("agent", "agent")
	tPrevPlans    = i18n.New("案", "plans")
	tPrevUnread   = i18n.New("未読", "unread")
	tPrevAwaits   = i18n.New("待ち", "wait")
	tPrevDrafts   = i18n.New("下書き", "drafts")
	tPrevWatching = i18n.New("見張り中 %s (%s)", "%s is watching (%s)")
	tPrevWrites   = i18n.New("%s (%s)", "%s (%s)")
	tPrevForLane  = i18n.New("lane: %s ・ %s前", "lane: %s, %s ago")
	tPrevFor      = i18n.New("%s前", "%s ago")
	tPrevNoWatch  = i18n.New("見張っている agent はいません", "no agent is watching")
	tPrevPlanOnly = i18n.New("受け入れ待ち %s (対応案)", "%s to accept (plans)")
	tPrevRepOnly  = i18n.New("受け入れ待ち %s (返信案)", "%s to accept (replies)")
	tPrevBoth     = i18n.New("受け入れ待ち %s (返信案 %s ・ 対応案 %s)", "%s to accept (replies %s, plans %s)")
	tPrevSaidAt   = i18n.New("%s の agent の発言", "an agent's words at %s")
	tPrevSaidAll  = i18n.New("変更全体への agent の発言", "an agent's words on the whole change")
	tPrevAwaiting = i18n.New("agent の返事待ち %s", "waiting %s for the agent")
	tPrevAll      = i18n.New("変更全体", "the whole change")
	tPrevRequest  = i18n.New("頼みごと", "a request")
)

// localCols are the widths of section 3's columns (0: not shown).
type localCols struct {
	repo, branch, title, agent int
	// gutter is the cells of the stacks' lines before the rows (dash_stack.go; 0: none).
	gutter int
}

// localColumns fits section 3's columns to w cells: the repository goes first when the
// title has no room, then the branch; the title and the agent stay.
func (c *CrossModel) localColumns(rows []readmodel.DashRow, w int) localCols {
	k := localCols{repo: cellWidth(tDashColRepo.In(c.lang)), branch: 8, agent: 14}
	for _, r := range rows {
		k.repo = max(k.repo, cellWidth(c.repoLabel(r.Key, r.Repo)))
		k.branch = max(k.branch, cellWidth(oneLine(r.Head)))
	}
	k.repo, k.branch = min(k.repo, 12), min(k.branch, 18)
	if c.dash != nil && c.dash.oneRepo() != "" {
		k.repo = 0 // its name is in the heading
	}
	k.gutter = c.stackGutter()
	title := func() int {
		n := w - 2 - k.gutter - 1 - k.agent
		for _, x := range []int{k.repo, k.branch} {
			if x > 0 {
				n -= x + 1
			}
		}
		return n
	}
	if title() < minLocalTitle {
		k.repo = 0
	}
	if title() < minLocalTitle {
		k.branch = 0
	}
	k.title = max(title(), 8)
	return k
}

// minLocalTitle is the least width of a title before a column is dropped for it.
const minLocalTitle = 16

// row is the columns' values on a line, after mark (a stack's lines; "" when none is shown).
func (k localCols) row(mark, repo, branch, title, agent string) string {
	s := "  " + mark
	if k.repo > 0 {
		s += fit(repo, k.repo) + " "
	}
	if k.branch > 0 {
		s += fit(branch, k.branch) + " "
	}
	return s + fit(title, k.title) + " " + fit(agent, k.agent)
}

func (k localCols) header(l i18n.Lang) string {
	return k.row(strings.Repeat(" ", k.gutter), tDashColRepo.In(l), tLocalColBranch.In(l), tDashColTitle.In(l), tLocalColAgent.In(l))
}

// line is row r of the table.
func (k localCols) line(c *CrossModel, r readmodel.DashRow, now time.Time) string {
	title := oneLine(r.Title)
	if r.Kind == readmodel.DashPlanned {
		title = "" // (its title is the branch, which has its column)
	}
	if title == "" && k.branch == 0 {
		title = oneLine(r.Head)
	}
	if sw := stackWarn(c.lang, r); sw != "" && k.title > cellWidth(sw)+8 {
		// To be stacked again: after the title, kept in sight (design-tui.md 2 章).
		title = fit(title, k.title-cellWidth(sw)-1) + " " + stWarn.Render(sw)
	}
	return k.row(dimMark(c.stackMark(r).first), c.repoLabel(r.Key, r.Repo), oneLine(r.Head), title, c.agentCol(r, now, k.agent))
}

// localUnread is how many of the agents' words of row r the user has not seen: what they
// said, and the threads they started that were not opened (●).
func localUnread(r readmodel.DashRow) int { return r.Unread + r.AgentThreads }

// agentCol is the agent's column of row r (design-dash.md 2.1), at most w cells: too long,
// it loses the watch's mark first, then the time waited.
func (c *CrossModel) agentCol(r readmodel.DashRow, now time.Time, w int) string {
	if m := c.dashMark(r); m != "" {
		return m
	}
	switch {
	case r.Kind == readmodel.DashPlanned:
		return tDashPlanned.In(c.lang)
	case r.Closed || r.Change == nil:
		return ""
	}
	var parts []string
	if r.Many {
		parts = append(parts, tDashMany.In(c.lang))
	} else {
		if r.Proposals > 0 {
			parts = append(parts, stProposal.Render(gl().Agent+unreadCount(r.Proposals)))
		}
		if n := localUnread(r); n > 0 {
			parts = append(parts, stNew.Render(gl().New+unreadCount(n)))
		}
	}
	waits := ""
	switch {
	case !r.Many && r.LocalAwaiting != nil:
		waits = strings.ReplaceAll(waited(c.lang, now, *r.LocalAwaiting), " ", "")
		parts = append(parts, gl().Waiting+waits)
	case len(parts) > 0:
	case r.Change.Unresolved > 0:
		parts = append(parts, stThread.Render(tLocalOpen.F(c.lang, unreadCount(r.Change.Unresolved))))
	case r.States.Resolved > 0:
		parts = append(parts, tLocalDone.In(c.lang))
	default:
		parts = append(parts, gl().Rule)
	}
	s := strings.Join(parts, " ")
	if _, ok := c.rowWatch(r); ok {
		if marked := watchMark + " " + s; cellWidth(marked) <= w {
			return marked
		}
	}
	if waits != "" && cellWidth(s) > w {
		s = strings.TrimSuffix(s, waits)
	}
	return s
}

// localChange reports whether r is an open change before its pull request: the row whose
// overview on the preview is section 3's own (localPreview).
func localChange(r readmodel.DashRow) bool {
	return r.Section == readmodel.DashLocal && r.Kind == readmodel.DashChange && !r.Closed && r.Imported() && r.Change != nil
}

// localPreview is the preview of row r (localChange) on the overview's tab, w cells wide
// (design-dash.md 4). The lines of what the preview reads (peekStat) are there before it is
// read, so that nothing moves when it is.
func (c *CrossModel) localPreview(r readmodel.DashRow, w int, now time.Time) []string {
	l := c.lang
	var out []string
	line := func(s string) { out = append(out, " "+cut(s, w-1)) }
	out = append(out, " "+stHeader.Render(cut(r.Title, w-1)))
	head := c.repoLabel(r.Key, r.Repo)
	if r.Head != "" {
		head += tSep.In(l) + oneLine(r.Head)
		if r.Change.Base != "" {
			head += " " + gl().RightArrow + " " + oneLine(r.Change.Base)
		}
	}
	line(head)
	var parts []string
	if st, ok := c.peekStat(r); ok {
		parts = append(parts, "+"+itoa(st.add)+" −"+itoa(st.del), tPrevCommits.N(l, st.commits, st.commits))
	}
	if a := ago(l, now, r.Updated); a != "" {
		parts = append(parts, a)
	}
	line(strings.Join(parts, tSep.In(l)))
	state := tPrevBeforePR.In(l)
	switch r.Turn {
	case "user":
		state += tSep.In(l) + stThread.Render(tPrevYourTurn.In(l))
	case "agent":
		state += tSep.In(l) + tPrevAgentTurn.In(l)
	}
	line(state)
	out = append(out, c.dashTabBar(r, w), "")
	// The stack's layers and what to do next, over the agent's lines (design-tui.md 2.1).
	out = append(out, c.stackLines(r, w)...)
	out = append(out, c.previewAgentLines(r, w, now)...)
	if !r.Many && r.Drafts > 0 {
		out = append(out, previewLine(tPrevDrafts.In(l), stYou.Render("✎ "+unreadCount(r.Drafts)), w))
	}
	out = append(out, "")
	out = append(out, c.dashAskBox(r, w)...)
	return append(out, stDim.Render(" "+cut(tDashPrevEnter.In(l), w-1)))
}

// previewLine is a line of the preview with its name before it.
func previewLine(name, s string, w int) string { return " " + cut(fit(name, previewName)+s, w-1) }

// previewName is the width of the names of the preview's lines.
const previewName = 7

// previewAgentLines are the preview's lines of the talk with the agent on row r's change:
// who watches it (always), the proposals waiting, the words not read and what is awaited,
// those there are.
func (c *CrossModel) previewAgentLines(r readmodel.DashRow, w int, now time.Time) []string {
	l := c.lang
	out := []string{previewLine(tPrevAgent.In(l), c.previewWatch(r, now), w)}
	room := w - 1 - previewName
	if r.Many {
		out = append(out, previewLine(tPrevPlans.In(l), tDashMany.In(l), w))
	} else if n := r.Proposals; n > 0 {
		plans := min(r.Plans, n)
		replies := n - plans
		s := tPrevBoth.F(l, unreadCount(n), unreadCount(replies), unreadCount(plans))
		switch {
		case replies == 0:
			s = tPrevPlanOnly.F(l, unreadCount(n))
		case plans == 0:
			s = tPrevRepOnly.F(l, unreadCount(n))
		}
		out = append(out, previewLine(tPrevPlans.In(l), stProposal.Render(gl().Agent+" "+s), w))
	}
	if n := localUnread(r); n > 0 {
		s := stNew.Render(gl().New + " " + unreadCount(n))
		switch r.UnreadAt.Kind {
		case review.PlaceWhole:
			s += tSep.In(l) + tPrevSaidAll.In(l)
		case review.PlaceLine:
			s += tSep.In(l)
			s += tPrevSaidAt.F(l, placeText(r.UnreadAt, room-cellWidth(s)-cellWidth(tPrevSaidAt.F(l, ""))))
		}
		out = append(out, previewLine(tPrevUnread.In(l), s, w))
	}
	if r.LocalAwaiting != nil {
		s := gl().Waiting + " " + tPrevAwaiting.F(l, waited(l, now, *r.LocalAwaiting))
		switch r.AwaitingAt.Kind {
		case review.PlaceWhole:
			s += tSep.In(l) + tPrevAll.In(l)
		case review.PlaceRequest:
			s += tSep.In(l) + tPrevRequest.In(l)
		case review.PlaceLine:
			at := placeText(r.AwaitingAt, 1<<16)
			if cellWidth(s+tSep.In(l)+at) > room {
				// The line's name says what is awaited: the time and the place are kept.
				s = gl().Waiting + " " + waited(l, now, *r.LocalAwaiting)
			}
			s += tSep.In(l)
			s += placeText(r.AwaitingAt, room-cellWidth(s))
		}
		out = append(out, previewLine(tPrevAwaits.In(l), s, w))
	}
	return out
}

// previewWatch is the preview's words of the agent that watches row r's change.
func (c *CrossModel) previewWatch(r readmodel.DashRow, now time.Time) string {
	l := c.lang
	x, ok := c.rowWatch(r)
	if !ok {
		return tPrevNoWatch.In(l)
	}
	name := cut(strings.TrimPrefix(termsafe.Visible(x.Writer), "agent:mcp:"), maxLaneShown)
	since := watchFor(l, now.Sub(x.Since))
	switch {
	case !x.Ended.IsZero():
		return tPrevWrites.F(l, name, endedText(l, x.Idle, now.Sub(x.Ended)))
	case x.Lane != "":
		return tPrevWatching.F(l, name, tPrevForLane.F(l, cut(termsafe.Visible(string(x.Lane)), maxLaneShown), since))
	}
	return tPrevWatching.F(l, name, tPrevFor.F(l, since))
}

// placeText is place p as path:line in w cells: a long path loses its beginning, so that
// the file's name and the line stay.
func placeText(p readmodel.DashPlace, w int) string {
	path, tail := oneLine(p.Path), ""
	if p.Line > 0 {
		tail = ":" + itoa(p.Line)
	}
	if cellWidth(path+tail) <= w {
		return path + tail
	}
	rs := lastRunes(path, max(w, 8))
	for len(rs) > 1 && cellWidth(gl().Ellipsis+string(rs)+tail) > max(w, 8) {
		rs = rs[1:]
	}
	return gl().Ellipsis + string(rs) + tail
}
