package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/i18n"
)

// The key list (?) as it is shown (openspec help-scroll): its lines folded to the screen's
// width, never cut, and scrolled when they are more than the screen has room for. Model
// (every screen of a repository) and CrossModel (the dashboard and the repositories) both
// use it.

var (
	// tHelpPos is at the right end of the heading: the lines on show, of how many.
	tHelpPos = i18n.New("%d〜%d / %d", "%d-%d / %d")

	// The keys' line while the list scrolls, the widest that fits (firstFit): the way out
	// is on all of them.
	tHelpScrollKeys = i18n.New("j/k 送る  ctrl+d/ctrl+u 半画面  gg/G 先頭・最後  ほかのキーで戻る",
		"j/k scroll  ctrl+d/ctrl+u half page  gg/G top/end  other keys go back")
	tHelpScrollKeysShort = i18n.New("j/k 送る  gg/G 先頭・最後  ほかのキーで戻る", "j/k scroll  gg/G top/end  other keys go back")
	tHelpScrollKeysLeast = i18n.New("j/k 送る  ほかのキーで戻る", "j/k scroll  other keys go back")
	tHelpScrollBack      = i18n.New("ほかのキーで戻る", "other keys go back")
)

// helpHang is the column the lines a line was folded to begin at, unless the line tells of
// its own: the one the keys begin at beside most screens' names.
const helpHang = 12

// helpPlace is where the open key list is scrolled to. It is zero when the list opens.
type helpPlace struct {
	off int
	g   bool // g was pressed: another goes to the top
}

// clamp keeps the place inside n lines, room of them on show.
func (p *helpPlace) clamp(n, room int) { p.off = max(min(p.off, n-room), 0) }

// key takes a key on a list of n lines, room of them on show: stay is false for one that
// closes it, which is every key when all the lines are on show.
func (p *helpPlace) key(s string, n, room int) (stay bool) {
	if n <= room {
		return false
	}
	p.clamp(n, room)
	g := p.g
	p.g = false
	switch s {
	case "j", "down":
		p.off++
	case "k", "up":
		p.off--
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		p.off += pageStep(room, s)
	case "pgdown":
		p.off += pageStep(room, "ctrl+f")
	case "pgup":
		p.off += pageStep(room, "ctrl+b")
	case "g":
		if p.g = !g; g {
			p.off = 0
		}
	case "home":
		p.off = 0
	case "G", "end":
		p.off = n
	default:
		return false
	}
	p.clamp(n, room)
	return true
}

// show is the list drawn on a screen w wide with room for room of lines (folded to w): the
// heading, title with the place at its right end, the lines from the place on, and the keys.
func (p *helpPlace) show(l i18n.Lang, title string, lines []string, w, room int) (header string, body []string, keys string) {
	p.clamp(len(lines), room)
	if len(lines) <= room {
		return title, lines, tDashHelpBack.In(l)
	}
	body = lines[p.off : p.off+room]
	pos := tHelpPos.F(l, p.off+1, p.off+room, len(lines))
	header = spread(cut(title, w-cellWidth(pos)-1), pos, w)
	keys = firstFit(w-2, tHelpScrollKeys.In(l), tHelpScrollKeysShort.In(l), tHelpScrollKeysLeast.In(l), tHelpScrollBack.In(l))
	return header, body, keys
}

// helpFolded are the lines of the key list of the screen on top, folded to the width.
func (m *Model) helpFolded() []string {
	return foldHelp(helpLines(m, m.top(), m.askKey()), max(m.width, 20))
}

// renderHelp is the key list of the screen on top.
func (m *Model) renderHelp() string {
	title := tHelpTitle.In(m.lang)
	if c := m.opt.Crumb; c != "" {
		title = c + " " + title // (not frame's: the place stays at the right end)
	}
	return m.framed(m.helpAt.show(m.lang, title, m.helpFolded(), max(m.width, 20), m.frameRoom("")))
}

// helpFolded are the title and the folded lines of the key list of the page on show: the
// dashboard's or the repositories'.
func (c *CrossModel) helpFolded() (title string, lines []string) {
	title, vim, own := tReposHelpTitle.In(c.lang), texts(c.lang, tReposHelpVim), tReposHelp
	if c.page == pageDash && c.dash != nil {
		title, vim, own = tDashHelpTitle.In(c.lang), texts(c.lang, tDashHelpVim, tDashHelpVim2), dashHelpTexts
	}
	lines = helpSections(c.lang, texts(c.lang, tCrossHelpAnywhere), vim, texts(c.lang, own...))
	return title, foldHelp(lines, max(c.width, 20))
}

// renderHelp is the key list of the page on show.
func (c *CrossModel) renderHelp() string {
	title, lines := c.helpFolded()
	return c.frame(c.helpAt.show(c.lang, title, lines, max(c.width, 20), c.room("")))
}

// foldHelp is the key list's lines folded to w cells.
func foldHelp(lines []string, w int) []string {
	lines = strings.Split(strings.Join(lines, "\n"), "\n")
	out := make([]string, 0, len(lines))
	for i, s := range lines {
		beside := helpHang
		if i+1 < len(lines) { // (the lines under a screen's name tell where its keys begin)
			if n := len(lines[i+1]) - len(strings.TrimLeft(lines[i+1], " ")); n > 1 {
				beside = n
			}
		}
		out = append(out, foldHelpLine(s, beside, w)...)
	}
	return out
}

// foldHelpLine is a line of the key list folded to w cells between its items (two spaces or
// more), and inside an item only when it alone is wider than a line. The lines after the
// first begin where the line's keys do: after its indent or the screen's name padded to
// them, else at beside.
func foldHelpLine(line string, beside, w int) []string {
	text := strings.TrimLeft(line, " ")
	lead := len(line) - len(text)
	items, gaps := helpItems(text)
	hang := lead
	if lead <= 1 && len(items) > 1 {
		hang = beside
		if gaps[1] > 2 { // (the name is padded to the column of the keys)
			hang = lead + cellWidth(items[0]) + gaps[1]
		}
	}
	// A narrow screen keeps most of its width for the words.
	lead, hang = min(lead, w/3), min(hang, w/3)

	pad := func(n int) string { return strings.Repeat(" ", max(n, 0)) }
	var out []string
	cur, at := pad(lead), lead
	for i, it := range items {
		iw := cellWidth(it)
		if i > 0 {
			gap := gaps[i]
			if gap > 2 && at+gap > hang { // the name's padding, on a narrow screen
				gap = max(hang-at, 2)
			}
			if at+gap+iw <= w {
				cur, at = cur+pad(gap)+it, at+gap+iw
				continue
			}
			if at+2 <= hang { // only a name so far: its keys begin beside it
				cur += pad(hang - at)
			} else {
				out = append(out, cur)
				cur = pad(hang)
			}
			at = hang
		}
		if at+iw <= w {
			cur, at = cur+it, at+iw
			continue
		}
		folded := foldHang(it, pad(at), pad(hang), w)
		folded[0] = cur + strings.TrimPrefix(folded[0], pad(at))
		last := len(folded) - 1
		out = append(out, folded[:last]...)
		cur, at = folded[last], cellWidth(folded[last])
	}
	return keepStyle(append(out, cur))
}

// helpItems are text's items and the spaces before each (none before the first).
func helpItems(text string) (items []string, gaps []int) {
	gap := 0
	for {
		text = strings.TrimRight(text, " ")
		i := strings.Index(text, "  ")
		if i < 0 {
			return append(items, text), append(gaps, gap)
		}
		items, gaps = append(items, text[:i]), append(gaps, gap)
		rest := strings.TrimLeft(text[i:], " ")
		gap, text = len(text)-i-len(rest), rest
	}
}
