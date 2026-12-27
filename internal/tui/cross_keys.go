package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// The cross-repo view's keys (design.md 8.3, 8.4): the view's own, paging, enter on a row,
// and the keys given to the screen gone into. The drawing is in cross_render.go, the
// filters in cross_filter.go.

// key handles a key of the view.
func (c *CrossModel) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if c.way.line != "" {
		// Nothing while going in; while migrating not even quitting (design.md 8.5).
		if s == "ctrl+c" && !c.way.migrating {
			return tea.Quit
		}
		if s == "ctrl+c" && c.autoRunning() {
			// The stores migrated on opening: this one is finished, the rest are left, and
			// the TUI ends (cross_automig.go).
			return c.autoStop()
		}
		return nil
	}
	if s == "ctrl+c" {
		return tea.Quit
	}
	if c.wk != nil {
		cmd, closed := c.wk.key(s)
		if closed {
			c.wk = nil
		}
		return cmd
	}
	if c.confirm != nil {
		cf := c.confirm
		c.confirm = nil
		if s == "y" || s == "Y" {
			return cf.yes()
		}
		if f := cf.keys[s]; f != nil {
			return f()
		}
		c.setStatus(tCancelled.In(c.lang))
		return nil
	}
	if c.help {
		if _, lines := c.helpFolded(); !c.helpAt.key(s, len(lines), c.room("")) {
			c.help, c.helpAt = false, helpPlace{}
		}
		return nil
	}
	if c.mig != nil {
		return c.migKey(s)
	}
	if c.wtPick != nil {
		return c.wtPickKey(s)
	}
	if c.planAsk != nil {
		return c.planAskKey(s)
	}
	if c.mineAsk != nil {
		return c.mineAskKey(s)
	}
	if c.place != nil {
		return c.placeKey(k)
	}
	if c.places != nil {
		return c.placePickKey(s)
	}
	if c.getAsk != nil {
		return c.getKey(s)
	}
	if c.ghReg != nil && !c.ghReg.away {
		return c.ghKey(k)
	}
	if c.pick != nil {
		return c.pickKey(k)
	}
	if c.filtering {
		return c.filterKey(k)
	}
	// The merge's card is read, and what X was reading is not asked about (dash_merged.go).
	c.status, c.hereNote = "", hereNote{}
	c.after.keyed()
	if c.peekTyping() {
		// The input of e on the preview's agent tab takes the keys till it is closed.
		return c.peekForward(k)
	}
	if c.page == pageDash && c.dash != nil {
		return c.dashKeyMsg(k)
	}
	// The dashboard is shown, or R's management of the repositories (screen 1).
	items, _ := c.layout(max(c.width, 20))
	return c.reposKey(s, items)
}

// pageMove is the row the cursor goes to on a paging key (#107): the row about a screen
// (ctrl+f/ctrl+b) or half of one (ctrl+d/ctrl+u) of lines away, counting the lines that
// are not rows (headings, notes) as render shows them, and stopping at the first and last
// rows.
func (c *CrossModel) pageMove(key string) int {
	items, lines := c.layout(max(c.width, 20))
	if len(items) == 0 {
		return 0
	}
	step := pageStep(c.panelRoom(c.viewKeys()), key)
	sel := -1
	for i, l := range lines {
		if l.item == c.cursor {
			sel = i
			break
		}
	}
	if sel < 0 {
		return c.cursor
	}
	target := max(min(sel+step, len(lines)-1), 0)
	if step > 0 {
		// The last row at or above the target; past the last row, the last row.
		for i := target; i > sel; i-- {
			if lines[i].item >= 0 {
				return lines[i].item
			}
		}
		for i := target + 1; i < len(lines); i++ {
			if lines[i].item >= 0 {
				return lines[i].item
			}
		}
		return c.cursor
	}
	for i := target; i < sel; i++ {
		if lines[i].item >= 0 {
			return lines[i].item
		}
	}
	for i := target - 1; i >= 0; i-- {
		if lines[i].item >= 0 {
			return lines[i].item
		}
	}
	return c.cursor
}

// clamp keeps the cursor on the row it was on; on the row to start at till the user moves
// it, and when no row was chosen (design.md 1.3).
func (c *CrossModel) clamp() {
	items, _ := c.layout(max(c.width, 20))
	switch {
	case (!c.picked || c.selKey == "") && c.page == pageRepos:
		c.cursor = c.startRow(items)
	case !c.picked || c.selKey == "":
		c.cursor = firstRow(items)
	default:
		for i, it := range items {
			if it.key() == c.selKey {
				c.cursor = i
				return
			}
		}
		c.cursor = max(min(c.cursor, len(items)-1), 0)
	}
	if c.cursor < len(items) {
		c.selKey = items[c.cursor].key()
	}
}

// askUnregister asks before taking key out of the registration (its store is not
// touched).
func (c *CrossModel) askUnregister(key string) tea.Cmd {
	n := c.repoLabel(key, "")
	cross, at := c.opt.Cross, c.ticket()
	done := tCrossUnregistered.F(c.lang, n)
	c.confirm = &confirmState{text: tCrossAskUnregister.F(c.lang, n), yes: func() tea.Cmd {
		ctx := c.ctx
		return c.track(func() tea.Msg {
			err := cross.Unregister(ctx, me, key)
			return crossWriteMsg{err: err, Reply: late.Of(at, crossWritten{status: done, gone: key})}
		})
	}}
	return nil
}

// enterItem is enter on a row (design.md 8.3).
func (c *CrossModel) enterItem(it crossItem) tea.Cmd {
	name := c.repoLabel(it.repo, "")
	// A bare repository is gone into by one of its worktrees (design-tui.md 3 章): a
	// change's in the worktree of its branch when there is one, else the one chosen; the
	// store's state is dealt with once the worktree is known. A planned branch has its
	// worktree already; the viewer's pull request asks first (askMine).
	// The repository started in is gone into by its own screen, made where it started
	// (design-inrepo.md 1 章).
	here := c.isHere(it.repo)
	if cr, ok := c.repos[it.repo]; ok && cr.Bare && !here {
		switch it.kind {
		case itemChange:
			return c.toWorktree(it.repo, wtFollow{req: enterReq{change: it.row.ChangeID}, branch: it.row.Head.String()})
		}
	}
	switch it.kind {
	case itemOther:
		// Another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md
		// 3.1): its open change is opened; else it is started once the user says y.
		p := *it.pr
		if id := c.theirsOf(it.repo, p.Number); id != "" {
			return c.enterVia(enterReq{name: it.repo, change: id})
		}
		cr, have := c.repos[it.repo]
		have = have && !here // (its store is the screen's, open already)
		if have && cr.Status == readmodel.CrossOlder && !cr.Bare {
			// Its store is migrated first, as for one's own pull requests and the planned
			// branches (design.md 3.2). A bare repository's is migrated once its worktree
			// is chosen (wtChosen), the pull request started after.
			c.status, c.isErr = tMineOlder.F(c.lang, name), true
			return nil
		}
		label := theirsLabel(p.Number, p.Author, p.Title)
		repo := it.repo
		// The pull request was read of the registration's owner/name: the repository gone
		// into must be recorded as that one.
		expect := ""
		for _, r := range c.reg.Repos {
			if r.RepoKey() == repo {
				expect = r.GitHub
			}
		}
		if expect == "" {
			c.status, c.isErr = tCrossNoGitHub.F(c.lang, name), true
			return nil
		}
		if have && cr.Status == readmodel.CrossMissing && c.opt.Repos != nil {
			// Not here: fetched first, then started with its data made (cross-repo-first
			// design.md 3.2).
			return c.enterMissing(repo, &fetchFollow{pr: p.Number, label: label, expect: expect})
		}
		// A repository with no store has it made once the user says y (cross-repo-first
		// design.md 7 の 5); a bare one's is asked of the worktree chosen (wtChosen).
		c.askTheirs(repo, name, p.Number, label, expect, have && cr.Status == readmodel.CrossNoData && !cr.Bare)
		return nil
	case itemChange:
		return c.enter(enterReq{name: it.repo, change: it.row.ChangeID})
	case itemTheirs:
		// Under review, though GitHub's list does not have it: its change (design.md 3.1).
		return c.enterVia(enterReq{name: it.repo, change: it.th.ChangeID})
	case itemPlanned:
		return c.askPlanned(it)
	case itemMine:
		return c.askMine(it)
	}
	return nil
}

var tTheirsAsk = i18n.New(
	"%s のレビューを始めます。head を取ってきます (チェックアウトしません)  y 始める  esc やめる",
	"start reviewing %s. The head is fetched (not checked out)  y start  esc cancel")

var tTheirsFresh = i18n.New(
	"%s のレビューを始めます。%s に yugao のデータを作ります (.git/yugao)。head を取ってきます (チェックアウトしません)  y 始める  esc やめる",
	"start reviewing %s. yugao's data is made in %s (.git/yugao), and the head fetched (not checked out)  y start  esc cancel")

// askTheirs asks before starting the review of another person's pull request number of
// the registered repository key (label: how it is named; expect: the registration's
// owner/name it was read of). fresh: the repository had no store as last read, and it is
// made once the user says y (cross-repo-first design.md 7 の 5); when the store is there
// by then, nothing is made and the start is refused (CrossOptions.Create).
func (c *CrossModel) askTheirs(key, name string, number int, label, expect string, fresh bool) {
	fresh = fresh && c.opt.Create != nil
	text := tTheirsAsk.F(c.lang, label)
	if fresh {
		text = tTheirsFresh.F(c.lang, label, name)
	}
	c.confirm = &confirmState{text: text, yes: func() tea.Cmd {
		return c.enterVia(enterReq{name: key, pr: number, label: label, expect: expect, fresh: fresh})
	}}
}

// theirsOf is the open change of pull request number of the registered repository key,
// as its store was last read ("" when none).
func (c *CrossModel) theirsOf(key string, number int) string {
	if r, ok := c.repos[key]; ok {
		return r.Theirs[number]
	}
	return ""
}

// migPeek reads the store again (only to read) before the migration's confirmation
// (design.md 8.5).
func (c *CrossModel) migPeek(key string) tea.Cmd {
	if c.peeking[key] {
		c.setStatus(tCrossReading.F(c.lang, c.repoLabel(key, "")))
		return nil
	}
	c.peeking[key] = true
	spot, at, ctx, cross := c.spot(), c.ticket(), c.bg, c.opt.Cross
	return func() tea.Msg { return migPeekMsg{at: spot, name: key, Reply: late.Of(at, cross.Peek(ctx, key))} }
}

// innerKey gives a key to the screen gone into; esc on its list (with no filter) goes
// back to the view, once nothing is being sent and its syncs ended (design.md 8.4). Gone
// into from screen 2's row, esc and q on the overview go back too, without the list
// (cross-repo-first design.md 4 章).
func (c *CrossModel) innerKey(k tea.KeyPressMsg) tea.Cmd {
	in := c.inner
	s := k.String()
	if c.into.leaving {
		if s == "ctrl+c" || s == "q" {
			return tea.Quit
		}
		return nil
	}
	if in.typingOn() {
		return c.forward(k) // (a q typed on after a moved key goes nowhere: moved_keys.go)
	}
	if in.mo.typing() || s == "esc" && in.searching() {
		return c.forward(k) // (the line typed after : or / takes it, or the diff's search ends)
	}
	if (s == "esc" && in.atTop()) || ((s == "esc" || s == "q") && in.opt.BackFromOverview && in.atOverview()) {
		return c.backOut()
	}
	if v, ok := in.top().(*sendView); ok && v.home && !v.busy && !v.grabbing() && (s == "esc" || s == "q") && !in.stopped(stopsScreen) && !in.sendingNow() {
		// What to send, opened from a row of the dashboard: esc is back on the row, but while
		// it is being sent, which goes on behind the change's own screen.
		cmd := v.close(in)
		return tea.Batch(cmd, c.backOut())
	}
	if in.atTop() {
		// The list is on show (the start failed or was declined) and is used: an overview
		// opened from it goes back to it, as from any list (design.md 4 章).
		in.opt.BackFromOverview = false
	}
	cmd := c.forward(k)
	if in.waitsAsked {
		in.waitsAsked = false
		if c.inner == in {
			return tea.Batch(cmd, c.toWaits())
		}
	}
	return cmd
}

// backOut goes back from the screen gone into to the view, once nothing is being sent and
// its syncs ended (esc, and H with no place before: nav.go's navOutMsg).
func (c *CrossModel) backOut() tea.Cmd {
	in := c.inner
	if in == nil || c.into.leaving {
		return nil
	}
	if in == c.here {
		// Its screen goes on behind screen 2: nothing is closed, nothing waited for
		// (design-inrepo.md 2 章).
		return c.leave()
	}
	if in.sendingNow() {
		in.setStatus(tCrossLeaveSending.In(c.lang))
		return nil
	}
	if in.syncingNow() || in.inflight > 0 {
		c.into.leaving = true
		in.stay++ // left: a review being started is not opened, only told on the view
		in.setStatus(tCrossLeaveWait.In(c.lang))
		return nil
	}
	return c.leave()
}

// firstRow is the row home goes to on R's screen 1: the first.
func firstRow([]crossItem) int { return 0 }

// lastRow is the row G and end go to: the last.
func lastRow(items []crossItem) int { return len(items) - 1 }
