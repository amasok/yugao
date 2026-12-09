package tui

import (
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// listState is the list's cursor and filter.
type listState struct {
	cursor     int
	sel        string // the id of the change under the cursor
	off        int
	filter     string
	filtering  bool
	showClosed bool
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
func (l *listState) rows(m *Model) []listRow {
	items := make([]readmodel.BoardItem, 0, len(m.board))
	f := strings.ToLower(l.filter)
	for _, it := range m.board {
		if f != "" && !strings.Contains(strings.ToLower(it.Head+" "+it.Base+" "+it.Title), f) {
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
func (l *listState) clamp(m *Model) {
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

func (m *Model) listKey(s string) tea.Cmd {
	defer func() {
		m.list.cursor = max(m.list.cursor, 0)
		if rows := m.list.rows(m); m.list.cursor < len(rows) && rows[m.list.cursor].item != nil {
			m.list.sel = rows[m.list.cursor].item.ID
		} else {
			m.list.sel = ""
		}
	}()
	rows := m.list.rows(m)
	switch s {
	case "q":
		return tea.Quit
	case "j", "down":
		m.list.cursor = min(m.list.cursor+1, len(rows)-1)
	case "k", "up":
		m.list.cursor = max(m.list.cursor-1, 0)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u":
		m.list.cursor = pageMove(m.list.cursor, len(rows), m.listRoom(), s)
	case "home":
		m.list.cursor = 0
	case "g":
		return m.syncAll()
	case "N":
		return m.startFromPR()
	case "O":
		return m.readOthers()
	case "W":
		return m.openWebKeys()
	case "G", "end":
		m.list.cursor = max(len(rows)-1, 0)
	case "/":
		m.list.filtering = true
	case "esc":
		m.list.filter = ""
		m.list.clamp(m)
	case "enter":
		if m.list.cursor >= len(rows) {
			return nil
		}
		r := rows[m.list.cursor]
		if r.item == nil {
			m.list.showClosed = !m.list.showClosed
			return nil
		}
		return m.open(r.item.ID)
	}
	return nil
}

// filterKey edits the filter: typed text, backspace, enter keeps it, esc clears it. ↑/↓
// still move the cursor while typing (#106).
func (l *listState) filterKey(m *Model, k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "up", "down":
		return m.listKey(k.String())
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

// listRoom is how many rows of the list show (renderList's room when there are rows).
func (m *Model) listRoom() int {
	room := m.room(m.listKeys())
	if m.list.filtering || m.list.filter != "" {
		room-- // the filter's line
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

// listKeys are the list's keys; while typing the filter, the ones that work there.
func (m *Model) listKeys() string {
	if m.list.filtering {
		return "文字 絞り込む  ↑/↓ 動く  enter 絞り込みを決める  esc 絞り込みを消す"
	}
	keys := "enter 開く  / 絞り込み  ctrl+r 読み直す  ? ヘルプ  q 終わる"
	if m.opt.Sync != nil {
		keys = "enter 開く  N PR から始める  O ほかの人の PR  g 取り込む  / 絞り込み  ctrl+r 読み直す  ? ヘルプ  q 終わる"
	}
	if m.opt.Crumb != "" {
		keys = "esc 横断に戻る  " + keys
	}
	return keys
}

func (m *Model) renderList() string {
	repo := ""
	user, agent := 0, 0
	for _, it := range m.board {
		if repo == "" {
			repo = it.Repo
		}
		switch group(it) {
		case 0:
			user++
		case 1:
			agent++
		}
	}
	title := "yugao ─ レビュー"
	if repo != "" {
		title += " (" + repo + ")"
	}
	w := max(m.width, 20)
	header := spread(title, "あなたの番 "+itoa(user)+" ・ エージェントの番 "+itoa(agent), w-1)
	keys := m.listKeys()
	rows := m.list.rows(m)
	var body []string
	if m.list.filtering || m.list.filter != "" {
		cursor := ""
		if m.list.filtering {
			cursor = "▏"
		}
		body = append(body, " / "+m.list.filter+cursor)
	}
	switch {
	case !m.boardOK:
		body = append(body, " 読み込み中…")
	case len(rows) == 0 && len(m.board) == 0:
		body = append(body, " このリポジトリにはレビューがありません。エージェントが yugao review start (MCP の start_review) で始めます")
	case len(rows) == 0:
		body = append(body, " 絞り込みに合う変更がありません")
	}
	room := m.room(keys) - len(body)
	m.list.off = scrollTo(m.list.off, m.list.cursor, room, len(rows))
	now := m.opt.Now()
	for i := m.list.off; i < len(rows) && i < m.list.off+room; i++ {
		line := m.listLine(rows[i], now, w)
		if i == m.list.cursor {
			line = stCursor.Render(fit("▶"+ansi.Strip(line)[1:], w))
		}
		body = append(body, line)
	}
	return m.frame(header, body, keys)
}

// listLine is one row: "  ● あなたの番    feat/x → main    ラウンド 2  未解決 3  下書き 2   5 分前".
func (m *Model) listLine(r listRow, now time.Time, w int) string {
	if r.item == nil {
		mark := "▸"
		if m.list.showClosed {
			mark = "▾"
		}
		return "  " + stDim.Render(mark+" 閉じた ("+itoa(r.closed)+")  enter で開く / 畳む")
	}
	it := r.item
	var who, when string
	switch group(*it) {
	case 0:
		who, when = "● あなたの番", ago(now, it.UpdatedAt)
	case 1:
		who = "◆ エージェント"
		if !it.HandedOffAt.IsZero() {
			when = ago(now, it.HandedOffAt) + "に渡した"
		}
	case 2:
		who, when = "✗ PR 閉じた", ago(now, it.UpdatedAt)
	default:
		who, when = "✕ 閉じた", ago(now, it.UpdatedAt)
		if it.GH != nil && it.GH.State == "MERGED" {
			who = "✓ merge 済み"
		}
	}
	counts := "ラウンド " + itoa(it.Round) + "  未解決 " + itoa(it.Unresolved)
	if it.Drafts > 0 {
		counts += "  下書き " + itoa(it.Drafts)
	}
	if it.PRNumber > 0 && (it.State == "published" || it.GH != nil) {
		counts = listGH(*it)
		if it.Drafts > 0 {
			counts += "  下書き " + itoa(it.Drafts)
		}
	}
	branch := it.Head + " → " + it.Base
	if isTheirs(*it) && group(*it) != 3 {
		// ○ PR #34 octocat  Fix parser  (another person's: its author's words, shown only)
		author := "?"
		if it.GH != nil && it.GH.Author != "" {
			author = it.GH.Author
		}
		who = "○ PR #" + itoa(it.PRNumber) + " " + termsafe.Visible(author)
		branch = it.Title
		counts = "未解決 " + itoa(it.Unresolved)
		if it.GH != nil && it.GH.Awaiting > 0 {
			// Someone answered the viewer's threads (design-review.md 4.1).
			counts += "  返事あり " + itoa(it.GH.Awaiting)
		}
		if it.Drafts > 0 {
			counts += "  下書き " + itoa(it.Drafts)
		}
		if it.GH != nil && it.GH.FetchNeeded {
			counts += "  新しい push"
		}
		when = ago(now, it.UpdatedAt)
	}
	cw := 30
	if w >= 110 {
		cw = 44 // room for the pull request's state
	}
	bw := max(w-2-15-(cw+1)-20, 16)
	line := "  " + fit(who, 15) + fit(branch, bw) + " " + fit(counts, cw) + " " + when
	return cut(line, w)
}
