package tui

import (
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's sections: a tree of headed sections the rows are in, each folded
// or open (openspec/changes/cross-organize/design.md 1 章).

// The sections' ids, in the view's order (design.md 1.1).
const (
	secChanges = "changes"
	secRepos   = "repos"
	secPlanned = "planned"
	secOthers  = "others"
	secDirect  = "others/direct"
	secTeam    = "others/team"
	secNone    = "others/none"
)

// allSections are the ids of the sections the view may have.
var allSections = []string{secChanges, secRepos, secPlanned, secOthers, secDirect, secTeam, secNone}

// foldedAtFirst are the sections folded when the view opens (design.md 1.1).
func foldedAtFirst() map[string]bool { return map[string]bool{secNone: true} }

// crossSection is a headed part of the view's body.
type crossSection struct {
	id    string
	count int // the rows in it, shown after the heading when more than 0; -1: not known
	// total is the rows it has without the filters: while filtering, the heading shows
	// "count / total" (design.md 1.2).
	total int
	extra string // shown after the count
	lines []crossLine
	its   []crossItem // the rows of lines, by crossLine.item
	kids  []*crossSection
	tail  []crossLine // lines after the kids
	tIts  []crossItem
}

// add puts a line in the section; it (if not nil) is a row the cursor can be on.
func (s *crossSection) add(text string, it *crossItem) {
	s.lines, s.its = addLine(s.lines, s.its, text, it)
}

// addTail puts a line after the section's kids.
func (s *crossSection) addTail(text string, it *crossItem) {
	s.tail, s.tIts = addLine(s.tail, s.tIts, text, it)
}

func addLine(lines []crossLine, its []crossItem, text string, it *crossItem) ([]crossLine, []crossItem) {
	if it == nil {
		return append(lines, crossLine{text: text, item: -1}), its
	}
	its = append(its, *it)
	return append(lines, crossLine{text: text, item: len(its) - 1}), its
}

// rows is how many rows the section has itself.
func (s *crossSection) rows() int { return len(s.its) + len(s.tIts) }

// sectionKey is the key of a section's heading row.
func sectionKey(id string) string { return "h\x00" + id }

// putSections adds the headings of secs and, of those open, their lines and kids. path is
// the ids of the sections secs are in.
func (c *CrossModel) putSections(secs []*crossSection, path []string, add func(string, *crossItem)) {
	on := c.crossFilter().Active()
	for _, s := range secs {
		mark := "▾"
		if c.folded[s.id] {
			mark = "▸"
		}
		head := " " + strings.Repeat("  ", len(path)) + mark + " " + sectionTitles[s.id].In(c.lang)
		switch {
		case on && s.total > 0:
			head += " " + itoa(max(s.count, 0)) + " / " + itoa(s.total)
		case s.count > 0: // a section of notes only (no rows) shows no count
			head += " " + itoa(s.count)
		}
		add(head+s.extra, &crossItem{kind: itemSection, sec: s.id, path: slices.Clone(path)})
		if c.folded[s.id] {
			continue
		}
		in := append(slices.Clone(path), s.id)
		put := func(lines []crossLine, its []crossItem) {
			for _, l := range lines {
				if l.item < 0 {
					add(l.text, nil)
					continue
				}
				it := its[l.item]
				it.path = in
				add(l.text, &it)
			}
		}
		put(s.lines, s.its)
		c.putSections(s.kids, in, add)
		put(s.tail, s.tIts)
	}
}

// sectionIDs are the ids of secs and of all their kids, folded or not.
func sectionIDs(secs []*crossSection) []string {
	var ids []string
	for _, s := range secs {
		ids = append(ids, s.id)
		ids = append(ids, sectionIDs(s.kids)...)
	}
	return ids
}

// firstRow is the first row that is not a heading (design.md 1.3); with none, the first.
func firstRow(items []crossItem) int {
	for i, it := range items {
		if it.kind != itemSection {
			return i
		}
	}
	return 0
}

// lastRow is the last row that is not a heading, as home goes to the first (G and end keep
// going to the row to enter); with none, the last.
func lastRow(items []crossItem) int {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].kind != itemSection {
			return i
		}
	}
	return len(items) - 1
}

// fold is enter on a heading (all false) and z: the heading's section is folded or opened,
// and on a row the innermost section it is in is folded. Z (all) folds every section when
// one is open, else opens them all. The cursor's row, hidden, gives way to the outermost
// folded heading it is under (design.md 1.3).
func (c *CrossModel) fold(items []crossItem, all bool) {
	var it *crossItem
	if c.cursor >= 0 && c.cursor < len(items) {
		it = &items[c.cursor]
	}
	switch {
	case all:
		// Whether one is open is of the sections shown; all of them fold or open, those not
		// shown yet too (others/none before the others' pull requests are read).
		ids := sectionIDs(c.sections(max(c.width, 20)))
		open := false
		for _, id := range ids {
			open = open || !c.folded[id]
		}
		for _, id := range append(ids, allSections...) {
			c.folded[id] = open
		}
	case it == nil:
		return
	case it.kind == itemSection:
		c.folded[it.sec] = !c.folded[it.sec]
	case len(it.path) > 0:
		c.folded[it.path[len(it.path)-1]] = true
	default:
		return
	}
	if it != nil {
		c.selKey = it.key()
		for _, id := range it.path {
			if c.folded[id] {
				c.selKey = sectionKey(id)
				break
			}
		}
	}
	c.clamp()
}

// crossFilter is the view's filters (design.md 2 章).
func (c *CrossModel) crossFilter() readmodel.CrossFilter {
	return readmodel.CrossFilter{Repo: c.fRepo, Author: c.fAuthor, Text: c.filter}
}

// viewer is the token's login, known once the others' pull requests were read.
func (c *CrossModel) viewer() string {
	if c.others == nil {
		return ""
	}
	return c.others.Viewer
}

// matcher tells the rows that pass the view's filters.
func (c *CrossModel) matcher() readmodel.CrossMatch {
	return readmodel.FilterCross(c.crossFilter(), c.viewer())
}

// sections is the tree of the view's sections, of the rows that pass the filters. While
// filtering, a section with no row that passes is not shown (design.md 1.2).
func (c *CrossModel) sections(w int) []*crossSection {
	m := c.matcher()
	on := c.crossFilter().Active()
	now := c.opt.Now()
	nw := c.nameWidth()
	notes := c.syncNotes()
	var out []*crossSection

	// The own changes.
	ch := &crossSection{id: secChanges, total: len(c.changeRows(nil))}
	for _, row := range c.changeRows(&m) {
		row := row
		ch.add(c.changeLine(row, now, nw, w, notes), &crossItem{kind: itemChange, repo: row.Repo, row: &row})
	}
	if len(ch.lines) > 0 {
		ch.count = ch.rows()
		out = append(out, ch)
	}

	// The repositories without changes shown, and those with more.
	rs := &crossSection{id: secRepos}
	for _, r := range c.reg.Repos {
		name := termsafe.Visible(r.Name)
		cr, read := c.repos[r.Name]
		note := notes[r.Name+"\x00"]
		var text string
		var it *crossItem
		switch {
		case !read:
			text, it = "  "+fit(name, nw)+" "+stDim.Render("読んでいます…"), &crossItem{kind: itemStatus, repo: r.Name}
		case cr.Status != readmodel.CrossOK:
			cr := cr
			text = "  " + fit(name, nw) + " " + cr.Reason + c.stale(cr, now) + c.noteText(note, now)
			it = &crossItem{kind: itemStatus, repo: r.Name, cr: &cr}
		case len(cr.Rows) == 0:
			cr := cr
			text = "  " + fit(name, nw) + " " + stDim.Render("変更なし") + c.stale(cr, now) + c.noteText(note, now)
			it = &crossItem{kind: itemStatus, repo: r.Name, cr: &cr}
		case cr.More > 0:
			cr := cr
			text = "  " + fit(name, nw) + " " + stDim.Render(name+": ほか "+countWord(cr.More)+" 件 (enter で "+name+" を開く)")
			it = &crossItem{kind: itemMore, repo: r.Name, cr: &cr}
		case note.Text != "":
			text = "  " + fit(name, nw) + " " + c.noteText(note, now)
		default:
			continue
		}
		if it != nil {
			rs.total++
		}
		if m.Repo(r.Name) {
			rs.add(text, it)
		}
	}
	if len(rs.lines) > 0 && (!on || rs.rows() > 0) {
		rs.count = rs.rows()
		out = append(out, rs)
	}

	if p := c.plannedSection(m, on, nw, w); p != nil {
		out = append(out, p)
	}
	if o := c.othersSection(m, on, now, nw, w); o != nil {
		out = append(out, o)
	}
	return out
}

// othersSection is the section of the other people's open pull requests (#15 design.md
// 6 章): shown even with no rows, to tell why; while filtering (on), only with rows that
// pass (nil when none).
func (c *CrossModel) othersSection(m readmodel.CrossMatch, on bool, now time.Time, nw, w int) *crossSection {
	s := &crossSection{id: secOthers, count: -1}
	switch {
	case c.othBusy:
		s.extra = "  (読んでいます…)"
	case c.others != nil:
		s.extra = "  (GitHub から " + ago(now, c.others.ReadAt) + ")"
	}
	if c.othErr != "" {
		s.add(stWarn.Render(" GitHub から読めません: "+c.othErr), nil)
	}
	o := c.others
	if o == nil {
		if on {
			return nil
		}
		if c.othErr == "" && !c.othBusy {
			s.add(stDim.Render("  g で GitHub から読みます"), nil)
		}
		return s
	}
	if o.TeamNote != "" {
		s.add(stWarn.Render(" "+o.TeamNote), nil)
	}
	if len(o.PRs) == 0 {
		s.add("  ほかの人の開いている PR はありません", nil)
	}
	groups := []struct {
		id, ask, note string
		more          int
	}{
		{secDirect, "direct", o.DirectNote, o.DirectMore},
		{secTeam, "team", "", o.TeamMore},
		{secNone, "none", "", 0},
	}
	if o.TeamNote != "" {
		groups[1].note = "確かめられません"
	}
	for _, g := range groups {
		k := &crossSection{id: g.id}
		for _, p := range o.PRs {
			if p.Ask != g.ask {
				continue
			}
			k.total++
			if m.Other(p) {
				p := p
				k.add(c.otherLine(p, now, nw, w), &crossItem{kind: itemOther, repo: p.Repo, pr: &p})
			}
		}
		if k.total == 0 && g.note == "" && g.more == 0 || on && k.rows() == 0 {
			continue
		}
		k.count = k.rows()
		if g.note != "" {
			k.extra = "  " + stWarn.Render(g.note)
		}
		if g.more > 0 {
			k.add(stDim.Render("   ほか "+countWord(g.more)+" 件 (依頼が多いため、一部だけ出しています)"), nil)
		}
		s.kids = append(s.kids, k)
	}
	if on && len(s.kids) == 0 {
		return nil
	}
	for _, n := range o.Notes {
		if c.fRepo == "" || n.Repo == c.fRepo {
			s.addTail(stDim.Render("   "+n.Repo+": "+n.Text), nil)
		}
	}
	return s
}
