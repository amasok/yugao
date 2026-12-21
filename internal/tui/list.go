package tui

import (
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// listView is the list of the changes (the bottom of the stack): its cursor and filter.
type listView struct {
	cursor     int
	sel        string // the id of the change under the cursor
	off        int
	filter     string
	filtering  bool
	showClosed bool
}

// theList is the list on the stack (its bottom; nil: none, on a test's stack).
func (m *Model) theList() *listView { return viewOf[*listView](m) }

// atTop reports whether the list shows no filter (nor one being typed): esc there goes back
// to the cross-repo view (Model.atTop).
func (l *listView) atTop() bool { return !l.filtering && l.filter == "" }

// grabbing: the filter is being typed.
func (l *listView) grabbing() bool { return l.filtering }

// grab takes the keys while the filter is typed, before ? and ctrl+r.
func (l *listView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if !l.filtering {
		return nil, false
	}
	return l.filterKey(m, k), true
}

func (*listView) help(m *Model) []string {
	return helpOf(m, tListHelp)
}

// listRow is one row of the list: a change, or the folded "閉じた" row.
type listRow struct {
	item   *readmodel.BoardItem
	closed int // the folded row: how many are closed
}

// group orders the changes: the user's turn, the agent's, published (a pull request
// closed on GitHub last of them), closed (merged ones too). A published change whose pull
// request is open is in its turn's group (openspec/changes/archive/2026-12-04-review-response design.md 5.1).
func group(it readmodel.BoardItem) int {
	pr := ""
	if it.GH != nil {
		pr = it.GH.State
	}
	return review.BoardGroup(it.State, it.Turn, pr)
}

// isTheirs reports whether it is another person's pull request.
func isTheirs(it readmodel.BoardItem) bool { return it.Role == string(review.RoleTheirs) }

// sortGroup is group with other people's pull requests in a section of their own, below
// one's own changes and above the closed ones (openspec/changes/archive/2026-12-06-review-others
// design-theirs.md 3.2).
func sortGroup(it readmodel.BoardItem) float64 {
	g := group(it)
	if g != 3 && isTheirs(it) {
		return 2.5
	}
	return float64(g)
}

// rows are the list's rows, filtered, in order.
func (l *listView) rows(m *Model) []listRow {
	items := make([]readmodel.BoardItem, 0, len(m.board))
	f := strings.ToLower(l.filter)
	for _, it := range m.board {
		if f != "" && !strings.Contains(strings.ToLower(it.Head.String()+" "+it.Base.String()+" "+it.Title.String()), f) {
			continue
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool {
		gi, gj := sortGroup(items[i]), sortGroup(items[j])
		if gi != gj {
			return gi < gj
		}
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
	var out []listRow
	closed := 0
	for i := range items {
		if group(items[i]) == 3 {
			closed++
		}
	}
	for i := range items {
		if group(items[i]) == 3 {
			if closed > 0 {
				out = append(out, listRow{closed: closed})
				closed = 0
			}
			if !l.showClosed {
				continue
			}
		}
		out = append(out, listRow{item: &items[i]})
	}
	return out
}

// clamp keeps the cursor on the change it was on when the list is read again and its
// order changes.
func (l *listView) clamp(m *Model) {
	rows := l.rows(m)
	for i, r := range rows {
		if r.item != nil && r.item.ID == l.sel {
			l.cursor = i
			return
		}
	}
	l.cursor = max(min(l.cursor, len(rows)-1), 0)
	if l.sel == "" && l.cursor < len(rows) && rows[l.cursor].item != nil {
		l.sel = rows[l.cursor].item.ID
	}
}

func (l *listView) key(m *Model, s string) tea.Cmd {
	defer func() {
		l.cursor = max(l.cursor, 0)
		if rows := l.rows(m); l.cursor < len(rows) && rows[l.cursor].item != nil {
			l.sel = rows[l.cursor].item.ID
		} else {
			l.sel = ""
		}
	}()
	rows := l.rows(m)
	switch s {
	case "q":
		return tea.Quit
	case "j", "down":
		l.cursor = min(l.cursor+1, len(rows)-1)
	case "k", "up":
		l.cursor = max(l.cursor-1, 0)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u":
		l.cursor = pageMove(l.cursor, len(rows), l.room(m), s)
	case "home":
		l.cursor = 0
	case "r": // g before g began gg (design.md 3.2)
		return m.syncAll()
	case "N":
		return m.startFromPR()
	case "O":
		return m.readOthers()
	case "W":
		return m.openWebKeys()
	case "G", "end":
		l.cursor = max(len(rows)-1, 0)
	case "/":
		l.filtering = true
	case "esc":
		l.filter = ""
		l.clamp(m)
	case "enter":
		if l.cursor >= len(rows) {
			return nil
		}
		r := rows[l.cursor]
		if r.item == nil {
			l.showClosed = !l.showClosed
			return nil
		}
		return m.open(r.item.ID)
	}
	return nil
}

// filterKey edits the filter: typed text, backspace, enter keeps it, esc clears it. ↑/↓
// still move the cursor while typing (#106).
func (l *listView) filterKey(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "up", "down":
		return l.key(m, k.String())
	case "enter":
		l.filtering = false
	case "esc":
		l.filtering, l.filter = false, ""
	case "backspace":
		if r := []rune(l.filter); len(r) > 0 {
			l.filter = string(r[:len(r)-1])
		}
	default:
		if k.Text != "" && len([]rune(l.filter)) < 100 {
			l.filter += termsafe.String(k.Text)
		}
	}
	l.cursor = 0
	l.clamp(m)
	return nil
}

// room is how many rows of the list show (lines' room when there are rows).
func (l *listView) room(m *Model) int {
	room := m.room(l.keys(m))
	if l.filtering || l.filter != "" {
		room-- // the filter's line
	}
	if tallRows(room) {
		room /= 2 // rows of 2 lines (#206)
	}
	return max(room, 1)
}

// pageStep is how far a paging key moves in a list showing room rows: ctrl+f/ctrl+b a
// screen down/up, ctrl+d/ctrl+u half of one (#107). Other keys move nothing.
func pageStep(room int, key string) int {
	switch key {
	case "ctrl+f":
		return max(room, 1)
	case "ctrl+b":
		return -max(room, 1)
	case "ctrl+d":
		return max(room/2, 1)
	case "ctrl+u":
		return -max(room/2, 1)
	}
	return 0
}

// pageMove is the cursor moved by a paging key on n rows showing room of them, stopping
// at the ends.
func pageMove(cursor, n, room int, key string) int {
	return max(min(cursor+pageStep(room, key), n-1), 0)
}

// keys are the list's keys; while typing the filter, the ones that work there.
func (l *listView) keys(m *Model) string {
	if l.filtering {
		return hintJoin(m.lang, tListKeyType, tKeySet, tKeyClearIt)
	}
	if m.opt.Sync != nil {
		return hintJoin(m.lang, tKeyOpenLarge, tListKeyStart, tListKeyTheirs, tListKeyPull, tListKeyFilter)
	}
	return hintJoin(m.lang, tKeyOpenLarge, tListKeyFilter)
}

// title is the repository and the count of the changes in each turn.
func (*listView) title(m *Model) string {
	repo := ""
	user, agent := 0, 0
	for _, it := range m.board {
		if repo == "" {
			repo = oneLine(it.Repo)
		}
		switch group(it) {
		case 0:
			user++
		case 1:
			agent++
		}
	}
	title := "yugao " + gl().Rule + " " + tListTitle.In(m.lang)
	if repo != "" {
		title += " (" + repo + ")"
	}
	w := max(m.width, 20)
	return spread(title, tListTurns.F(m.lang, user, agent), w-1)
}

// lines are the filter, a word when there is no row, and the rows around the cursor.
func (l *listView) lines(m *Model, w, room int) []string {
	rows := l.rows(m)
	var body []string
	if l.filtering || l.filter != "" {
		cursor := ""
		if l.filtering {
			cursor = caretBar()
		}
		body = append(body, " / "+l.filter+cursor)
	}
	switch {
	case !m.boardOK:
		body = append(body, tListLoading.In(m.lang))
	case len(rows) == 0 && len(m.board) == 0:
		body = append(body, tListEmpty.In(m.lang))
	case len(rows) == 0:
		body = append(body, tListNoMatch.In(m.lang))
	}
	room -= len(body)
	now := m.opt.Now()
	tall := tallRows(room)
	var items itemLines
	for _, r := range rows {
		if tall {
			items.add(l.tallLines(m.lang, r, now, w)...)
		} else {
			items.add(l.line(m, r, now, w))
		}
	}
	return append(body, items.view(&l.off, l.cursor, room, w)...)
}

// listCols are the parts of a row of the list.
type listCols struct {
	who    string // the mark and the turn (another person's: ○ PR #34)
	author string // another person's pull request's author ("" for one's own)
	branch string // head → base
	counts string
	when   string
	title  string // the change's title ("" when it has none)
}

// tallLines is row r on 2 lines (#206): the turn and the title, then dim, under the
// title, the author, the branch, the counts and when. The row of the closed changes takes
// 1 line.
func (l *listView) tallLines(lang i18n.Lang, r listRow, now time.Time, w int) []string {
	if r.item == nil {
		return []string{l.closedLine(lang, r)}
	}
	k := l.cols(lang, r, now)
	title := k.title
	var meta []string
	if k.author != "" {
		meta = append(meta, k.author)
	}
	if title == "" {
		title = k.branch
	} else {
		meta = append(meta, k.branch)
	}
	for _, s := range []string{k.counts, k.when} {
		if s != "" {
			meta = append(meta, s)
		}
	}
	head := "  " + fit(k.who, 15)
	return []string{cut(head+title, w), stDim.Render(cut(strings.Repeat(" ", 17)+strings.Join(meta, " "+gl().Dot+" "), w))}
}

// closedLine is the row of the closed changes.
func (l *listView) closedLine(lang i18n.Lang, r listRow) string {
	mark := "▸"
	if l.showClosed {
		mark = "▾"
	}
	return "  " + stDim.Render(mark+" "+tListClosedRow.F(lang, r.closed))
}

// line is one row: "  ● あなたの番    feat/x → main    ラウンド 2  未解決 3  下書き 2   5 分前".
func (l *listView) line(m *Model, r listRow, now time.Time, w int) string {
	if r.item == nil {
		return l.closedLine(m.lang, r)
	}
	k := l.cols(m.lang, r, now)
	who, branch := k.who, k.branch
	if k.author != "" {
		// ○ PR #34 octocat  Fix parser  (another person's: its author's words, shown only)
		who, branch = who+" "+k.author, k.title
	}
	cw := 30
	if w >= 110 {
		cw = 44 // room for the pull request's state
	}
	bw := max(w-2-15-(cw+1)-20, 16)
	line := "  " + fit(who, 15) + fit(branch, bw) + " " + fit(k.counts, cw) + " " + k.when
	return cut(line, w)
}

// cols are the parts of row r (not the closed changes' row).
func (l *listView) cols(lang i18n.Lang, r listRow, now time.Time) listCols {
	var k listCols
	it := r.item
	var who, when string
	switch group(*it) {
	case 0:
		who, when = gl().New+" "+tListYourTurn.In(lang), ago(lang, now, it.UpdatedAt)
	case 1:
		who = gl().Agent + " " + tListAgent.In(lang)
		if !it.HandedOffAt.IsZero() {
			when = tHandedOffAgo.F(lang, ago(lang, now, it.HandedOffAt))
		}
	case 2:
		who, when = "✗ "+tListPRClosed.In(lang), ago(lang, now, it.UpdatedAt)
	default:
		who, when = "✕ "+tListClosed.In(lang), ago(lang, now, it.UpdatedAt)
		if it.GH != nil && it.GH.State == "MERGED" {
			who = "✓ " + tListMerged.In(lang)
		}
	}
	counts := tListRound.F(lang, it.Round) + "  " + tListUnresolved.F(lang, it.Unresolved)
	if it.Drafts > 0 {
		counts += "  " + tListDrafts.F(lang, it.Drafts)
	}
	if it.PRNumber > 0 && (it.State == "published" || it.GH != nil) {
		counts = listGH(lang, *it)
		if it.Drafts > 0 {
			counts += "  " + tListDrafts.F(lang, it.Drafts)
		}
	}
	branch := oneLine(it.Head) + " " + gl().RightArrow + " " + oneLine(it.Base)
	if isTheirs(*it) && group(*it) != 3 {
		// ○ PR #34 octocat  Fix parser  (another person's: its author's words, shown only)
		author := "?"
		if it.GH != nil && it.GH.Author != "" {
			author = oneLine(it.GH.Author)
		}
		who = gl().Other + " PR #" + itoa(it.PRNumber)
		k.author = author
		counts = tListUnresolved.F(lang, it.Unresolved)
		if it.GH != nil && it.GH.Awaiting > 0 {
			// Someone answered the viewer's threads (design-review.md 4.1).
			counts += "  " + tListAnswered.F(lang, it.GH.Awaiting)
		}
		if it.Drafts > 0 {
			counts += "  " + tListDrafts.F(lang, it.Drafts)
		}
		if it.GH != nil && it.GH.FetchNeeded {
			counts += "  " + tListNewPush.In(lang)
		}
		when = ago(lang, now, it.UpdatedAt)
	}
	k.who, k.branch, k.counts, k.when, k.title = who, branch, counts, when, oneLine(it.Title)
	return k
}
