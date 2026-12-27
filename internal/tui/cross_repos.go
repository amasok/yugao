package tui

import (
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Screen 1 of the cross-repo view, the screen to choose a repository
// (openspec/changes/archive/2026-12-15-cross-repo-first design.md 2 章): a row a registered repository, with
// its counts (readmodel.SummarizeRepos), in the order of what there is to do. The rows are
// sorted again only on opening, on coming back from a repository's page, on ctrl+r and
// once g's reading ended: the readings every 2 seconds change the counts only, so the rows
// do not move under j/k. The texts are in cross_repos_text.go.

// crossPage is which of the view's screens is shown.
type crossPage int

const (
	pageRepos crossPage = iota // screen 1: R's management of the repositories
	pageDash                   // the dashboard, the first screen (dash.go)
)

// pageState is what a page keeps of its own while another is shown: the cursor, the
// scrolling and the filter.
type pageState struct {
	cursor int
	selKey string
	off    int
	picked bool
	filter string
}

// foldedShown is how many rows of the repositories with nothing to do stay out when they
// are folded, and foldAbove is how many there must be to fold them (design.md 2.1).
const (
	foldedShown = 3
	foldAbove   = 5
)

// toPage shows page p, keeping the page left's state and giving back p's.
func (c *CrossModel) toPage(p crossPage) {
	c.pages[c.page] = pageState{cursor: c.cursor, selKey: c.selKey, off: c.off, picked: c.picked, filter: c.filter}
	st := c.pages[p]
	c.page = p
	c.cursor, c.selKey, c.off, c.picked = st.cursor, st.selKey, st.off, st.picked
	c.filter, c.filtering = st.filter, false
	if p == pageRepos {
		// Coming back sorts the rows; what is still being read sorts them once more when
		// it ends.
		c.sortRepos()
		c.sortPending = !c.settled()
	}
	c.clamp()
}

// summaryRepos are the registered repositories as last read, in the registration's order;
// one not read yet has no Status (RepoLoading).
func (c *CrossModel) summaryRepos() []readmodel.CrossRepo {
	out := make([]readmodel.CrossRepo, 0, len(c.reg.Repos))
	for _, r := range c.reg.Repos {
		rk := r.RepoKey()
		cr, ok := c.repos[rk]
		if !ok {
			cr = readmodel.CrossRepo{}
		}
		cr.Key, cr.Name, cr.GitHub = rk, r.Name, r.GitHub
		out = append(out, cr)
	}
	return out
}

// summaries are the counts of every registered repository, in the order of what there is
// to do.
func (c *CrossModel) summaries() []readmodel.RepoSummary {
	mine, _, planned := c.mineRows()
	if !c.reg.HasPlanned() || c.reg.Refused != "" {
		planned = nil
	}
	return readmodel.SummarizeRepos(c.summaryRepos(), c.others, mine, planned)
}

// settled reports whether nothing the order of the rows waits for is being read: the
// stores, GitHub, the sync and the planned branches.
func (c *CrossModel) settled() bool {
	if !c.reg.ok || c.regBusy > 0 || len(c.queue) > 0 || len(c.peeking) > 0 || c.othBusy || c.syncBusy || c.planBusy {
		return false
	}
	for _, r := range c.reg.Repos {
		if _, ok := c.repos[r.RepoKey()]; !ok {
			return false
		}
	}
	return true
}

// sortRepos puts the rows of screen 1 in the order of what there is to do.
func (c *CrossModel) sortRepos() {
	s := c.summaries()
	c.repoOrder = make([]string, 0, len(s))
	for _, x := range s {
		c.repoOrder = append(c.repoOrder, x.Key)
	}
}

// afterUpdate sorts the rows of screen 1 again once what their order waits for was read
// (on opening, coming back, ctrl+r, g): once, when all of it ended, so that the rows do not
// move under j/k meanwhile. Only on opening, till the cursor is moved, they are sorted as
// the stores come in too (sortLive).
func (c *CrossModel) afterUpdate() {
	// The dashboard is sorted as the stores come in (live) only till all of them were
	// read: then once more, and the 2-second readings no longer move its rows.
	if d := c.dash; d != nil && d.live && c.page == pageDash && c.settled() {
		c.dashSort(d.sec)
		d.live = false
	}
	if !c.sortPending || c.page != pageRepos || c.inner != nil {
		return
	}
	switch {
	case c.settled():
		c.sortPending, c.sortLive = false, false
	case !c.sortLive || c.picked:
		return
	}
	c.sortRepos()
	c.clamp()
}

// orderedSummaries are the summaries in the rows' order: a repository registered since the
// last sorting comes last.
func (c *CrossModel) orderedSummaries() []readmodel.RepoSummary {
	s := c.summaries()
	by := make(map[string]readmodel.RepoSummary, len(s))
	for _, x := range s {
		by[x.Key] = x
	}
	out := make([]readmodel.RepoSummary, 0, len(s))
	seen := map[string]bool{}
	for _, k := range c.repoOrder {
		if x, ok := by[k]; ok && !seen[k] {
			out = append(out, x)
			seen[k] = true
		}
	}
	for _, x := range s {
		if !seen[x.Key] {
			out = append(out, x)
		}
	}
	return out
}

// repoMatch reports whether screen 1's filter (lower case) is in the repository's names.
func (c *CrossModel) repoMatch(f, key string) bool {
	if f == "" {
		return true
	}
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key {
			return match(f, c.repoLabel(key, ""), termsafe.Visible(r.Name), termsafe.Visible(r.GitHub))
		}
	}
	return false
}

// githubOf is the registration's owner/name of key, as shown.
func (c *CrossModel) githubOf(key string) string {
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key {
			return oneLine(termsafe.Visible(r.GitHub))
		}
	}
	return ""
}

// repoRows adds the rows of screen 1: the repositories that pass the filter, those with
// nothing to do folded beyond foldAbove (the cursor's always shown; the filter looks at
// the folded too).
//
// On a screen with room for them, a row takes 2 lines (#206): the name and its own part,
// then dim, under the name, owner/name and the part read from GitHub (more adds it).
func (c *CrossModel) repoRows(w int, add func(string, *crossItem), more func(string)) {
	f := strings.ToLower(c.filter)
	var shown []readmodel.RepoSummary
	for _, s := range c.orderedSummaries() {
		if c.repoMatch(f, s.Key) {
			shown = append(shown, s)
		}
	}
	if len(shown) == 0 {
		add(tReposNone.In(c.lang), nil)
		return
	}
	cursorRepo := ""
	if k, ok := strings.CutPrefix(c.selKey, "R\x00"); ok {
		cursorRepo = k
	}
	idle := 0
	for _, s := range shown {
		if s.Attention == readmodel.AttentionNothing {
			idle++
		}
	}
	fold := f == "" && !c.reposOpen && idle > foldAbove
	labels := c.repoLabels()
	nw := c.nameWidth(labels, w)
	var rows []readmodel.RepoSummary
	seenIdle, hidden := 0, 0
	for _, s := range shown {
		if fold && s.Attention == readmodel.AttentionNothing {
			seenIdle++
			// (a store left by the migration on opening stays on show: its row says why)
			if seenIdle > foldedShown && s.Key != cursorRepo && c.autoWhyOf(s.Key) == "" {
				hidden++
				continue
			}
		}
		rows = append(rows, s)
	}
	folded := func() {
		if hidden > 0 {
			add("  "+stDim.Render(tRowFolded.N(c.lang, hidden, hidden)), &crossItem{kind: itemFold})
		}
	}
	if tallRows(c.panelRoom(c.viewKeys())) {
		for _, s := range rows {
			add(cut("  "+fit(labelOf(labels, s.Key, s.Name), nw)+"  "+c.ownWords(s), w), &crossItem{kind: itemRepo, repo: s.Key})
			var meta []string
			if gh := c.githubOf(s.Key); gh != "" {
				meta = append(meta, gh)
			}
			if g := c.ghWords(s); g != "" {
				meta = append(meta, g)
			}
			if why := c.autoWhyOf(s.Key); why != "" {
				// Why the migration on opening left its store (cross_automig.go).
				meta = append(meta, why)
			}
			more(stDim.Render(cut("    "+strings.Join(meta, " "+gl().Dot+" "), w)))
		}
		folded()
		return
	}
	showGH := w > 80
	gw := 0
	if showGH {
		for _, s := range shown {
			gw = max(gw, cellWidth(c.githubOf(s.Key)))
		}
		gw = min(gw, max(w/4, 12))
	}
	ow := 0
	for _, s := range shown {
		ow = max(ow, cellWidth(c.ownWords(s)))
	}
	// The own part may take what the counts of GitHub (about 24 wide) leave.
	ow = min(ow, max(w-2-nw-1-gw-1-2-24, 16))
	for _, s := range rows {
		line := "  " + fit(labelOf(labels, s.Key, s.Name), nw) + " "
		if showGH {
			line += fit(c.githubOf(s.Key), gw) + " "
		}
		if why := c.autoWhyOf(s.Key); why != "" {
			// One line a row: why the migration on opening left its store takes the place
			// of the state's words and of GitHub's counts (store-auto-migrate design.md 4 章).
			line += tAutoRowShort.F(c.lang, why)
		} else {
			line += fit(c.ownWords(s), ow) + "  " + c.ghWords(s)
		}
		add(cut(line, w), &crossItem{kind: itemRepo, repo: s.Key})
	}
	folded()
}

// ownWords is the row's own part: the marks of one's own changes, or the repository's
// state (design.md 2.1).
func (c *CrossModel) ownWords(s readmodel.RepoSummary) string {
	var parts []string
	l := c.lang
	cr, read := c.repos[s.Key]
	if bare := c.bareMark(cr); read && bare != "" {
		parts = append(parts, bare)
	}
	switch {
	case !read || s.State == readmodel.RepoLoading:
		parts = append(parts, stDim.Render(tRowLoading.In(l)))
	case s.State == readmodel.CrossMissing:
		parts = append(parts, tCrossMissing.In(l))
	case s.State != readmodel.CrossOK:
		parts = append(parts, oneLine(cr.Reason.String()))
	}
	for _, x := range []struct {
		n int
		t func() string
	}{
		{s.Failed, func() string { return tRowFailed.F(l, countWord(s.Failed)) }},
		{s.Held, func() string { return tRowHeld.F(l, countWord(s.Held)) }},
		{s.Sending, func() string { return tRowSending.F(l, countWord(s.Sending)) }},
		{s.User + s.TheirsUser, func() string { return tRowUser.F(l, countWord(s.User+s.TheirsUser)) }},
		{s.Awaiting, func() string { return tRowAwaiting.F(l, countWord(s.Awaiting)) }},
		{s.Agent, func() string { return tRowAgent.F(l, countWord(s.Agent)) }},
		{s.PRClosed, func() string { return tRowPRClosed.F(l, countWord(s.PRClosed)) }},
	} {
		if x.n > 0 {
			parts = append(parts, x.t())
		}
	}
	if read && s.State == readmodel.CrossOK && len(cr.Rows) == 0 && cr.More == 0 {
		parts = append(parts, stDim.Render(tRowNoChange.In(l)))
	}
	return strings.Join(parts, "  ")
}

// ghWords is the row's part read from GitHub and the planned worktrees: nothing of GitHub
// before it was read and while it cannot be (the reason is on the heading), 依頼 ? when
// this repository's asks are not known (design.md 2.1).
func (c *CrossModel) ghWords(s readmodel.RepoSummary) string {
	var parts []string
	l := c.lang
	unread := c.others == nil || c.othErr != ""
	switch {
	case unread:
	case s.Asks == nil:
		parts = append(parts, tRowAsksUnk.In(l))
	case *s.Asks > 0 && s.AsksYou != nil && *s.AsksYou > 0:
		parts = append(parts, tRowAsksYou.F(l, countWord(*s.Asks), countWord(*s.AsksYou)))
	case *s.Asks > 0:
		parts = append(parts, tRowAsks.F(l, countWord(*s.Asks)))
	}
	if s.Answered > 0 {
		parts = append(parts, tRowAnswered.F(l, countWord(s.Answered)))
	}
	if s.NewPush > 0 {
		parts = append(parts, tRowNewPush.F(l, countWord(s.NewPush)))
	}
	if !unread && s.Mine != nil && *s.Mine > 0 {
		parts = append(parts, tRowMine.F(l, countWord(*s.Mine)))
	}
	if s.Planned != nil && *s.Planned > 0 {
		parts = append(parts, tRowPlanned.F(l, countWord(*s.Planned)))
	}
	return strings.Join(parts, "  ")
}

// reposHeader is screen 1's heading: the count of the registration, and on the right the
// sums of every repository, or why GitHub could not be read (design.md 2.1).
func (c *CrossModel) reposHeader(w int) string {
	n := len(c.reg.Repos)
	title := tReposTitle.N(c.lang, n, n)
	if done, total := c.syncProgress(); c.syncBusy {
		title += tReposSyncing.F(c.lang, done, total)
	}
	you, asks, ans := 0, 0, 0
	for _, s := range c.summaries() {
		you = addCount(you, s.User+s.TheirsUser)
		ans = addCount(ans, s.Answered)
		if s.Asks != nil && c.othErr == "" {
			asks = addCount(asks, *s.Asks)
		}
	}
	var parts []string
	if you > 0 {
		parts = append(parts, tReposSumYou.F(c.lang, countWord(you)))
	}
	if asks > 0 {
		parts = append(parts, tReposSumAsks.F(c.lang, countWord(asks)))
	}
	if ans > 0 {
		parts = append(parts, tReposSumAns.F(c.lang, countWord(ans)))
	}
	switch {
	case c.othErr != "":
		// GitHub could not be read (even after an earlier reading worked): why, and no
		// count of it.
		parts = append(parts, tReposGHErr.F(c.lang, c.othErr))
	case c.others == nil && c.othBusy:
		parts = append(parts, tReposGHBusy.In(c.lang))
	case c.others == nil:
		parts = append(parts, tReposGHUnread.In(c.lang))
	}
	right := strings.Join(parts, tSep.In(c.lang))
	if rw := cellWidth(right); w-1-rw-1 >= 24 && cellWidth(title)+rw+1 > w-1 {
		title = cut(title, w-1-rw-1)
	}
	return spread(title, cut(right, max(w-1-cellWidth(title)-1, 0)), w-1)
}

// addCount is a+b within readmodel.MaxCount+1 (shown as 9999+).
func addCount(a, b int) int { return min(a+max(b, 0), readmodel.MaxCount+1) }

// startRow is the first row of screen 1 the cursor is on: the first of the launched
// folder's GitHub owner when it is under ghq's github.com/<owner>, else the first
// (design.md 2.1).
func (c *CrossModel) startRow(items []crossItem) int {
	if owner := folderOwner(c.opt.Folder); owner != "" {
		for i, it := range items {
			if it.kind != itemRepo {
				continue
			}
			if o, _, ok := strings.Cut(c.githubOf(it.repo), "/"); ok && strings.EqualFold(o, owner) {
				return i
			}
		}
	}
	return firstRow(items)
}

// folderOwner is <owner> of a folder …/github.com/<owner>[/…] ("" otherwise).
func folderOwner(folder string) string {
	parts := strings.Split(filepath.ToSlash(folder), "/")
	i := slices.Index(parts, "github.com")
	if i < 0 || i+1 >= len(parts) {
		return ""
	}
	return parts[i+1]
}

// enterRepo goes into the registered repository key from its row of the repositories'
// management: a bare one by one of its worktrees, the one started in by its own screen,
// another as its store was last read (enterState: opened, made, fetched or migrated once
// the user says yes).
func (c *CrossModel) enterRepo(key string) tea.Cmd {
	if c.isHere(key) {
		return c.enter(enterReq{name: key})
	}
	cr, ok := c.repos[key]
	if !ok {
		return c.enterState(key, nil)
	}
	if cr.Bare {
		return c.toWorktree(key, wtFollow{})
	}
	return c.enterState(key, &cr)
}

// reposKey is a key of screen 1, now R's management of the repositories (design.md 2.1;
// tui-redesign design.md 8 の 2 A), with nothing on top of it.
func (c *CrossModel) reposKey(s string, items []crossItem) tea.Cmd {
	var it *crossItem
	if c.cursor >= 0 && c.cursor < len(items) {
		it = &items[c.cursor]
	}
	rowRepo := ""
	if it != nil && it.kind == itemRepo {
		rowRepo = it.repo
	}
	// The keys that show another page: the page's own cursor is given back.
	switch {
	case s == "esc" && c.filter == "", s == "d", s == "R":
		// Back to the dashboard, the first screen (tui-redesign stage 7b).
		c.toPage(pageDash)
		return nil
	case s == "!":
		// What waits for the user; esc there comes back here (cross_waits.go).
		c.showWaits(&waitsFrom{page: c.page, sec: c.dash.sec})
		return nil
	case s == "enter" && rowRepo != "":
		// Into the repository, its state confirmed first (screen 2's state row's way).
		return c.enterRepo(rowRepo)
	}
	switch s {
	case "j", "down", "k", "up", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "home", "G", "end":
		c.picked = true
	}
	defer func() {
		items, _ := c.layout(max(c.width, 20))
		c.cursor = max(min(c.cursor, len(items)-1), 0)
		if c.cursor < len(items) {
			c.selKey = items[c.cursor].key()
		}
	}()
	switch s {
	case "q":
		return tea.Quit
	case "?":
		c.help, c.helpAt = true, helpPlace{}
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
	case "esc":
		if c.filter != "" {
			c.filter = ""
			c.refilter()
		}
	case "ctrl+r":
		c.setStatus(tReposRereading.In(c.lang))
		c.sortPending = true
		return c.loadReg()
	case "g":
		c.sortPending = true
		return tea.Batch(c.readOthers(true), c.syncOwn(true))
	case "W":
		w, cmd, why := openWebKeys(c.ctx, c.lang, c.opt.WebKeys, c.opt.Now)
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
		if rowRepo == "" {
			return nil
		}
		if c.reg.Refused != "" {
			c.status, c.isErr = c.reg.Refused, true
			return nil
		}
		return c.askUnregister(rowRepo)
	case "p":
		return c.askRepoPlace(rowRepo)
	case "P":
		return c.askPlace()
	case "enter":
		if it != nil && it.kind == itemFold {
			// The folded rows show; the cursor stays where the fold line was.
			c.reposOpen = true
			c.picked = true
		}
	}
	return nil
}
