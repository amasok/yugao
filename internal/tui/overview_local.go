package tui

import (
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The overview of one's own change before its pull request (openspec/changes/local-canvas
// design-review.md 1 章): its heading, and how its review goes. The other overviews keep
// overview.go's.

var (
	tOvLocalHead   = i18n.New("head %s", "head %s")
	tOvLocalDrafts = i18n.New("✎ 下書き %d", "✎ drafts %d")
	tOvYourTurn    = i18n.New("あなたの番 (ラウンド %d)", "your turn (round %d)")
	tOvAgentTurn   = i18n.New("agent の番 (ラウンド %d)", "the agent's turn (round %d)")
	tOvAgentSince  = i18n.New("agent の番 (%sに渡した ・ ラウンド %d)", "the agent's turn (handed over %s, round %d)")
	tOvBeforePR    = i18n.New("PR の前", "before the PR")
	tOvDraftBody   = i18n.New("説明 (下書き ・ PR を出すときの本文)", "Description (draft of the PR's body)")

	tOvStatus      = i18n.New("レビューの状況", "The review")
	tOvStatusLocal = i18n.New("ローカル", "local")
	tOvStatusAgent = i18n.New("agent", "agent")
	tOvStPlans     = i18n.New("%s 案 %s", "%s proposals %s")
	tOvStAwaiting  = i18n.New("%s 返事待ち %d", "%s awaiting %d")
	tOvStOpen      = i18n.New("未解決 %d", "open %d")
	tOvStResolved  = i18n.New("✓ 解決 %d", "✓ resolved %d")
	tOvStNone      = i18n.New("まだありません ・ 差分の行で c", "nothing yet: c on a line of the diff")
	tOvStUnreadAt  = i18n.New("未読 %s (%s)", "%s unread (%s)")
	tOvWatchLane   = i18n.New("見張り中 %s ・ lane: %s ・ %s前", "%s is watching, lane: %s, %s ago")
	tOvWatch       = i18n.New("見張り中 %s ・ %s前", "%s is watching, %s ago")
	tOvReplying    = i18n.New("%s が返事を書いています ・ %s前", "%s is replying, %s ago")
	tOvWatchIdle   = i18n.New("%s は待ちを終えました ・ %s前", "%s ended its wait %s ago")
)

// beforePR reports whether ov is one's own open change with no pull request yet.
func beforePR(ov *readmodel.Overview) bool {
	return ov != nil && ov.State == string(review.StateOpen) && !isTheirs(ov.BoardItem) && askNoPR(ov)
}

// localTitle is the heading of a change before its pull request in w cells: head on the
// left, and on the right the head's commit, the drafts and whose turn it is. Without the
// room the commit goes first, then the drafts, then the end of head: whose turn it is stays.
func (m *Model) localTitle(head string, w int) string {
	ov, l := m.ov, m.lang
	turn := paintTo(stThread, tOvYourTurn.F(l, ov.Round), " (")
	switch {
	case ov.Turn != "agent":
	case ov.HandedOffAt.IsZero():
		turn = tOvAgentTurn.F(l, ov.Round)
	default:
		turn = tOvAgentSince.F(l, ago(l, m.opt.Now(), ov.HandedOffAt), ov.Round)
	}
	var parts []string
	if ov.HeadOID != "" {
		parts = append(parts, tOvLocalHead.F(l, shortOID(ov.HeadOID)))
	}
	if ov.Drafts > 0 {
		parts = append(parts, stYou.Render(tOvLocalDrafts.F(l, ov.Drafts)))
	}
	parts = append(parts, turn)
	room := w // (frame puts the crumb in the spaces between the two sides)
	if c := m.opt.Crumb; c != "" {
		room -= cellWidth(c) + 1
	}
	for {
		right := strings.Join(parts, tSep.In(l))
		left := room - cellWidth(right) - 1
		if cellWidth(head) <= left {
			return spread(head, right, w)
		}
		if len(parts) == 1 {
			return spread(cut(head, max(left, 1)), right, w)
		}
		parts = parts[1:]
	}
}

// localProposals is how many proposals of the agents (replies and plans) wait for the user
// on the change's threads: the number the dashboard's ◆ and the agent tab have.
func (m *Model) localProposals() int {
	n := 0
	for _, th := range m.ov.Threads {
		for _, p := range threadProposals(th) {
			if p.Proposal == "waiting" {
				n++
			}
		}
	}
	return n
}

// unseenThreads are the threads the agents started that the user has not opened, counted
// as the dashboard counts them, and the last of them (nil: none).
func (m *Model) unseenThreads() (n int, last *readmodel.Thread) {
	for i := range m.ov.Threads {
		th := &m.ov.Threads[i]
		if th.Unseen && th.Talk != nil && th.Role == string(review.RoleAgent) && th.State != "resolved" && !onlyDrafts(*th) {
			n, last = n+1, th
		}
	}
	return n, last
}

// statusName is the width of the names of the review's lines, with the spaces around them.
const statusName = 12

// reviewStatusLines are how the review of a change before its pull request goes (design-review.md
// 1.2), w cells wide: the local threads by their state, who watches, and what is not read
// or awaited. What there is none of is not said.
func (m *Model) reviewStatusLines(w int, now time.Time) []string {
	ov, l := m.ov, m.lang
	out := []string{rule(tOvStatus.In(l), w)}
	room := max(w-statusName, 1)
	name := func(t i18n.Text) string { return "  " + fit(t.In(l), statusName-2) }

	var open, awaiting, resolved int
	for _, th := range ov.Threads {
		if th.Talk == nil || onlyDrafts(th) {
			continue
		}
		switch review.TalkState(th.Talk.State) {
		case review.TalkResolved:
			resolved++
		case review.TalkAwaitingAgent:
			awaiting++
		case review.TalkOpen:
			open++
		}
	}
	var parts []string
	if ov.Drafts > 0 {
		parts = append(parts, stYou.Render(tOvLocalDrafts.F(l, ov.Drafts)))
	}
	if n := m.localProposals(); n > 0 {
		parts = append(parts, stProposal.Render(tOvStPlans.F(l, gl().Agent, itoa(n))))
	}
	if awaiting > 0 {
		parts = append(parts, tOvStAwaiting.F(l, gl().Waiting, awaiting))
	}
	if open > 0 {
		parts = append(parts, stThread.Render(tOvStOpen.F(l, open)))
	}
	if resolved > 0 {
		parts = append(parts, tOvStResolved.F(l, resolved))
	}
	if len(parts) == 0 {
		parts = append(parts, tOvStNone.In(l))
	}
	for i, s := range joinWrapped(parts, tSep.In(l), room) {
		head := strings.Repeat(" ", statusName)
		if i == 0 {
			head = name(tOvStatusLocal)
		}
		out = append(out, cut(head+s, w))
	}

	head := name(tOvStatusAgent)
	if s := m.watchShort(room); s != "" {
		out = append(out, cut(head+s, w))
		head = strings.Repeat(" ", statusName)
	}
	for _, s := range m.unreadStatus(room, now) {
		out = append(out, cut(head+s, w))
		head = strings.Repeat(" ", statusName)
	}
	return out
}

// joinWrapped is parts joined by sep on lines of w cells, broken between the parts (a line
// that goes on ends in sep).
func joinWrapped(parts []string, sep string, w int) []string {
	var out []string
	line := ""
	for i, p := range parts {
		next := p
		if i < len(parts)-1 {
			next += sep
		}
		if line != "" && cellWidth(line)+cellWidth(strings.TrimRight(next, " ")) > w {
			out = append(out, strings.TrimRight(line, " "))
			line = ""
		}
		line += next
	}
	return append(out, line)
}

// unreadStatus is how many of the agents' words are not read, where, and how long the user
// has waited, on lines of w cells (none for neither): a path too long for one loses its
// beginning.
func (m *Model) unreadStatus(w int, now time.Time) []string {
	ov, l := m.ov, m.lang
	var parts []string
	unseen, th := m.unseenThreads()
	if n := ov.Unread + unseen; n > 0 {
		at := ov.UnreadAt
		if ov.Unread == 0 {
			at = placeOfThread(*th)
		}
		s := tConvUnread.F(l, unreadCount(n))
		switch at.Kind {
		case review.PlaceWhole:
			place := tPrevAll.In(l)
			if ov.Unread == 0 && th.About != nil {
				place = aboutWhere(l, th.About)
			}
			for _, th := range ov.Threads {
				// (the store's place knows no title nor body: said when all of them are there)
				if ov.Unread > 0 && th.About != nil && th.Unread == ov.Unread {
					place = aboutWhere(l, th.About)
				}
			}
			s = tOvStUnreadAt.F(l, unreadCount(n), place)
		case review.PlaceLine:
			room := w - cellWidth(tOvStUnreadAt.F(l, unreadCount(n), ""))
			if ov.LocalAwaiting != nil {
				room -= cellWidth(tSep.In(l)) // (the line goes on)
			}
			s = tOvStUnreadAt.F(l, unreadCount(n), placeText(at, room))
		}
		parts = append(parts, paintTo(stNew, s, " ("))
	}
	if ov.LocalAwaiting != nil {
		parts = append(parts, tConvAwaiting.F(l, waited(l, now, *ov.LocalAwaiting)))
	}
	if len(parts) == 0 {
		return nil
	}
	return joinWrapped(parts, tSep.In(l), w)
}

// placeOfThread is where th is now.
func placeOfThread(th readmodel.Thread) readmodel.DashPlace {
	a := th.Anchor
	switch {
	case a == nil:
		return readmodel.DashPlace{Kind: review.PlaceWhole}
	case a.Current != nil:
		return readmodel.DashPlace{Kind: review.PlaceLine, Path: a.Current.Path, Line: a.Current.Line}
	}
	return readmodel.DashPlace{Kind: review.PlaceLine, Path: a.Path, Line: a.Line}
}

// watchShort is watchShown in w cells, whole: the agent by its short name, without the lane
// when that does not fit ("" when none was read, or nothing of it fits).
func (m *Model) watchShort(w int) string {
	full := m.watchShown()
	if full == "" {
		return ""
	}
	l := m.lang
	var forms []string
	if len(m.watch.Watchers) == 0 {
		forms = []string{full, tPrevNoWatch.In(l)}
	} else {
		x := m.watch.Watchers[0]
		name := cut(strings.TrimPrefix(termsafe.Visible(x.Writer), "agent:mcp:"), maxLaneShown)
		since := watchFor(l, m.opt.Now().Sub(x.Since))
		short := tOvWatch.F(l, name, since)
		switch {
		case x.State == readmodel.WatchStateReplying && x.Ended != nil:
			ended := tOvReplying
			if x.Idle {
				ended = tOvWatchIdle
			}
			short = ended.F(l, name, watchFor(l, m.opt.Now().Sub(*x.Ended)))
		case x.Lane != "":
			lane := tOvWatchLane.F(l, name, cut(termsafe.Visible(x.Lane), maxLaneShown), since)
			forms = append(forms, lane)
		}
		forms = append(forms, short)
		if n := len(m.watch.Watchers) - 1; n > 0 {
			more := make([]string, 0, 2*len(forms))
			for _, f := range forms {
				more = append(more, f+tWatchMore.F(l, n))
			}
			forms = append(more, forms...)
		}
	}
	for _, f := range forms {
		if cellWidth(f) <= w {
			return f
		}
	}
	return ""
}
