package tui

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's rows and drawing (design.md 8.1): the rows, their lines, the
// repositories' names, the header and the frame. The keys are in cross_keys.go, the
// filters in cross_filter.go.

// What a row of the view is.
type itemKind int

const (
	itemChange  itemKind = iota // a change of a repository
	itemOther                   // another person's pull request
	itemPlanned                 // a planned branch (a worktree with no change yet)
	itemMine                    // one of the viewer's pull requests yugao has no change of (cross_mine.go)
	itemRepo                    // a repository of R, the repositories (cross_repos.go)
	itemFold                    // R's line of the repositories with nothing to do, folded
	itemTheirs                  // another person's pull request under review that GitHub's list does not have
)

// crossItem is a row the cursor can be on.
type crossItem struct {
	kind itemKind
	repo string // the registered name ("" for a heading)
	row  *readmodel.CrossRow
	pr   *readmodel.OtherPR
	th   *readmodel.TheirsRow // itemTheirs
	plan *readmodel.PlannedRow
	mine *readmodel.MinePR
}

// key names the row, to keep the cursor on it when the rows are read again.
func (it crossItem) key() string {
	switch it.kind {
	case itemChange:
		return "c\x00" + it.repo + "\x00" + it.row.ChangeID
	case itemOther:
		return fmt.Sprintf("o\x00%s\x00%d", it.repo, it.pr.Number)
	case itemPlanned:
		return "p\x00" + it.repo + "\x00" + it.plan.OpenDir().String()
	case itemMine:
		return fmt.Sprintf("n\x00%s\x00%d", it.repo, it.mine.Number)
	case itemRepo:
		return "R\x00" + it.repo
	case itemFold:
		return "F"
	case itemTheirs:
		return fmt.Sprintf("t\x00%s\x00%d", it.repo, it.th.Number)
	}
	return "s\x00" + it.repo
}

// crossLine is a line of the view's body: item is the row it shows (-1: none).
type crossLine struct {
	text string
	item int
}

func baseName(p string) string { return filepath.Base(p) }

// folderName is the folder's last element, made safe.
func (c *CrossModel) folderName() string { return termsafe.Visible(baseName(c.opt.Folder)) }

// layout is the view's rows and the lines of its body.
func (c *CrossModel) layout(w int) ([]crossItem, []crossLine) {
	var items []crossItem
	var lines []crossLine
	add := func(text string, it *crossItem) {
		if it == nil {
			lines = append(lines, crossLine{text: text, item: -1})
			return
		}
		items = append(items, *it)
		lines = append(lines, crossLine{text: text, item: len(items) - 1})
	}
	// more is a line more of the last row (its second line, #206).
	more := func(text string) {
		lines = append(lines, crossLine{text: text, item: len(items) - 1})
	}
	if c.filtering {
		add(" / "+c.filter+caretBar(), nil)
	}
	if l := c.filterLine(); l != "" {
		add(l, nil)
	}
	if c.opt.Upper != "" {
		add(stDim.Render(tCrossUpper.F(c.lang, oneLine(termsafe.Path(c.opt.Upper)))), nil)
	}
	if c.reg.Refused != "" {
		add(stWarn.Render(" "+oneLine(termsafe.Visible(termsafe.String(c.reg.Refused)))), nil)
	}
	if c.reg.err != "" {
		add(stErr.Render(tCrossRegErr.F(c.lang, oneLine(termsafe.Visible(termsafe.String(c.reg.err))))), nil)
	}
	if c.reg.ok && c.reg.FromFolders {
		if c.reg.Unmovable.Unusable != "" {
			add(stWarn.Render(" "+tRegFoldersUnusable.F(c.lang, oneLine(termsafe.Visible(termsafe.String(c.reg.Unmovable.Unusable))))), nil)
		} else if len(c.reg.Repos) > 0 {
			add(stDim.Render(" "+tRegFromFolders.N(c.lang, len(c.reg.Repos), len(c.reg.Repos))), nil)
		}
		if n := c.reg.Unmovable.Count(); n > 0 {
			add(stWarn.Render(" "+tRegFoldersUnmovable.N(c.lang, n, n)), nil)
		}
	}
	if c.reg.Skipped > 0 {
		file := "repos.toml"
		if c.reg.FromFolders {
			file = "folders.toml"
		}
		add(stWarn.Render(" "+tRegSkipped.N(c.lang, c.reg.Skipped, c.reg.Skipped, file)), nil)
	}
	if !c.reg.ok && c.reg.err == "" {
		add(tListLoading.In(c.lang), nil)
		return items, lines
	}
	if len(c.reg.Repos) == 0 && c.reg.Refused == "" {
		add(tRegEmpty1.In(c.lang), nil)
		add(tRegEmpty2.In(c.lang), nil)
		add(tRegEmpty3.F(c.lang, termsafe.Path(c.opt.ConfigFile)), nil)
		return items, lines
	}

	c.repoRows(w, add, more)
	return items, lines
}

// sameRegistered reports whether a and b are the same registered repository, field by
// field.
func sameRegistered(a, b app.RegisteredRepo) bool { return reflect.DeepEqual(a, b) }

// repoLabels returns the cached display name per registration key, recomputing when
// c.reg.Repos changes.
func (c *CrossModel) repoLabels() map[string]string {
	if c.reg.labels != nil && slices.EqualFunc(c.reg.labelsFor, c.reg.Repos, sameRegistered) {
		return c.reg.labels
	}
	c.reg.labels = c.computeRepoLabels()
	c.reg.labelsFor = slices.Clone(c.reg.Repos)
	return c.reg.labels
}

// computeRepoLabels computes the display name per registration key, disambiguating
// colliding names with owner/name and colliding github/path entries with a shortened path
// (design.md 2.2).
func (c *CrossModel) computeRepoLabels() map[string]string {
	out := make(map[string]string, len(c.reg.Repos))
	nameCount := map[string]int{}
	ghCount := map[string]int{}
	baseOf := func(r app.RegisteredRepo) string {
		if r.Name != "" {
			return r.Name
		}
		if _, name, ok := strings.Cut(r.GitHub, "/"); ok && name != "" {
			return name
		}
		if r.Path != "" {
			return filepath.Base(r.Path)
		}
		return r.RepoKey()
	}
	for _, r := range c.reg.Repos {
		nameCount[strings.ToLower(baseOf(r))]++
		if r.GitHub != "" {
			ghCount[strings.ToLower(r.GitHub)]++
		}
	}
	for _, r := range c.reg.Repos {
		rk := r.RepoKey()
		base := oneLine(termsafe.Visible(baseOf(r)))
		gh := oneLine(termsafe.Visible(r.GitHub))
		var label string
		switch {
		case nameCount[strings.ToLower(baseOf(r))] <= 1:
			label = base
		case r.GitHub != "" && ghCount[strings.ToLower(r.GitHub)] <= 1:
			label = gh
		case r.GitHub != "":
			if r.Path != "" {
				label = gh + " (" + c.shortPath(r.Path) + ")"
			} else {
				label = gh
			}
		case r.Path != "":
			label = base + " (" + c.shortPath(r.Path) + ")"
		default:
			label = base
		}
		out[rk] = label
	}
	return out
}

func labelOf(labels map[string]string, key, fallback string) string {
	if l := labels[key]; l != "" {
		return l
	}
	if fallback != "" {
		return oneLine(termsafe.Visible(fallback))
	}
	if filepath.IsAbs(key) {
		return termsafe.Path(filepath.Base(key))
	}
	return oneLine(termsafe.Visible(key))
}

func (c *CrossModel) repoLabel(key, fallback string) string {
	return labelOf(c.repoLabels(), key, fallback)
}

func (c *CrossModel) shortPath(p string) string {
	for _, h := range []string{c.home, c.realHome} {
		if h == "" {
			continue
		}
		if p == h {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, h+string(filepath.Separator)); ok {
			return termsafe.Path("~/" + filepath.ToSlash(rest))
		}
	}
	return termsafe.Path(p)
}

func (c *CrossModel) bareMark(cr readmodel.CrossRepo) string {
	if !cr.Bare {
		return ""
	}
	if cr.WorktreeNote != "" {
		return tBareNote.F(c.lang, oneLine(termsafe.Visible(cr.WorktreeNote)))
	}
	if cr.Worktrees >= 0 {
		return tBareWorktrees.N(c.lang, cr.Worktrees, cr.Worktrees)
	}
	return tBareTag.In(c.lang)
}

// nameWidth is the width of the repositories' column.
func (c *CrossModel) nameWidth(labels map[string]string, w int) int {
	nw := 4
	for _, r := range c.reg.Repos {
		lbl := labels[r.RepoKey()]
		if lbl == "" {
			lbl = termsafe.Visible(r.Name)
		}
		nw = max(nw, cellWidth(lbl))
	}
	return min(nw, max(w/3, 14))
}

// countWord is a count as shown: 9999+ beyond the bound.
func countWord(n int) string {
	if n > readmodel.MaxCount {
		return itoa(readmodel.MaxCount) + "+"
	}
	return itoa(n)
}

// header is the view's heading: the registration count and config path, plus summary counts.
func (c *CrossModel) header(w int) string {
	if c.page == pageRepos {
		return c.reposHeader(w)
	}
	n := len(c.reg.Repos)
	cfg := termsafe.Path(c.opt.ConfigFile)
	var title string
	switch {
	case n > 0 && cfg != "":
		title = tRegHeaderWithCount.N(c.lang, n, n, cfg)
	case n > 0:
		title = tRegHeaderNoFile.N(c.lang, n, n)
	case cfg != "":
		title = tRegHeaderEmpty.F(c.lang, cfg)
	default:
		title = tRegHeaderEmptyNoDir.In(c.lang)
	}
	if done, total := c.syncProgress(); c.syncBusy {
		title += "  " + tCrossSyncing.F(c.lang, done, total)
	}
	user, awaiting, held, failed := 0, 0, 0, 0
	for _, r := range c.changeRows(nil) {
		switch r.Mark {
		case readmodel.MarkUser:
			user++
		case readmodel.MarkHeld:
			held++
		case readmodel.MarkFailed:
			failed++
		}
		awaiting += r.Awaiting
	}
	sep := tSep.In(c.lang)
	right := tReposSumYou.F(c.lang, itoa(user))
	if awaiting > 0 {
		right += sep + tCrossHdrAwaiting.F(c.lang, countWord(awaiting))
	}
	if held > 0 {
		right += sep + tCrossHdrHeld.F(c.lang, held)
	}
	if failed > 0 {
		right += sep + tCrossHdrFailed.F(c.lang, failed)
	}
	if c.others != nil {
		n := 0
		for _, p := range c.others.PRs {
			if p.Ask == "direct" {
				n++
			}
		}
		if n > 0 {
			right += sep + tCrossHdrAsked.F(c.lang, n)
		}
	}
	if n := c.mineCount(); n > 0 {
		right += sep + tHdrMine.F(c.lang, n)
	}
	if n := c.plannedCount(); n > 0 {
		right += sep + tCrossHdrPlanned.F(c.lang, countWord(n))
	}
	if rw := cellWidth(right); w-1-rw-1 >= 24 && cellWidth(title)+rw+1 > w-1 {
		title = cut(title, w-1-rw-1)
	}
	return spread(title, right, w-1)
}

func (c *CrossModel) syncProgress() (int, int) {
	if c.opt.Cross == nil {
		return 0, 0
	}
	return c.opt.Cross.SyncProgress()
}

// render draws the view or the screen on top of it.
func (c *CrossModel) render() string {
	w := max(c.width, 20)
	if c.wk != nil {
		header, body, keys, st, bad := c.wk.view(w, c.room)
		status, isErr, confirm := c.status, c.isErr, c.confirm
		c.status, c.isErr, c.confirm = st, bad, nil
		defer func() { c.status, c.isErr, c.confirm = status, isErr, confirm }()
		return c.frame(header, body, keys)
	}
	switch {
	case c.help && c.page == pageDash && c.dash != nil:
		return c.renderDashHelp()
	case c.help:
		help := helpSections(c.lang, texts(c.lang, tCrossHelpAnywhere), texts(c.lang, tReposHelpVim), texts(c.lang, tReposHelp...))
		return c.frame(tReposHelpTitle.In(c.lang), help, tDashHelpBack.In(c.lang))
	case c.mig != nil:
		return c.renderMig()
	case c.wtPick != nil:
		return c.renderWtPick()
	case c.planAsk != nil:
		return c.renderPlanAsk()
	case c.mineAsk != nil:
		return c.renderMineAsk()
	case c.place != nil:
		return c.renderPlace()
	case c.places != nil:
		return c.renderPlacePick()
	case c.getAsk != nil:
		return c.renderGet()
	case c.ghReg != nil && !c.ghReg.away:
		return c.renderGh()
	case c.pick != nil:
		return c.renderPick()
	case c.page == pageDash && c.dash != nil:
		return c.renderDash()
	}
	keys := c.viewKeys()
	// The repositories in a panel (#209).
	body := c.inPanel("", keys, func(w, room int) []string {
		items, lines := c.layout(w)
		c.cursor = max(min(c.cursor, len(items)-1), 0)
		return crossBody(lines, &c.off, c.cursor, len(items) > 0, room, w)
	})
	return c.frame(c.header(w), body, keys)
}

// crossBody is the room lines of the view's body from *off, the row cur (when there is a
// row: has) whole in sight and marked (#206). A row's lines make one item of the list and
// a line of no row one of its own, so that the top line is a row's first.
func crossBody(lines []crossLine, off *int, cur int, has bool, room, w int) []string {
	var t itemLines
	at := -1
	for i, l := range lines {
		if i > 0 && l.item >= 0 && l.item == lines[i-1].item {
			t.lines = append(t.lines, l.text)
			continue
		}
		if has && l.item == cur {
			at = len(t.starts)
		}
		if l.item < 0 {
			t.addHead(l.text)
			continue
		}
		t.add(l.text)
	}
	if at < 0 {
		*off = max(min(*off, len(t.lines)-room), 0)
		return t.draw(*off, room, w, 0, 0)
	}
	return t.view(off, at, room, w)
}

// inPanel is the body of a screen with keys, drawn by draw in the room inside a panel titled
// title (#209): the panel takes the whole body.
func (c *CrossModel) inPanel(title, keys string, draw func(w, room int) []string) []string {
	return inPanel(title, max(c.width, 20), c.room(keys), true, draw)
}

// panelRoom is how many lines draw gets in c.inPanel with keys.
func (c *CrossModel) panelRoom(keys string) int { return panelRoom(max(c.width, 20), c.room(keys)) }

// viewKeys are the view's keys; while typing the filter, the ones that work there.
func (c *CrossModel) viewKeys() string {
	switch {
	case c.filtering:
		return hintJoin(c.lang, tKeySet, tKeyClearIt)
	case !c.reg.ok || len(c.reg.Repos) == 0:
		return tCrossKeysEmpty.In(c.lang)
	}
	return hintJoin(c.lang, tKeyOpenLarge, tReposKeyFilter, tReposKeyAdd, tReposKeyDrop, tReposKeyPlace)
}

// room is how many lines of body fit with keys.
func (c *CrossModel) room(keys string) int {
	base := max(c.height, 6) - 2 - 2 - len(c.keyLines(keys))
	return max(base-len(c.fitHereLines(keys)), 1)
}

// fitHereLines are the notice lines that fit above the body: a small screen keeps a
// line of body and drops the notice lines past it, so the screen grows no taller.
func (c *CrossModel) fitHereLines(keys string) []string {
	lines := append(c.movedLines(max(c.width, 20)), c.hereLines(max(c.width, 20))...)
	n := max(max(c.height, 6)-2-2-len(c.keyLines(keys))-1, 0)
	if len(lines) > n {
		lines = lines[:n]
	}
	return lines
}

// keyLines is the keys' one line, as Model.keyLines.
func (c *CrossModel) keyLines(keys string) []string {
	return []string{" " + keyStyled(fitKeys(keys, max(c.width, 20), c.helpReachable(), c.lang))}
}

// helpReachable reports whether ? opens the key list now: in the order key (cross_keys.go)
// and dashKeyMsg (dash.go) take a key, none of what comes before the page's ? is open.
func (c *CrossModel) helpReachable() bool {
	switch {
	case c.way.line != "", c.wk != nil, c.confirm != nil, c.help,
		c.mig != nil, c.wtPick != nil, c.planAsk != nil, c.mineAsk != nil,
		c.place != nil, c.places != nil, c.getAsk != nil,
		c.ghReg != nil && !c.ghReg.away, c.pick != nil, c.filtering, c.peekTyping():
		return false
	case c.page == pageDash && c.dash != nil:
		return c.dash.pick == nil && !c.dash.typing
	}
	return true
}

// frame is the screen: header, a rule, body, a rule, the status line and the keys.
func (c *CrossModel) frame(header string, body []string, keys string) string {
	w, h := max(c.width, 20), max(c.height, 6)
	out := append([]string{stHeader.Render(cut(header, w))}, c.fitHereLines(keys)...)
	out = append(out, rule("", w))
	var bottom []string
	bottom = append(bottom, rule("", w))
	// A place given through the socket and kept: its mark on the right, whatever the line
	// says (tui-open design-tui.md 6 章).
	mark := ""
	if mk := c.remoteMark(); mk != "" {
		mark = markFit(mk, w)
	}
	mw := cellWidth(mark)
	lw := w
	if mw > 0 {
		lw = w - mw - 1
	}
	var left string
	switch {
	case c.way.line != "":
		left = stWarn.Render(cut(" "+c.way.line, lw))
	case c.given.ask != nil:
		left = stWarn.Render(cut(" "+c.given.ask.text, lw))
	case c.confirm != nil && c.confirmNote != "":
		left = stWarn.Render(cut(" "+c.confirmNote+"  "+c.confirm.text, lw))
	case c.confirm != nil:
		left = stWarn.Render(cut(" "+c.confirm.text, lw))
	case c.status != "" && c.isErr:
		left = stErr.Render(cut(" "+c.status, lw))
	case c.status != "":
		left = cut(" "+c.status, lw)
		if line, ok := c.nudge.drawn(c.status, c.isErr, lw-1); ok {
			left = " " + line
		}
	case c.remoteGone != "":
		// The name was let go (remote.go): said till the TUI ends.
		left = stErr.Render(cut(" "+c.remoteGone, lw))
	}
	if mw > 0 {
		left += strings.Repeat(" ", max(w-cellWidth(left)-mw, 1)) + stWarn.Render(mark)
	}
	bottom = append(bottom, left)
	bottom = append(bottom, c.keyLines(keys)...)
	room := max(h-len(out)-len(bottom), 0)
	if len(body) > room {
		body = body[:room]
	}
	for _, l := range body {
		out = append(out, cut(l, w))
	}
	for i := len(body); i < room; i++ {
		out = append(out, "")
	}
	return strings.Join(append(out, bottom...), "\n")
}

// View draws the view, or the screen gone into.
func (c *CrossModel) View() tea.View {
	c.mu.Lock()
	defer c.mu.Unlock()
	var v tea.View
	if c.inner != nil {
		// The mark and the y/N of a place given, on the screen's own line below (remote.go).
		c.inner.remote = remoteLine{mark: c.remoteMark()}
		if q := c.given.ask; q != nil {
			c.inner.remote.ask = q.text
		}
		v = c.inner.View()
	} else {
		v = screenView(c.render())
	}
	// The terminal's focus is a use of the TUI (tuiopen's last_input_at, remote.go).
	v.ReportFocus = c.opt.Remote != nil
	return v
}
