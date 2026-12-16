package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The filter of R's screen 1 (/): the typed text and the line that shows it. The
// dashboard's filters are dash_filter.go's.

// match reports whether the filter (lower case) is in any of s.
func match(f string, s ...string) bool {
	if f == "" {
		return true
	}
	return strings.Contains(strings.ToLower(strings.Join(s, " ")), f)
}

// changeRows are the changes of the repositories read, those m passes (nil: all), in the
// view's order.
func (c *CrossModel) changeRows(m *readmodel.CrossMatch) []readmodel.CrossRow {
	var rows []readmodel.CrossRow
	for _, r := range c.reg.Repos {
		cr, ok := c.repos[r.RepoKey()]
		if !ok || cr.Status != readmodel.CrossOK {
			continue
		}
		for _, row := range cr.Rows {
			if row.Key == "" {
				row.Key = r.RepoKey()
			}
			if m == nil || m.Change(row) {
				rows = append(rows, row)
			}
		}
	}
	readmodel.SortCrossRows(rows)
	return rows
}

// filterLine is the line of the filter on, "" with none; while typing, the text is on the
// line being typed.
func (c *CrossModel) filterLine() string {
	if c.filter == "" || c.filtering {
		return ""
	}
	return " " + tFilterLine.F(c.lang, tFilterText.F(c.lang, c.filter))
}

// refilter puts the cursor on the first row after the filter changed (design.md 1.3).
func (c *CrossModel) refilter() {
	c.cursor, c.selKey = 0, ""
	c.clamp()
}

// filterKey edits the filter: typed text, backspace, enter keeps it, esc clears it. ↑/↓
// still move the cursor while typing (#106).
func (c *CrossModel) filterKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "up", "down":
		c.picked = true
		items, _ := c.layout(max(c.width, 20))
		if k.String() == "down" {
			c.cursor = min(c.cursor+1, len(items)-1)
		} else {
			c.cursor = max(c.cursor-1, 0)
		}
		c.cursor = max(c.cursor, 0)
		if c.cursor < len(items) {
			c.selKey = items[c.cursor].key()
		}
		return nil
	case "enter":
		c.filtering = false
	case "esc":
		c.filtering, c.filter = false, ""
	case "backspace":
		if r := []rune(c.filter); len(r) > 0 {
			c.filter = string(r[:len(r)-1])
		}
	default:
		if k.Text != "" && len([]rune(c.filter)) < 100 {
			c.filter += termsafe.Visible(termsafe.String(k.Text))
		}
	}
	c.cursor = 0
	c.selKey = ""
	c.clamp()
	return nil
}
