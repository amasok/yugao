package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The cross-repo view's keys (design.md 8.3, 8.4): the view's own, paging, enter on a row,
// and the keys given to the screen gone into. The drawing is in cross_render.go, the
// filters in cross_filter.go.

// key handles a key of the view.
func (c *CrossModel) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if c.opening != "" {
		// Nothing while going in; while migrating not even quitting (design.md 8.5).
		if s == "ctrl+c" && !c.migrating {
			return tea.Quit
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
		c.setStatus("やめました")
		return nil
	}
	if c.help {
		c.help = false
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
	c.status, c.hereNote = "", ""
	if c.peekTyping() {
		// The input of e on the preview's agent tab takes the keys till it is closed.
		return c.peekForward(k)
	}
	if c.page == pageDash && c.dash != nil {
		return c.dashKeyMsg(k)
	}
	items, _ := c.layout(max(c.width, 20))
	if c.page == pageRepos {
		return c.reposKey(s, items)
	}
	if c.page == pageRepo {
		if cmd, ok := c.repoPageKey(s); ok {
			return cmd
		}
	}
	onHeading := c.cursor >= 0 && c.cursor < len(items) && items[c.cursor].kind == itemSection
	switch {
	case s == "esc" && !c.crossFilter().Active():
		// The summary with no filter: back to screen 1 (design.md 6 章).
		c.toPage(pageRepos, "")
		return nil
	case s == "z", s == "Z", s == "enter" && onHeading:
		// The sections fold and the rows move: fold puts the cursor (design.md 1.3).
		c.picked = true
		c.fold(items, s == "Z")
		return nil
	case s == "x" && onHeading:
		c.setStatus(tXOnHeading.In(c.lang))
		return nil
	case s == "r", s == "u":
		// The rows change: refilter puts the cursor (design.md 1.3).
		c.filterBy(items, s == "r")
		return nil
	case s == "esc":
		// Every filter goes; the folded sections stay (design.md 2.1).
		if c.crossFilter().Active() {
			c.filter, c.fRepo, c.fAuthor = "", "", ""
			c.refilter()
		}
		return nil
	}
	switch s {
	case "j", "down", "k", "up", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "home", "G", "end":
		c.picked, c.backPath = true, nil
	}
	defer func() {
		c.cursor = max(min(c.cursor, len(items)-1), 0)
		if c.cursor < len(items) {
			c.selKey = items[c.cursor].key()
		}
	}()
	switch s {
	case "q":
		return tea.Quit
	case "?":
		c.help = true
	case "j", "down":
		c.cursor = min(c.cursor+1, len(items)-1)
	case "k", "up":
		c.cursor = max(c.cursor-1, 0)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u":
		c.cursor = c.pageMove(s)
	case "home":
		c.cursor = firstRow(items)
	case "G", "end":
		c.cursor = lastRow(items)
	case "/":
		c.filtering = true
	case "ctrl+r":
		c.setStatus("読み直しています")
		return tea.Batch(c.loadReg())
	case "g":
		return tea.Batch(c.readOthers(true), c.syncOwn(true))
	case "W":
		w, cmd, why := openWebKeys(c.ctx, c.opt.WebKeys, c.opt.Now)
		if w == nil {
			c.status, c.isErr = why, true
			return nil
		}
		c.wk = w
		return cmd
	case "a":
		if c.reg.Refused != "" {
			c.status, c.isErr = c.reg.Refused, true
			return nil
		}
		return c.openRegister()
	case "x":
		if c.cursor >= len(items) {
			return nil
		}
		if c.reg.Refused != "" {
			c.status, c.isErr = c.reg.Refused, true
			return nil
		}
		return c.askUnregister(items[c.cursor].repo)
	case "p":
		key := ""
		if c.cursor < len(items) {
			key = items[c.cursor].repo
		}
		return c.askRepoPlace(key)
	case "P":
		return c.askPlace()
	case "enter":
		if c.cursor >= len(items) {
			return nil
		}
		return c.enterItem(items[c.cursor])
	}
	return nil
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
	step := pageStep(c.room(c.viewKeys()), key)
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

// clamp keeps the cursor on the row it was on; on the first row that is not a heading till
// the user moves it, and when no row was chosen (design.md 1.3).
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
		if i, ok := sectionStart(items, c.backPath); ok {
			c.cursor = i
		} else {
			c.cursor = max(min(c.cursor, len(items)-1), 0)
		}
	}
	if c.cursor < len(items) {
		c.selKey = items[c.cursor].key()
	}
}

// sectionStart is the first row of the innermost of path's sections that has one on show
// (its heading when it is folded); false when none of them is shown.
func sectionStart(items []crossItem, path []string) (int, bool) {
	for d := len(path) - 1; d >= 0; d-- {
		id := path[d]
		head := -1
		for i, it := range items {
			if it.kind == itemSection {
				if it.sec == id && head < 0 {
					head = i
				}
				continue
			}
			if slices.Contains(it.path, id) {
				return i, true
			}
		}
		if head >= 0 {
			return head, true
		}
	}
	return 0, false
}

// pathOf is the sections of the row named key on show (nil: no such row).
func (c *CrossModel) pathOf(key string) []string {
	items, _ := c.layout(max(c.width, 20))
	for _, it := range items {
		if it.key() == key {
			return slices.Clone(it.path)
		}
	}
	return nil
}

// askUnregister asks before taking key out of the registration (its store is not
// touched).
func (c *CrossModel) askUnregister(key string) tea.Cmd {
	n := c.repoLabel(key, "")
	cross, gen := c.opt.Cross, c.gen
	c.confirm = &confirmState{text: n + " の登録を外しますか (データは消えません) y/n", yes: func() tea.Cmd {
		ctx := c.ctx
		return func() tea.Msg {
			err := cross.Unregister(ctx, me, key)
			return crossWriteMsg{gen: gen, status: n + " の登録を外しました", err: err, gone: key}
		}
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
		case itemStatus, itemMore, itemAll:
			return c.toWorktree(it.repo, wtFollow{})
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
			c.status, c.isErr = name+" の GitHub のリポジトリが分かりません", true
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
	case itemMore, itemAll:
		return c.enter(enterReq{name: it.repo})
	case itemTheirs:
		// Under review, though GitHub's list does not have it: its change (design.md 3.1).
		return c.enterVia(enterReq{name: it.repo, change: it.th.ChangeID})
	case itemPlanned:
		return c.askPlanned(it)
	case itemMine:
		return c.askMine(it)
	}
	// The summary's row of a repository's state, and screen 2's state row (design.md 3.2).
	if here {
		return c.enter(enterReq{name: it.repo})
	}
	return c.enterState(it.repo, it.cr)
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

// theirsAwaiting is how many threads of the viewer's someone answered on pull request
// number of the registered repository key, as its store was last read.
func (c *CrossModel) theirsAwaiting(key string, number int) int {
	if r, ok := c.repos[key]; ok {
		return r.TheirsAwaiting[number]
	}
	return 0
}

// migPeek reads the store again (only to read) before the migration's confirmation
// (design.md 8.5).
func (c *CrossModel) migPeek(key string) tea.Cmd {
	if c.peeking[key] {
		c.setStatus(c.repoLabel(key, "") + " を読んでいます")
		return nil
	}
	c.peeking[key] = true
	gen, ctx, cross := c.gen, c.bg, c.opt.Cross
	return func() tea.Msg { return migPeekMsg{gen: gen, name: key, repo: cross.Peek(ctx, key)} }
}

// innerKey gives a key to the screen gone into; esc on its list (with no filter) goes
// back to the view, once nothing is being sent and its syncs ended (design.md 8.4). Gone
// into from screen 2's row, esc and q on the overview go back too, without the list
// (cross-repo-first design.md 4 章).
func (c *CrossModel) innerKey(k tea.KeyPressMsg) tea.Cmd {
	in := c.inner
	s := k.String()
	if c.leaving {
		if s == "ctrl+c" || s == "q" {
			return tea.Quit
		}
		return nil
	}
	if (s == "esc" && in.atTop()) || ((s == "esc" || s == "q") && in.opt.BackFromOverview && in.atOverview()) {
		if in == c.here {
			// Its screen goes on behind screen 2: nothing is closed, nothing waited for
			// (design-inrepo.md 2 章).
			return c.leave()
		}
		if in.sendingNow() {
			in.setStatus("送っています。終わってから戻れます")
			return nil
		}
		if in.syncingNow() || in.inflight > 0 {
			c.leaving = true
			in.setStatus("取り込み・書き込みが終わるのを待っています")
			return nil
		}
		return c.leave()
	}
	if in.atTop() {
		// The list is on show (the start failed or was declined) and is used: an overview
		// opened from it goes back to it, as from any list (design.md 4 章).
		in.opt.BackFromOverview = false
	}
	return c.forward(k)
}
