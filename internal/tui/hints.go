package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
)

// The keys' line at the foot of a screen (openspec key-hints, design.md 1・2 章): one line
// of at most six items, the place's most used keys first and "? all keys" last; the rest
// are in the key list (?).

// tKeysAll is the last item where ? opens the key list (K7).
var tKeysAll = i18n.New("? すべて", "? all keys")

// hintMax is how many items the line has at most, "? all keys" counted (K1).
const hintMax = 6

// hintItems are keys split into their items (two spaces between), the empty ones dropped
// and each trimmed.
func hintItems(keys string) []string {
	var out []string
	for _, p := range strings.Split(keys, "  ") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// fitKeys is keys as the one line of the foot (not indented, not styled): at most six
// items, "? all keys" the last when all, and items dropped from the right (before it)
// until the line is no wider than w (20 at least) less 2 cells. When "? all keys" alone
// does not fit, it is cut (design.md 2 章).
//
// An item of ? that keys carry (a screen's older words, "? help") is dropped: the line's
// ? is "? all keys" alone, so it is never twice nor where ? does not open the list.
func fitKeys(keys string, w int, all bool, l i18n.Lang) string {
	var items []string
	for _, it := range hintItems(keys) {
		if k, _, _ := strings.Cut(it, " "); k != "?" {
			items = append(items, it)
		}
	}
	n := hintMax
	if all {
		n--
	}
	if len(items) > n {
		items = items[:n]
	}
	room := max(w, 20) - 2
	tail := ""
	if all {
		tail = tKeysAll.In(l)
	}
	join := func(items []string) string {
		s := strings.Join(items, "  ")
		if tail != "" {
			if s != "" {
				s += "  "
			}
			s += tail
		}
		return s
	}
	for len(items) > 0 && cellWidth(join(items)) > room {
		items = items[:len(items)-1]
	}
	return cut(join(items), room)
}

// hintsFit reports whether items are all on the keys' line of m's screen.
func (m *Model) hintsFit(items []i18n.Text) bool {
	all := m.helpReachable()
	n, w := len(items), cellWidth(hintJoin(m.lang, items...))
	if all {
		n, w = n+1, w+2+cellWidth(tKeysAll.In(m.lang))
	}
	return n <= hintMax && w <= max(m.width, 20)-2
}

// hintJoinLast is hintJoin with the last of items, the way out of where the screen is, kept
// on the line: where they do not all fit, those before it are dropped, from the right.
func (m *Model) hintJoinLast(items []i18n.Text) string {
	for n := len(items) - 1; n > 0 && !m.hintsFit(items); n-- {
		items = append(items[:n-1:n-1], items[n])
	}
	return hintJoin(m.lang, items...)
}

// statusRoom is how many cells what is said (setStatus) has on its line now.
func (m *Model) statusRoom() int {
	_, _, w := m.rightHint(max(m.width, 20))
	if m.searchLine(w-1) != "" {
		return w*2/3 - cellWidth(tSep.In(m.lang)) // (frame)
	}
	return w - 1
}

// firstFit is the first of forms no wider than w, the last when none is.
func firstFit(w int, forms ...string) string {
	for _, s := range forms {
		if cellWidth(s) <= w {
			return s
		}
	}
	return forms[len(forms)-1]
}

// hintKeys are the keys of a keys' line (the first word of each item), its styles
// dropped.
func hintKeys(line string) []string {
	var out []string
	for _, it := range hintItems(ansi.Strip(line)) {
		k, _, _ := strings.Cut(it, " ")
		out = append(out, k)
	}
	return out
}
