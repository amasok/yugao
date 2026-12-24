package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The screen to choose a worktree of a bare repository (openspec/changes/archive/2026-12-14-ghq-anywhere
// design-tui.md 3 章): shown on enter on a bare repository's row, and when the TUI started
// in a bare repository (3.1). The worktrees are those workspace finds (no git); the one
// chosen is looked for again by the way in (CrossOptions.EnterWorktree), which opens the
// repository in it with the common directory that was read.

// WorktreeEnter is how CrossOptions.EnterWorktree opens the store: as it is (the zero
// value), migrated from From only, or made (Create; with Mine, the review of the
// viewer's own pull request Mine, Head into Base, is checked with git first).
type WorktreeEnter struct {
	Migrate    bool
	From       int
	Create     bool
	Mine       int
	Head, Base string
}

// The screen's texts.
var (
	tWtTitle      = i18n.New(" %s の worktree を選ぶ", " Choose a worktree of %s")
	tWtStoreOK    = i18n.New("bare・データあり", "bare · has data")
	tWtStoreNone  = i18n.New("bare・データなし", "bare · no data")
	tWtStoreOld   = i18n.New("bare・古い版のデータ", "bare · older data")
	tWtStoreNew   = i18n.New("bare・新しい版のデータ", "bare · newer data")
	tWtStoreBad   = i18n.New("bare・読めません", "bare · unreadable")
	tWtDefault    = i18n.New("既定のブランチ", "default branch")
	tWtChanges    = i18n.NewN("変更 %d", "%d change", "%d changes")
	tWtExcluded   = i18n.NewN("  対象外 %d 件 (gitfile が別のリポジトリを指す など)", "  %d excluded (its gitfile points at another repository, …)", "  %d excluded (their gitfiles point at another repository, …)")
	tWtMore       = i18n.NewN("  ほか %d 件", "  %d more", "  %d more")
	tWtKeys       = i18n.New("enter 開く  esc 戻る", "enter open  esc back")
	tWtReading    = i18n.New("%s の worktree を探しています…", "looking for the worktrees of %s…")
	tWtNone       = i18n.New("%s: worktree がありません (git worktree add で作ってください)", "%s: there is no worktree (make one with git worktree add)")
	tWtNoWay      = i18n.New("worktree を選べません。worktree の中で yugao を開いてください", "cannot choose a worktree; open yugao inside a worktree")
	tWtNoData     = i18n.New("%s に yugao のデータを作って開きますか (%s/yugao を作ります) y/n", "make yugao's data in %s and open it (makes %s/yugao)? y/n")
	tWtNewer      = i18n.New("%s は新しい yugao のデータです。新しい yugao で開いてください", "%s has data of a newer yugao; open it with a newer yugao")
	tWtUnreadable = i18n.New("%s: %s", "%s: %s")
)

// wtFollow is what is done once a worktree is known: req (its change, pull request, …)
// gone into there, or the confirmation to start the viewer's pull request asked (mine).
// branch's worktree is gone into without the screen when there is one. auto: another
// person's pull request (#203), whose review needs only its head and base fetched into the
// common directory, so any worktree does: it is chosen without the screen (wtDefault).
type wtFollow struct {
	req    enterReq
	branch string
	mine   *mineAsk
	auto   bool
}

// wtPick is the screen to choose a worktree of the bare repository key.
type wtPick struct {
	key    string
	list   readmodel.RepoWorktrees
	cursor int
	off    int // the first line shown of the list (#206)
	follow wtFollow
}

// wtListMsg is the worktrees of key read.
type (
	wtListMsg struct {
		at  *crossSpot
		key string
		late.Reply[crossTicket, wtRead]
	}
	wtRead struct {
		list   readmodel.RepoWorktrees
		err    error
		follow wtFollow
	}
)

// toWorktree reads the worktrees of the bare repository key, then goes on (gotWorktrees).
func (c *CrossModel) toWorktree(key string, f wtFollow) tea.Cmd {
	if c.opt.Worktrees == nil {
		c.setStatus(tWtNoWay.In(c.lang))
		return nil
	}
	c.setStatus(tWtReading.F(c.lang, c.repoLabel(key, "")))
	spot, at, ctx, read := c.spot(), c.ticket(), c.bg, c.opt.Worktrees
	return func() tea.Msg {
		l, err := read(ctx, key)
		return wtListMsg{at: spot, key: key, Reply: late.Of(at, wtRead{list: l, err: err, follow: f})}
	}
}

// enterVia goes into req's repository for another person's pull request (starting it, or
// its open change): a bare one by one of its worktrees chosen without the screen (#203),
// others as they are.
func (c *CrossModel) enterVia(req enterReq) tea.Cmd {
	if cr, ok := c.repos[req.name]; ok && cr.Bare && req.wt == "" && !c.isHere(req.name) {
		return c.toWorktree(req.name, wtFollow{req: req, auto: true})
	}
	return c.enter(req)
}

// gotWorktrees goes into the worktree of the branch asked for, or the only one, or shows
// the screen to choose one (design-tui.md 3 章).
func (c *CrossModel) gotWorktrees(msg wtListMsg) tea.Cmd {
	read, ok := msg.Take(c.slot())
	if !ok {
		return nil
	}
	c.status = ""
	if read.err != nil {
		if read.err != context.Canceled {
			c.setErr(read.err)
		}
		return nil
	}
	l := read.list
	name := c.wtName(msg.key, l)
	if b := read.follow.branch; b != "" {
		for _, r := range l.Rows {
			if r.Branch.String() == b {
				return c.wtChosen(msg.key, l, r, read.follow)
			}
		}
	}
	switch len(l.Rows) {
	case 0:
		if l.Note != "" {
			c.status, c.isErr = tWtUnreadable.F(c.lang, name, oneLine(l.Note.String())), true
		} else {
			c.status, c.isErr = tWtNone.F(c.lang, name), true
		}
		return nil
	case 1:
		return c.wtChosen(msg.key, l, l.Rows[0], read.follow)
	}
	i := c.wtDefault(msg.key, l)
	if read.follow.auto {
		return c.wtChosen(msg.key, l, l.Rows[i], read.follow)
	}
	c.wtPick = &wtPick{key: msg.key, list: l, follow: read.follow, cursor: i}
	return nil
}

// wtDefault is the index of the worktree of key to offer first (l has one at least): the
// one opened before in this process, else the one on the bare repository's HEAD, else the
// first (design-tui.md 3 章).
func (c *CrossModel) wtDefault(key string, l readmodel.RepoWorktrees) int {
	if last := c.lastWT[key]; last != "" {
		for i, r := range l.Rows {
			if r.Open.String() == last {
				return i
			}
		}
	}
	if l.Head != "" {
		for i, r := range l.Rows {
			if r.Branch == l.Head {
				return i
			}
		}
	}
	return 0
}

// wtName is the bare repository key's name to show.
func (c *CrossModel) wtName(key string, l readmodel.RepoWorktrees) string {
	return c.repoLabel(key, l.Name)
}

// wtChosen goes into the worktree row of key as its store allows (design-tui.md 3 章 の表).
func (c *CrossModel) wtChosen(key string, l readmodel.RepoWorktrees, row readmodel.WorktreeRow, f wtFollow) tea.Cmd {
	wt := row.Open.String()
	name := c.wtName(key, l)
	if f.mine != nil {
		a := *f.mine
		a.wt = wt
		c.mineAsk = &a
		return nil
	}
	req := f.req
	req.name, req.wt = key, wt
	switch l.Store.Status {
	case readmodel.CrossOK:
		return c.enter(req)
	case readmodel.CrossOlder:
		// What the row asked for (a change, another person's PR) follows the migration.
		c.mig = &migState{name: key, have: l.Store.Version, wt: wt, req: &req,
			gitDir: termsafe.Visible(l.GitDir.String())}
	case readmodel.CrossNewer:
		c.status, c.isErr = tWtNewer.F(c.lang, name), true
	case readmodel.CrossNoData:
		gd := termsafe.Visible(l.GitDir.String())
		c.confirm = &confirmState{text: tWtNoData.F(c.lang, name, gd), yes: func() tea.Cmd {
			// The store made, then what the row asked for (another person's PR) follows.
			r := req
			r.fresh = true
			return c.enter(r)
		}}
	default:
		c.status, c.isErr = tWtUnreadable.F(c.lang, name, oneLine(l.Store.Reason.String())), true
	}
	return nil
}

// wtPickKey is a key on the screen: move, enter goes in, esc goes back to the view.
func (c *CrossModel) wtPickKey(s string) tea.Cmd {
	p := c.wtPick
	switch s {
	case "j", "down":
		p.cursor = min(p.cursor+1, len(p.list.Rows)-1)
	case "k", "up":
		p.cursor = max(p.cursor-1, 0)
	case "esc":
		c.wtPick = nil
		c.status = ""
	case "q":
		return tea.Quit
	case "enter":
		c.wtPick = nil
		if p.cursor < 0 || p.cursor >= len(p.list.Rows) {
			return nil
		}
		return c.wtChosen(p.key, p.list, p.list.Rows[p.cursor], p.follow)
	}
	return nil
}

// wtStoreTag is the header's word on the store.
func (c *CrossModel) wtStoreTag(st string) string {
	switch st {
	case readmodel.CrossOK:
		return tWtStoreOK.In(c.lang)
	case readmodel.CrossNoData:
		return tWtStoreNone.In(c.lang)
	case readmodel.CrossOlder:
		return tWtStoreOld.In(c.lang)
	case readmodel.CrossNewer:
		return tWtStoreNew.In(c.lang)
	}
	return tWtStoreBad.In(c.lang)
}

// renderWtPick draws the screen.
func (c *CrossModel) renderWtPick() string {
	p := c.wtPick
	w := max(c.width, 20)
	title := tWtTitle.F(c.lang, c.wtName(p.key, p.list))
	tag := c.wtStoreTag(p.list.Store.Status)
	header := title
	if gap := w - cellWidth(title) - cellWidth(tag) - 1; gap > 0 {
		header = title + spaces(gap) + tag
	} else {
		header = title + "  " + tag
	}
	changes := map[string]int{}
	for _, r := range p.list.Store.Rows {
		changes[r.Head.String()]++
	}
	var tail []string
	if p.list.Excluded > 0 || p.list.More > 0 || p.list.Unusable > 0 {
		tail = append(tail, "")
	}
	if p.list.Unusable > 0 {
		tail = append(tail, stDim.Render("  "+tPlacesUnusable.F(c.lang, p.list.Unusable)))
	}
	if p.list.Excluded > 0 {
		tail = append(tail, stDim.Render(tWtExcluded.N(c.lang, p.list.Excluded, p.list.Excluded)))
	}
	if p.list.More > 0 {
		tail = append(tail, stDim.Render(tWtMore.N(c.lang, p.list.More, p.list.More)))
	}
	// The worktrees in a panel (#209).
	body := c.inPanel("", tWtKeys.In(c.lang), func(w, room int) []string {
		room = max(room-len(tail), 1)
		// On a screen with room, a worktree takes 2 lines (#206): its folder, then dim its
		// branch and what goes with it.
		tall := tallRows(room)
		var items itemLines
		for _, r := range p.list.Rows {
			var notes []string
			if p.list.Head != "" && r.Branch == p.list.Head {
				notes = append(notes, tWtDefault.In(c.lang))
			}
			if n := changes[r.Branch.String()]; n > 0 {
				notes = append(notes, tWtChanges.N(c.lang, n, n))
			}
			if tall {
				items.add(cut("   "+oneLine(r.Dir.String()), w), metaLine("     ", w, append([]string{oneLine(r.Branch.String())}, notes...)...))
				continue
			}
			items.add(cut("   "+fit(oneLine(r.Dir.String()), 24)+" "+fit(oneLine(r.Branch.String()), 30)+" "+strings.Join(notes, "  "), w))
		}
		return append(items.view(&p.off, p.cursor, room, w), tail...)
	})
	return c.frame(header, body, tWtKeys.In(c.lang))
}

// spaces is n spaces.
func spaces(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = ' '
	}
	return string(b)
}
