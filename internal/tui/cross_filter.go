package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's filters (design.md 2.1): the typed text, r (repository) and u
// (author), and the line that shows them. Which rows pass is crossFilter
// (cross_sections.go).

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

// filterLine is the line of the filters on (design.md 2.1), "" with none; while typing,
// the text is on the line being typed.
func (c *CrossModel) filterLine() string {
	var parts []string
	if c.fRepo != "" && c.page != pageRepo { // screen 2's repository is its crumb
		name, gh := c.repoLabel(c.fRepo, ""), ""
		for _, r := range c.reg.Repos {
			if r.RepoKey() == c.fRepo {
				gh = termsafe.Visible(r.GitHub)
			}
		}
		if gh != "" {
			parts = append(parts, tFilterRepoGH.F(c.lang, name, gh))
		} else {
			parts = append(parts, tFilterRepo.F(c.lang, name))
		}
	}
	switch c.fAuthor {
	case "":
	case readmodel.AuthorMe:
		parts = append(parts, tFilterAuthorMe.In(c.lang))
	default:
		parts = append(parts, tFilterAuthor.F(c.lang, termsafe.Visible(c.fAuthor)))
	}
	if c.filter != "" && !c.filtering {
		parts = append(parts, tFilterText.F(c.lang, c.filter))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + tFilterLine.F(c.lang, strings.Join(parts, tFilterSep.In(c.lang)))
}

// filterBy is r (repo) and u: the filter on is taken off, on any row; else the cursor's
// row gives its value (design.md 2.1).
func (c *CrossModel) filterBy(items []crossItem, repo bool) {
	cur := &c.fAuthor
	if repo {
		cur = &c.fRepo
	}
	if *cur != "" {
		*cur = ""
		c.refilter()
		return
	}
	if c.cursor < 0 || c.cursor >= len(items) || items[c.cursor].kind == itemSection {
		c.setStatus(tFilterOnRow.In(c.lang))
		return
	}
	it := items[c.cursor]
	switch {
	case repo:
		if it.repo == "" {
			c.setStatus(tFilterOnRow.In(c.lang))
			return
		}
		c.fRepo = it.repo
	case it.kind == itemOther:
		author := it.pr.Author.String()
		if author == "" || author == "?" {
			c.status, c.isErr = tAuthorUnknown.In(c.lang), true
			return
		}
		c.fAuthor = author // the filter's value: drawn through termsafe.Visible
	case it.kind == itemTheirs:
		c.status, c.isErr = tAuthorUnknown.In(c.lang), true
		return
	case it.kind == itemChange, it.kind == itemPlanned, it.kind == itemMine:
		c.fAuthor = readmodel.AuthorMe
	default:
		c.setStatus(tAuthorNone.In(c.lang))
		return
	}
	c.refilter()
}

// refilter puts the cursor on the first row after the filters changed (design.md 1.3).
func (c *CrossModel) refilter() {
	c.cursor, c.selKey, c.backPath = 0, "", nil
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
