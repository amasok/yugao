package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screen of an agent's group of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-ui.md 1.2, design-approve.md 2.1・3 章). Each time it opens, every item is judged
// on its contents' digest (Groups.Screen, the store and git; never GitHub). The agent's
// reason is shown whole in a frame (group_band.go's reasonBox), the items with their
// states, why some are left out of the approval, and a preview of the cursor's item read
// from the store (its drafts, its title and body, the rewrite proposed).
//
// x excludes an item (asking first when its label takes others with it), u restores one,
// d discards the group (asking first, saying what is thrown away). The first y makes each
// item's screen as its own confirmation screen would (Prepare*: GitHub is read then only)
// and lists what each sends; a second y, a second later at the earliest, approves them all
// in one transaction (Publish.ApproveGroup). enter opens an item's confirmation screen;
// back here, the choices made on it are what y approves. There is no input: ctrl+s does
// nothing.

var (
	tGroupTitle = i18n.New("組 %s", "group %s")
	tGroupBy    = i18n.New("書き手 %s", "by %s")
	// tLaneHead is a lane on a heading (#221, approval-lane design-ui.md 1.5).
	tLaneHead       = i18n.New("レーン %s", "lane %s")
	tGroupMade      = i18n.New("作った %s", "made %s")
	tGroupItemsN    = i18n.NewN("%d 件", "%d item", "%d items")
	tGroupWaitingN  = i18n.New("承認待ち %d", "%d waiting")
	tGroupExcludedN = i18n.New("外した %d", "%d excluded")
	tGroupChangedN  = i18n.New("中身が変わった %d", "%d changed")
	tGroupBlockedN  = i18n.New("開けない %d", "%d blocked")
	tGroupSentN     = i18n.New("送った %d/%d", "sent %d/%d")
	tGroupFailedN   = i18n.New("失敗 %d", "%d failed")
	// openspec key-hints design-screens.md 2.7.
	tGroupKeys = i18n.New("enter 件の確認  y まとめて承認  x 外す  u 戻す  d 組を捨てる",
		"enter the item  y approve all  x exclude  u restore  d drop group")
	tGroupLoading      = i18n.New("組を読んでいます…", "reading the group…")
	tGroupNone         = i18n.New("このリポジトリでは組を開けません", "groups cannot be opened in this repository")
	tGroupChangedAt    = i18n.New("組を作ったあとに中身が変わりました", "its contents changed after the group was made")
	tGroupDraftsN      = i18n.NewN("下書き %d 件", "%d draft", "%d drafts")
	tGroupRewrite      = i18n.New("題と本文の書き換えの案", "a rewrite of the title and body proposed")
	tGroupNoPreview    = i18n.New("(送る中身を読めません)", "(what it sends cannot be read)")
	tGroupExcludeLabel = i18n.New("[%d] を外すと、%s の %s も外れます。y で外す",
		"excluding [%d] excludes %s's %s too: y excludes them")
	tGroupExcluded   = i18n.New("外しました", "excluded")
	tGroupRestored   = i18n.New("戻しました", "restored")
	tGroupDiscardAsk = i18n.New("組を捨てます: %s の案を捨てます。%s は単独の承認待ちに戻ります。y で捨てる",
		"discard the group: the proposals of %s are thrown away; %s wait to be approved alone again. y discards it")
	tGroupDiscardProps = i18n.New("組を捨てます: %s の案を捨てます。y で捨てる",
		"discard the group: the proposals of %s are thrown away. y discards it")
	tGroupDiscardBack = i18n.New("組を捨てます: %s は単独の承認待ちに戻ります。y で捨てる",
		"discard the group: %s wait to be approved alone again. y discards it")
	tGroupDiscardOnly = i18n.New("組を捨てます。y で捨てる", "discard the group. y discards it")
	tGroupDiscarded   = i18n.New("組を捨てました", "the group is discarded")
	tGroupPreparing   = i18n.New("件ごとの確認の画面を作っています…", "making each item's confirmation…")
	tGroupApproveAsk  = i18n.NewN("%s を承認します (%d 件)。もう一度 y で承認", "approve %s (%d item): y again approves",
		"approve %s (%d items): y again approves")
	tGroupApproving = i18n.New("承認しています…", "approving…")
	tGroupPicksGone = i18n.New("%s (件の確認の画面での選びは捨てました。y で今の中身から作り直します)",
		"%s (the choices made on the items' confirmations are dropped: y makes them again from what is there now)")
	tGroupApproved    = i18n.NewN("組の %d 件を承認しました", "approved %d item of the group", "approved %d items of the group")
	tGroupPrepFailed  = i18n.New("[%d] の確認の画面を作れません: %s", "item [%d]'s confirmation cannot be made: %s")
	tGroupNoApprover  = i18n.New("このリポジトリでは承認できません", "nothing can be approved in this repository")
	tGroupSumReplies  = i18n.NewN("返事 %d 件", "%d reply", "%d replies")
	tGroupSumResolves = i18n.NewN("解決 %d", "%d resolved", "%d resolved")
	tGroupSumQuote    = i18n.New("「%s」", " \"%s\"")
	tGroupSumLines    = i18n.NewN("行のコメント %d 件", "%d line comment", "%d line comments")
	tGroupSumPR       = i18n.New("PR「%s」", "PR %q")
	tGroupSumEdit     = i18n.New("「%s」→「%s」", "%q to %q")
	tGroupSumMerge    = i18n.New("%s でマージ", "merge by %s")
	tGroupSumLink     = i18n.New("PR #%d「%s」を取り込む", "link PR #%d %q")
	// #303 (openspec/changes/archive/2026-12-23-approve-proposal design.md 4 章).
	tGroupApproves  = i18n.New("⚠ APPROVE で送る: %d 件 (うち agent の案のまま %d 件)", "⚠ sent as APPROVE: %d (%d as the agent proposed)")
	tGroupMoreGists = i18n.NewN("%s ほか %d 件", "%s %d more", "%s %d more")
	tGroupSumReason = i18n.New("理由「%s」", "reason \"%s\"")
	tGroupNoRoom    = i18n.New("画面が小さく、agent の案のまま承認する件や取り下げの提案がある件を出しきれないので承認しません。画面を広げてください", "not approved: the screen is too small to show what is approved as the agent proposed or suggested for withdrawal; make it larger")
	tGroupSumStack  = i18n.New("下書きのレビューに積む (pending)", "stack on the pending review")
	tGroupNotOpened = i18n.New("この件は開けません", "this item cannot be opened")
)

// groupWaitY is how long the second y waits after the first's list is shown (the
// confirmation screens' wait of a screen opened from outside, confirmHeld).
const groupWaitY = remoteWaitY

// groupPeek is what the preview of a change of the group shows, read from the store.
type groupPeek struct {
	ov     *readmodel.Overview
	drafts []readmodel.DraftItem
	err    string
}

// groupPrepared is the first y's screen of an item: its values and their gist.
type groupPrepared struct {
	n    int
	pv   readmodel.Screen
	gist string
}

// groupView is the screen of group id (a view).
type groupView struct {
	id      string
	scr     *readmodel.GroupScreen
	err     string
	loading bool
	seq     int // the read on its way (an older one coming back late is dropped)
	sel     int
	off     int
	// whole shows the reason whole (t): else it is cut to leave room for the items and
	// the notes, so that the agent's text cannot push them off the screen.
	whole bool
	orig  string // the change open when the screen opened (put back on esc)
	peeks map[string]*groupPeek
	// picks are the items' screens with the user's choices, kept from their confirmation
	// screens opened with enter (by number); opened the items enter opened, children their
	// confirmation screens on the way back.
	picks    map[int]any
	opened   map[int]bool
	children map[int]confirmScreen
	// The first y's screens, and when the second y may come.
	prepared  []groupPrepared
	readyAt   time.Time
	cramped   bool // as last drawn, no room to say that an APPROVE is as proposed
	preparing bool
	busy      bool
}

// openGroup opens the screen of group id on top.
func (m *Model) openGroup(id string) tea.Cmd {
	if m.opt.Groups == nil {
		m.setStatus(tGroupNone.In(m.lang))
		return nil
	}
	g := &groupView{id: id, orig: m.changeID, peeks: map[string]*groupPeek{}, picks: map[int]any{},
		opened: map[int]bool{}, children: map[int]confirmScreen{}}
	m.pushView(g)
	return g.load(m)
}

// load reads the group (and the store's view of its changes) again.
func (g *groupView) load(m *Model) tea.Cmd {
	g.seq++
	seq := g.seq
	g.loading = true
	gs, q, ctx, id := m.opt.Groups, m.opt.Query, m.ctx, g.id
	return func() tea.Msg {
		scr, err := gs.Screen(ctx, id)
		peeks := map[string]*groupPeek{}
		if err == nil && q != nil {
			for _, it := range scr.Items {
				if _, ok := peeks[it.ChangeID]; ok {
					continue
				}
				p := &groupPeek{}
				if ov, err := q.Overview(ctx, me, it.ChangeID); err != nil {
					p.err = i18n.Message(i18n.Default(), err)
				} else {
					p.ov = &ov
				}
				if ds, err := q.Drafts(ctx, me, it.ChangeID); err == nil {
					p.drafts = ds.Drafts
				}
				peeks[it.ChangeID] = p
			}
		}
		return groupMsg{fn: func(m *Model) tea.Cmd {
			if seq != g.seq {
				return nil
			}
			g.loading = false
			if err != nil {
				g.err = i18n.Message(m.lang, err)
				return nil
			}
			g.err, g.scr, g.peeks = "", &scr, peeks
			g.sel = min(g.sel, max(len(scr.Items)-1, 0))
			return nil
		}}
	}
}

// opening follows a confirmation screen cs (of change and kind) on show: one of an item
// this screen opened with enter is its child, whose choices are taken back here.
func (g *groupView) opening(cs confirmScreen, change, kind string) {
	if g.scr == nil {
		return
	}
	for _, it := range g.scr.Items {
		if g.opened[it.N] && it.ChangeID == change && it.Kind == kind {
			g.children[it.N] = cs
		}
	}
}

// takeBack keeps the choices of the items' confirmation screens closed since.
func (g *groupView) takeBack(m *Model) {
	for n, cs := range g.children {
		if containsView(m.stack, cs) {
			continue // still open, under another screen
		}
		if pv := cs.screenPreview(); pv != nil {
			g.picks[n] = pv
		}
		delete(g.children, n)
	}
}

// containsView reports whether v is on stack.
func containsView(stack []view, v view) bool {
	for _, s := range stack {
		if s == v {
			return true
		}
	}
	return false
}

func (g *groupView) title(m *Model) string { return tGroupTitle.F(m.lang, g.id) }

func (g *groupView) keys(m *Model) string { return tGroupKeys.In(m.lang) }

func (g *groupView) help(m *Model) []string { return groupHelp(m.lang) }

// item is the item under the cursor (nil none).
func (g *groupView) item() *readmodel.GroupItemView {
	if g.scr == nil || g.sel < 0 || g.sel >= len(g.scr.Items) {
		return nil
	}
	return &g.scr.Items[g.sel]
}

func (g *groupView) lines(m *Model, w, room int) []string {
	g.takeBack(m)
	l := m.lang
	if g.scr == nil {
		switch {
		case g.err != "":
			return []string{stErr.Render(cut(" "+g.err, w))}
		default:
			return []string{stDim.Render(" " + tGroupLoading.In(l))}
		}
	}
	s := g.scr
	by := tGroupBy.F(l, oneLine(s.CreatedBy))
	if s.Lane != "" {
		// The group's lane before its writer (approval-lane design-ui.md 1.5).
		by = tLaneHead.F(l, s.Lane) + "   " + by
	}
	head := []string{spreadCut(" "+tGroupTitle.F(l, s.ID)+"   "+s.Scope, by+" ", w),
		cut(" "+tGroupMade.F(l, s.CreatedAt.Local().Format("2006-01-02 15:04"))+"   "+tGroupItemsN.N(l, len(s.Items), len(s.Items))+
			"   "+groupCounts(l, s.Items), w)}
	if g.err != "" {
		head = append(head, stErr.Render(cut(" "+g.err, w)))
	}
	var list []string
	for i, it := range s.Items {
		list = append(list, g.itemLine(m, it, i == g.sel, w))
	}
	for _, n := range s.Notes {
		list = append(list, stWarn.Render(cut(" ⚠ "+oneLine(n), w)))
	}
	var foot []string
	if g.preparing {
		foot = append(foot, stDim.Render(" "+tGroupPreparing.In(l)))
	}
	if len(g.prepared) > 0 {
		foot = append(foot, g.preparedLines(l, w, room)...)
	}
	// The reason's frame takes what the header, the items, the notes and the footer
	// leave (at least a line of it), unless t asked for it whole.
	box := reasonBox(l, s.CreatedBy, s.Rationale, w, 0)
	if !g.whole {
		fixed := len(head) + 1 + len(list)
		if len(foot) > 0 {
			fixed += len(foot) + 1
		}
		if len(head)+len(box)+1+len(list) > room || fixed+len(box) > room {
			if most := room - fixed - 3; len(box) > 2 && most < len(box)-2 {
				box = reasonBoxMore(l, s.CreatedBy, s.Rationale, w, max(most, 1), tGroupReasonMoreHere)
			}
		}
	}
	head = append(head, box...)
	// The cursor's item stays on the screen.
	if at := len(head) + 1 + g.sel; at >= g.off+room {
		g.off = at - room + 1
	} else if at < g.off {
		g.off = at
	}
	prev := g.preview(m, max(w-2, 10))
	out := append(head, "")
	if w >= 120 {
		lw := w / 2
		rw := w - lw - 3
		body := sideBySide(list, g.preview(m, rw), lw, rw, max(len(list), min(len(prev), room)))
		out = append(out, body...)
	} else {
		out = append(out, list...)
		if len(prev) > 0 {
			out = append(out, "")
			out = append(out, prev...)
		}
	}
	if len(foot) > 0 {
		if keep := max(room-len(foot)-1, 0); len(out) > keep {
			out = out[:keep]
		}
		out = append(out, "")
		out = append(out, foot...)
		// The last lines are what the second y is asked with: they are never cut off.
		g.off = max(len(out)-room, 0)
	}
	return scrolled(out, &g.off, room)
}

// asApprove reports whether p sends an APPROVE at once, and whether as an agent proposed it.
func (p groupPrepared) asApprove() (approve, asProposed bool) {
	pv, ok := p.pv.(readmodel.ReviewPreview)
	return ok && !pv.IsPending() && pv.Event == readmodel.ReviewApprove, ok && pv.AsProposed()
}

// preparedLines are the first y's list: each item's gist, how many are sent as APPROVE and
// what the second y does (openspec/changes/archive/2026-12-23-approve-proposal design.md 4 章). On a low screen
// the gists give way, those not sent as APPROVE first, never the last two lines.
func (g *groupView) preparedLines(l i18n.Lang, w, room int) []string {
	var ns, approves, suggested []string
	asProposed := 0
	for _, p := range g.prepared {
		n := "[" + itoa(p.n) + "]"
		ns = append(ns, n)
		if p.sendsSuggested() {
			suggested = append(suggested, n)
		}
		approve, proposed := p.asApprove()
		if approve {
			approves = append(approves, n)
		}
		if proposed {
			asProposed++
		}
	}
	var last []string
	if len(approves) > 0 {
		last = append(last, stWarn.Render(cut(" "+tGroupApproves.F(l, len(approves), asProposed)+" "+strings.Join(approves, " "), w)))
	}
	if len(suggested) > 0 {
		// The second y is the question of those too (suggested.go).
		for _, s := range wrap(tSugGroup.F(l, strings.Join(suggested, " ")), " ", w) {
			last = append(last, stWarn.Render(s))
		}
	}
	ask := " " + tGroupApproveAsk.N(l, len(ns), strings.Join(ns, " "), len(ns))
	for n := len(ns) - 1; n > 0 && cellWidth(ask) > w; n-- {
		ask = " " + tGroupApproveAsk.N(l, len(ns), strings.Join(ns[:n], " ")+" "+gl().Ellipsis, len(ns))
	}
	last = append(last, stWarn.Render(cut(ask, w)))
	g.cramped = asProposed > 0 && (room < len(last) || w < 1+cellWidth(tGroupApproves.F(l, len(approves), asProposed))) ||
		len(suggested) > 0 && room < len(last)

	// The heading and some of the items keep a third of the screen, and an empty line.
	most := max(room-room/3-1-len(last), 0)
	left := map[int]bool{}
	if len(g.prepared) > most {
		most = max(most-1, 0) // the line of those left out
		for pass := range 3 {
			for i := len(g.prepared) - 1; i >= 0 && len(g.prepared)-len(left) > most; i-- {
				approve, proposed := g.prepared[i].asApprove()
				if pass == 2 || pass == 1 && !proposed || !approve {
					left[i] = true
				}
			}
		}
	}
	var out []string
	for i, p := range g.prepared {
		if left[i] {
			continue
		}
		line := cut(" "+p.gist, w)
		if approve, _ := p.asApprove(); approve {
			line = strings.Replace(line, readmodel.ReviewApprove, stWarn.Render(readmodel.ReviewApprove), 1)
		}
		out = append(out, line)
	}
	if n := len(left); n > 0 {
		out = append(out, stDim.Render(cut(" "+tGroupMoreGists.N(l, n, gl().Ellipsis, n), w)))
	}
	return append(out, last...)
}

// itemLine is item it's line: its number, the cursor, its pull request (its change's id
// when it has none), what it sends, its label, its state and the gist of its contents.
func (g *groupView) itemLine(m *Model, it readmodel.GroupItemView, on bool, w int) string {
	l := m.lang
	mark := "  "
	if on {
		mark = gl().Here + " "
	}
	where := shortChange(it.ChangeID)
	if n := m.prOf(it.ChangeID); n > 0 {
		where = "#" + itoa(n)
	}
	left := " [" + itoa(it.N) + "] " + mark + where + " " + groupKindWord(l, it.Kind)
	if it.Group != "" {
		left += "  " + it.Group
	}
	right := groupStateWord(l, it.State)
	if gist := g.gist(m, it); gist != "" {
		right += "   " + gist
	}
	line := spreadCut(left, right, w)
	if on {
		return stRowSel.Render(line)
	}
	return line
}

// prOf is the pull request's number of change id as the list read it (0 none).
func (m *Model) prOf(id string) int {
	for _, b := range m.board {
		if b.ID == id {
			return b.PRNumber
		}
	}
	return 0
}

// shortChange is a change's id cut for a line.
func shortChange(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// gist is the short summary of item it's contents, read from the store.
func (g *groupView) gist(m *Model, it readmodel.GroupItemView) string {
	l := m.lang
	if it.State == string(review.GroupChanged) {
		return tGroupChangedAt.In(l)
	}
	p := g.peeks[it.ChangeID]
	if p == nil {
		return ""
	}
	switch it.Kind {
	case readmodel.ScreenRespond, readmodel.ScreenReview:
		n := len(sendableDrafts(p.drafts))
		return tGroupDraftsN.N(l, n, n)
	case readmodel.ScreenEdit:
		return tGroupRewrite.In(l)
	}
	if p.ov != nil {
		return oneLine(p.ov.Title)
	}
	return ""
}

// sendableDrafts are the drafts of ds that are not memos nor plans (a thread's plan is
// never sent: openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章).
func sendableDrafts(ds []readmodel.DraftItem) []readmodel.DraftItem {
	var out []readmodel.DraftItem
	for _, d := range ds {
		if !d.Memo && !isPlan(d) {
			out = append(out, d)
		}
	}
	return out
}

// preview is the cursor's item's contents as the store holds them, w cells wide (the
// dashboard's p: the drafts' texts, the pull request's title and body, the rewrite).
func (g *groupView) preview(m *Model, w int) []string {
	it := g.item()
	if it == nil {
		return nil
	}
	p := g.peeks[it.ChangeID]
	if p == nil || (p.ov == nil && len(p.drafts) == 0) {
		return []string{stDim.Render(" " + tGroupNoPreview.In(m.lang))}
	}
	var out []string
	text := func(s string) {
		for _, line := range strings.Split(s, "\n") {
			for _, part := range strings.Split(wrapCells(oneLine(line), max(w-3, 4)), "\n") {
				out = append(out, "   "+part)
			}
		}
	}
	head := func(s string) { out = append(out, stHeader.Render(cut(" "+s, w))) }
	switch it.Kind {
	case readmodel.ScreenRespond, readmodel.ScreenReview:
		for _, d := range sendableDrafts(p.drafts) {
			place := oneLine(d.Path)
			if d.Line > 0 {
				place += ":" + itoa(d.Line)
			}
			head(strings.TrimSpace(place + " " + oneLine(d.WrittenBy)))
			text(string(d.Body))
		}
	case readmodel.ScreenEdit:
		if p.ov != nil && p.ov.PREdit != nil {
			e := p.ov.PREdit
			if e.SetTitle {
				head(tGroupSumEdit.F(m.lang, oneLine(p.ov.Title), oneLine(e.Title)))
			}
			if e.SetBody {
				text(string(e.Body))
			}
		}
	default:
		if p.ov != nil {
			head(oneLine(p.ov.Title))
			text(string(p.ov.Body))
		}
	}
	return out
}

func (g *groupView) key(m *Model, s string) tea.Cmd {
	g.takeBack(m)
	l := m.lang
	switch s {
	case "esc", "q":
		m.drop(g)
		m.afterOv, m.afterOvID, m.afterAt = nil, "", nil // (enter's item, not read yet)
		if g.orig != "" && m.changeID != g.orig {
			return m.enter(g.orig)
		}
		return nil
	case "j", "down":
		if g.scr != nil && g.sel < len(g.scr.Items)-1 {
			g.sel++
		}
		return nil
	case "k", "up":
		if g.sel > 0 {
			g.sel--
		}
		return nil
	case "y":
		return g.approve(m)
	case "t":
		g.whole, g.off = !g.whole, 0
		return nil
	}
	if g.scr == nil || g.busy || g.preparing {
		return nil
	}
	switch s {
	case "enter":
		g.prepared = nil
		return g.enterItem(m)
	case "x":
		g.prepared = nil
		return g.exclude(m)
	case "u":
		g.prepared = nil
		it := g.item()
		if it == nil {
			return nil
		}
		return g.write(m, tGroupRestored.In(l), func(ctx context.Context, gs Groups, rev int) error {
			return gs.Restore(ctx, me, g.id, rev, it.N)
		})
	case "d":
		g.prepared = nil
		m.ask(g.discardText(l), func() tea.Cmd {
			return g.write(m, tGroupDiscarded.In(l), func(ctx context.Context, gs Groups, rev int) error {
				return gs.Discard(ctx, me, g.id, rev)
			})
		})
	}
	return nil
}

// write runs fn on the group at the rev shown, then reads it again.
func (g *groupView) write(m *Model, ok string, fn func(ctx context.Context, gs Groups, rev int) error) tea.Cmd {
	gs, ctx, rev := m.opt.Groups, m.ctx, g.scr.Rev
	g.busy = true
	return m.track(func() tea.Msg {
		err := fn(ctx, gs, rev)
		return groupMsg{fn: func(m *Model) tea.Cmd {
			g.busy = false
			if err != nil {
				m.setErr(err)
			} else {
				m.setStatus(ok)
			}
			return g.load(m)
		}}
	})
}

// exclude is x on the cursor's item: at once, or asked first when its label takes
// other items with it; an approved item is refused.
func (g *groupView) exclude(m *Model) tea.Cmd {
	it := g.item()
	if it == nil {
		return nil
	}
	l := m.lang
	switch review.GroupItemState(it.State) {
	case review.GroupSending, review.GroupSent, review.GroupHeld, review.GroupFailed:
		m.setErr(review.ErrGroupApproved)
		return nil
	}
	n := it.N
	do := func() tea.Cmd {
		return g.write(m, tGroupExcluded.In(l), func(ctx context.Context, gs Groups, rev int) error {
			return gs.Exclude(ctx, me, g.id, rev, n)
		})
	}
	var with []string
	if it.Group != "" {
		for _, o := range g.scr.Items {
			if o.N != n && o.Group == it.Group && o.State != string(review.GroupExcluded) {
				with = append(with, "["+itoa(o.N)+"]")
			}
		}
	}
	if len(with) == 0 {
		return do()
	}
	m.ask(tGroupExcludeLabel.F(l, n, it.Group, strings.Join(with, " ")), do)
	return nil
}

// discardText is d's question: whose proposals are thrown away (the items waiting of a
// proposal: edit_pr, link_pr, review_pr), which go back to wait alone.
func (g *groupView) discardText(l i18n.Lang) string {
	var props, back []string
	for _, it := range g.scr.Items {
		switch review.GroupItemState(it.State) {
		case review.GroupSending, review.GroupSent, review.GroupHeld, review.GroupFailed, review.GroupGone:
			continue
		}
		n := "[" + itoa(it.N) + "]"
		if it.State == string(review.GroupWaiting) &&
			(it.Kind == readmodel.ScreenEdit || it.Kind == readmodel.ScreenLink || it.Kind == readmodel.ScreenReview) {
			props = append(props, n)
			continue
		}
		back = append(back, n)
	}
	p, b := strings.Join(props, " "), strings.Join(back, " ")
	switch {
	case p != "" && b != "":
		return tGroupDiscardAsk.F(l, p, b)
	case p != "":
		return tGroupDiscardProps.F(l, p)
	case b != "":
		return tGroupDiscardBack.F(l, b)
	}
	return tGroupDiscardOnly.In(l)
}

// enterItem opens the cursor's item's confirmation screen, as its change's key would
// (readmodel.ScreenKey): the change read first when another one is open.
func (g *groupView) enterItem(m *Model) tea.Cmd {
	it := g.item()
	if it == nil {
		return nil
	}
	key := readmodel.ScreenKey(it.Kind)
	g.opened[it.N] = true
	open := func(m *Model) tea.Cmd {
		m.fromGroup = true // (the agent made the group: it does not bring up askTakeBack)
		defer func() { m.fromGroup = false }()
		return m.oview.key(m, key)
	}
	if m.changeID == it.ChangeID && m.ov != nil && m.ov.ID == it.ChangeID {
		return open(m)
	}
	cmd := m.enter(it.ChangeID)
	m.afterOv, m.afterOvID, m.afterAt = open, it.ChangeID, m.askedHere()
	return cmd
}

// approve is y: the first makes every item's screen the approval takes and lists them;
// the second, a second later at the earliest, approves them in one transaction.
func (g *groupView) approve(m *Model) tea.Cmd {
	l := m.lang
	if g.scr == nil || g.busy || g.preparing {
		return nil
	}
	if m.opt.Publish == nil {
		m.setStatus(tGroupNoApprover.In(l))
		return nil
	}
	if g.loading {
		m.setStatus(tReadingAgain.In(l)) // (the items on show may not be those there now)
		return nil
	}
	if len(g.prepared) > 0 {
		if m.opt.Now().Before(g.readyAt) {
			m.setStatus(tConfirmWait.In(l))
			return nil
		}
		drawn := g.cramped
		if m.renderView(g); drawn || g.cramped {
			m.setStatus(tGroupNoRoom.In(l))
			return nil
		}
		return g.approveNow(m)
	}
	if len(g.scr.Approvable) == 0 {
		m.setErr(review.ErrGroupNothing)
		return nil
	}
	type job struct {
		n            int
		kind, change string
		pick         any
	}
	var jobs []job
	for _, n := range g.scr.Approvable {
		for _, it := range g.scr.Items {
			if it.N == n {
				jobs = append(jobs, job{n: n, kind: it.Kind, change: it.ChangeID, pick: g.picks[n]})
			}
		}
	}
	g.preparing = true
	m.setStatus(tGroupPreparing.In(l))
	ctx, seq, at := m.ctx, g.seq, m.askedHere()
	return m.track(func() tea.Msg {
		var out []groupPrepared
		var failed error
		for _, j := range jobs {
			pv, _ := j.pick.(readmodel.Screen) // (nil of anything else, which ApproveGroup refuses)
			choices, again := j.pick.(pickAgain)
			if j.pick == nil || again {
				var err error
				if pv, err = m.prepareItem(ctx, j.kind, j.change); err == nil {
					pv, err = choices.on(pv)
				}
				if err != nil {
					failed = i18n.Errorf(tGroupPrepFailed, j.n, i18n.Message(l, err))
					break
				}
			}
			out = append(out, groupPrepared{n: j.n, pv: pv, gist: groupGist(l, j.n, pv)})
		}
		return groupMsg{fn: func(m *Model) tea.Cmd {
			g.preparing = false
			if failed != nil {
				m.setErr(failed)
				return g.load(m)
			}
			// Listed only on the group's screen with nothing over it (late_screen.go): the second
			// y waits from when the list is seen.
			return m.openLate(at, func(*asked) tea.Cmd {
				if seq != g.seq {
					return nil // read again meanwhile: y again
				}
				g.prepared, g.readyAt = out, m.opt.Now().Add(groupWaitY)
				m.setStatus("")
				return nil
			})
		}}
	})
}

// approveNow approves the screens of the first y.
func (g *groupView) approveNow(m *Model) tea.Cmd {
	l := m.lang
	pvs := make([]readmodel.Screen, len(g.prepared))
	for i, p := range g.prepared {
		pvs[i] = p.pv
	}
	g.prepared, g.busy = nil, true
	m.setStatus(tGroupApproving.In(l))
	p, ctx, id, rev, n := m.opt.Publish, m.ctx, g.id, g.scr.Rev, len(pvs)
	return m.track(func() tea.Msg {
		_, err := p.ApproveGroup(ctx, me, id, rev, pvs)
		return groupMsg{fn: func(m *Model) tea.Cmd {
			g.busy = false
			var ls *app.LinkedSyncError
			switch {
			case err == nil:
				m.setStatus(tGroupApproved.N(l, n, n))
			case errors.As(err, &ls):
				// Approved; the sync of a linked change failed (the approval stands).
				m.setErr(err)
			default:
				// Refused (the contents or the group moved, say): choices kept from the
				// items' confirmations may be what is stale, so they go, and the next y
				// makes the screens again.
				if len(g.picks) > 0 {
					err = i18n.Errorf(tGroupPicksGone, i18n.Message(l, err))
					clear(g.picks)
				}
				m.setErr(err)
				return g.load(m)
			}
			clear(g.picks)
			return tea.Batch(g.load(m), m.send())
		}}
	})
}

// prepareItem makes the screen of kind of change as its confirmation screen does: nil, not
// a screen of zero values, when it fails.
func (m *Model) prepareItem(ctx context.Context, kind, change string) (readmodel.Screen, error) {
	p := m.opt.Publish
	var pv readmodel.Screen
	var err error
	switch kind {
	case readmodel.ScreenPublish:
		pv, err = p.Prepare(ctx, me, change, false)
	case readmodel.ScreenRespond:
		pv, err = p.PrepareRespond(ctx, me, change, false)
	case readmodel.ScreenReview:
		pv, err = p.PrepareReview(ctx, me, change, false)
	case readmodel.ScreenMerge:
		pv, err = p.PrepareMerge(ctx, me, change)
	case readmodel.ScreenEdit:
		pv, err = p.PrepareEdit(ctx, me, change)
	case readmodel.ScreenLink:
		if m.opt.Sync == nil {
			return nil, errGroupNoLink
		}
		pv, err = m.opt.Sync.PrepareLink(ctx, me, change)
	default:
		return nil, errGroupNoLink
	}
	if err != nil {
		return nil, err
	}
	return pv, nil
}

var errGroupNoLink = i18n.Errorf(tGroupNotOpened)

// groupGist is the line of item n's screen pv the first y lists: what it sends.
func groupGist(l i18n.Lang, n int, pv readmodel.Screen) string {
	head := "[" + itoa(n) + "]"
	switch v := pv.(type) {
	case readmodel.PublishPreview:
		return head + " " + bodyGist(l, v.BodyThreads) + tGroupSumPR.F(l, oneLine(v.Title))
	case readmodel.RespondPreview:
		return head + " " + respondGist(l, v.Number, v.Replies, v.Resolves)
	case readmodel.ReviewPreview:
		lines := 0
		for _, it := range v.Lines {
			if it.Selected {
				lines++
			}
		}
		kind := v.Event
		switch {
		case v.IsPending():
			kind = tGroupSumStack.In(l) // no kind is sent
		case eventProposed(v):
			kind += " " + tProposalMark.In(l)
		}
		s := head + " #" + itoa(v.Number) + " " + kind + tSep.In(l) + tGroupSumLines.N(l, lines, lines) +
			tSep.In(l) + respondGist(l, v.Number, v.Replies, v.Resolves)
		if v.AsProposed() && v.Proposal.ReasonToQuote() != "" {
			s += tSep.In(l) + tGroupSumReason.F(l, v.Proposal.ReasonToQuote())
		}
		return s
	case readmodel.MergePreview:
		return head + " #" + itoa(v.Number) + " " + tGroupSumMerge.F(l, v.Method)
	case readmodel.EditPreview:
		return head + " #" + itoa(v.Number) + " " + bodyGist(l, v.BodyThreads) + tGroupSumEdit.F(l, oneLine(v.BeforeTitle), oneLine(v.AfterTitle))
	case readmodel.LinkPreview:
		return head + " " + tGroupSumLink.F(l, v.Number, oneLine(v.Title))
	}
	return head
}

// respondGist is the replies picked and the threads resolved: "#41 返事 2 件「…」 ・ 解決 1".
func respondGist(l i18n.Lang, number int, replies, resolves []readmodel.RespondItem) string {
	n, first, res := 0, "", 0
	for _, r := range replies {
		if !r.Selected {
			continue
		}
		n++
		if first == "" {
			first = oneLine(r.Body)
		}
		if r.Resolve {
			res++
		}
	}
	for _, r := range resolves {
		if r.Selected {
			res++
		}
	}
	s := "#" + itoa(number) + " " + tGroupSumReplies.N(l, n, n)
	if first != "" {
		s += tGroupSumQuote.F(l, cut(first, 40))
	}
	if res > 0 {
		s += tSep.In(l) + tGroupSumResolves.N(l, res, res)
	}
	return s
}

// groupCounts are the counts of items by their state that are not 0 (design-ui.md 1.1):
// waiting, excluded, changed, blocked, sent of approved, failed.
func groupCounts(l i18n.Lang, items []readmodel.GroupItemView) string {
	var waiting, excluded, changed, blocked, approved, sent, failed int
	for _, it := range items {
		switch review.GroupItemState(it.State) {
		case review.GroupWaiting:
			waiting++
		case review.GroupExcluded:
			excluded++
		case review.GroupChanged:
			changed++
		case review.GroupBlocked:
			blocked++
		case review.GroupSending:
			approved++
		case review.GroupSent:
			approved++
			sent++
		case review.GroupHeld, review.GroupFailed:
			approved++
			failed++
		}
	}
	var parts []string
	if waiting > 0 {
		parts = append(parts, tGroupWaitingN.F(l, waiting))
	}
	if excluded > 0 {
		parts = append(parts, tGroupExcludedN.F(l, excluded))
	}
	if changed > 0 {
		parts = append(parts, tGroupChangedN.F(l, changed))
	}
	if blocked > 0 {
		parts = append(parts, tGroupBlockedN.F(l, blocked))
	}
	if approved > 0 {
		parts = append(parts, tGroupSentN.F(l, sent, approved))
	}
	if failed > 0 {
		parts = append(parts, tGroupFailedN.F(l, failed))
	}
	return strings.Join(parts, tSep.In(l))
}

var (
	tGroupKindPublish = i18n.New("PR を出す", "publish the PR")
	tGroupKindRespond = i18n.New("返事を送る", "send the replies")
	tGroupKindMerge   = i18n.New("マージする", "merge")
	tGroupKindReview  = i18n.New("レビューを送る", "send the review")
	tGroupKindEdit    = i18n.New("題と本文を書き換える", "rewrite the title and body")
	tGroupKindLink    = i18n.New("PR を取り込む", "link the PR")

	tGroupStWaiting  = i18n.New("承認待ち", "waiting")
	tGroupStExcluded = i18n.New("外した", "excluded")
	tGroupStChanged  = i18n.New("中身が変わった", "changed")
	tGroupStBlocked  = i18n.New("開けない", "blocked")
	tGroupStSending  = i18n.New("送っている", "sending")
	tGroupStSent     = i18n.New("送った", "sent")
	tGroupStHeld     = i18n.New("保留", "held")
	tGroupStFailed   = i18n.New("失敗 (S で承認し直す)", "failed (S approves it again)")
	tGroupStGone     = i18n.New("もう無い", "gone")
)

// groupKindWord is what an item of kind sends, in words.
func groupKindWord(l i18n.Lang, kind string) string {
	switch kind {
	case readmodel.ScreenPublish:
		return tGroupKindPublish.In(l)
	case readmodel.ScreenRespond:
		return tGroupKindRespond.In(l)
	case readmodel.ScreenMerge:
		return tGroupKindMerge.In(l)
	case readmodel.ScreenReview:
		return tGroupKindReview.In(l)
	case readmodel.ScreenEdit:
		return tGroupKindEdit.In(l)
	case readmodel.ScreenLink:
		return tGroupKindLink.In(l)
	}
	return "?"
}

// groupStateWord is an item's state in words.
func groupStateWord(l i18n.Lang, st string) string {
	switch review.GroupItemState(st) {
	case review.GroupWaiting:
		return tGroupStWaiting.In(l)
	case review.GroupExcluded:
		return tGroupStExcluded.In(l)
	case review.GroupChanged:
		return tGroupStChanged.In(l)
	case review.GroupBlocked:
		return tGroupStBlocked.In(l)
	case review.GroupSending:
		return tGroupStSending.In(l)
	case review.GroupSent:
		return tGroupStSent.In(l)
	case review.GroupHeld:
		return tGroupStHeld.In(l)
	case review.GroupFailed:
		return tGroupStFailed.In(l)
	case review.GroupGone:
		return tGroupStGone.In(l)
	}
	return "?"
}
