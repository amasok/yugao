package tui

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's sections: a tree of headed sections the rows are in, each folded
// or open (openspec/changes/archive/2026-12-10-cross-organize/design.md 1 章).

// The sections' ids, in the view's order (design.md 1.1).
const (
	secChanges     = "changes"
	secRepos       = "repos"
	secMine        = "minepr"
	secPlanned     = "planned"
	secOthers      = "others"
	secDirect      = "others/direct"
	secTeam        = "others/team"
	secTeamUnknown = "others/team/?"
	secNone        = "others/none"
)

// maxTeamSubheadings is the most team subheadings shown in one reading (design-read.md 6 章).
const maxTeamSubheadings = 50

// allSections are the ids of the sections the view may have.
var allSections = []string{secChanges, secRepos, secMine, secPlanned, secOthers, secDirect, secTeam, secNone}

// foldedAtFirst are the sections folded when the view opens (design.md 1.1).
func foldedAtFirst() map[string]bool { return map[string]bool{secNone: true} }

// crossSection is a headed part of the view's body.
type crossSection struct {
	id    string
	title string // optional dynamic heading (for team subheadings); else sectionTitles[id]
	count int    // the rows in it, shown after the heading when more than 0; -1: not known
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
	on := c.filterOn()
	folded := c.foldState()
	for _, s := range secs {
		mark := "▾"
		if folded[s.id] {
			mark = "▸"
		}
		title := s.title
		if title == "" {
			title = sectionTitles[s.id].In(c.lang)
		}
		head := " " + strings.Repeat("  ", len(path)) + mark + " " + title
		switch {
		case on && s.total > 0:
			head += " " + itoa(max(s.count, 0)) + " / " + itoa(s.total)
		case s.count > 0: // a section of notes only (no rows) shows no count
			head += " " + itoa(s.count)
		}
		add(head+s.extra, &crossItem{kind: itemSection, sec: s.id, path: slices.Clone(path)})
		if folded[s.id] {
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
	folded := c.foldState()
	switch {
	case all:
		// Whether one is open is of the sections shown; all of them fold or open, those not
		// shown yet too (others/none before the others' pull requests are read).
		ids := sectionIDs(c.sections(max(c.width, 20)))
		open := false
		for _, id := range ids {
			open = open || !folded[id]
		}
		for _, id := range append(ids, allSections...) {
			folded[id] = open
		}
	case it == nil:
		return
	case it.kind == itemSection:
		folded[it.sec] = !folded[it.sec]
	case len(it.path) > 0:
		folded[it.path[len(it.path)-1]] = true
	default:
		return
	}
	if it != nil {
		c.selKey = it.key()
		for _, id := range it.path {
			if folded[id] {
				c.selKey = sectionKey(id)
				break
			}
		}
	}
	c.clamp()
}

// crossFilter is the view's filters (design.md 2 章).
func (c *CrossModel) crossFilter() readmodel.CrossFilter {
	return readmodel.CrossFilter{Repo: c.fRepo, Author: c.fAuthor, Text: c.filter, Labels: c.repoLabels()}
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

// sections is the tree of the sections of the page shown (sectionsFor).
func (c *CrossModel) sections(w int) []*crossSection {
	key := ""
	if c.page == pageRepo {
		key = c.pageKey
	}
	return c.sectionsFor(key, w)
}

// sectionsFor is the tree of the view's sections, of the rows that pass the filters. While
// filtering, a section with no row that passes is not shown (design.md 1.2). With key, the
// sections of screen 2 of that registered repository (openspec/changes/archive/2026-12-15-cross-repo-first
// design.md 3.1): no section of the repositories' states (its state row is above them,
// cross_repo.go), no column of the repositories' names, and the other people's pull
// requests under review that GitHub's list does not have at the end of theirs.
func (c *CrossModel) sectionsFor(key string, w int) []*crossSection {
	m := c.matcher()
	if key != "" {
		f := c.crossFilter()
		f.Repo = key
		m = readmodel.FilterCross(f, c.viewer())
	}
	on := c.filterOn()
	now := c.opt.Now()
	labels := c.repoLabels()
	nw := c.nameWidth(labels, w)
	if key != "" {
		nw = 0
	}
	notes := c.syncNotes()
	var out []*crossSection

	// The own changes.
	var all *readmodel.CrossMatch // the rows without the filters: of key's repository only on screen 2
	if key != "" {
		only := readmodel.FilterCross(readmodel.CrossFilter{Repo: key, Labels: labels}, c.viewer())
		all = &only
	}
	ch := &crossSection{id: secChanges, total: len(c.changeRows(all))}
	for _, row := range c.changeRows(&m) {
		row := row
		ch.add(c.changeLine(row, now, nw, w, notes, labels), &crossItem{kind: itemChange, repo: row.RepoKey(), row: &row})
	}
	if len(ch.lines) > 0 {
		ch.count = ch.rows()
		out = append(out, ch)
	}

	// The repositories without changes shown, and those with more (not on screen 2).
	rs := &crossSection{id: secRepos}
	for _, r := range c.reg.Repos {
		if key != "" {
			break
		}
		rk := r.RepoKey()
		label := labels[rk]
		if label == "" {
			label = termsafe.Visible(r.Name)
		}
		cr, read := c.repos[rk]
		note := notes[rk+"\x00"]
		var text string
		var it *crossItem
		bare := c.bareMark(cr)
		switch {
		case !read:
			text, it = "  "+fit(label, nw)+" "+stDim.Render("読んでいます…"), &crossItem{kind: itemStatus, repo: rk}
		case cr.Status == readmodel.CrossMissing:
			cr := cr
			text = "  " + fit(label, nw) + " " + tCrossMissing.In(c.lang) + c.noteText(note, now)
			it = &crossItem{kind: itemStatus, repo: rk, cr: &cr}
		case cr.Status != readmodel.CrossOK:
			cr := cr
			body := cr.Reason.String()
			if bare != "" {
				body = bare + "  " + body
			}
			text = "  " + fit(label, nw) + " " + body + c.stale(cr, now) + c.noteText(note, now)
			it = &crossItem{kind: itemStatus, repo: rk, cr: &cr}
		case len(cr.Rows) == 0:
			cr := cr
			status := "変更なし"
			if bare != "" {
				status = bare + "  " + status
			}
			text = "  " + fit(label, nw) + " " + stDim.Render(status) + c.stale(cr, now) + c.noteText(note, now)
			it = &crossItem{kind: itemStatus, repo: rk, cr: &cr}
		case cr.More > 0:
			cr := cr
			msg := label + ": ほか " + countWord(cr.More) + " 件 (enter で " + label + " を開く)"
			if bare != "" {
				msg = bare + "  " + msg
			}
			text = "  " + fit(label, nw) + " " + stDim.Render(msg)
			it = &crossItem{kind: itemMore, repo: rk, cr: &cr}
		case note.Text != "":
			text = "  " + fit(label, nw) + " " + c.noteText(note, now)
		default:
			continue
		}
		if it != nil {
			rs.total++
		}
		if m.RepoByKey(rk, r.Name) {
			rs.add(text, it)
		}
	}
	if len(rs.lines) > 0 && (!on || rs.rows() > 0) {
		rs.count = rs.rows()
		out = append(out, rs)
	}

	mineRows, mineNotes, planned := c.mineRows()
	others := c.others
	if key != "" {
		// Screen 2's sections count only its repository's rows, with the filters or not.
		mineRows, mineNotes, planned, others = scopeMine(mineRows, key), scopeNotes(mineNotes, key), scopePlanned(planned, key), scopeOthers(others, key)
	}
	if ms := c.mineSection(mineRows, mineNotes, m, on, now, nw, w, labels); ms != nil {
		out = append(out, ms)
	}
	if p := c.plannedSection(planned, m, on, nw, w, labels); p != nil {
		out = append(out, p)
	}
	o := c.othersSection(others, m, on, now, nw, w, labels)
	if key != "" {
		o = c.withTheirs(o, key, m, w)
	}
	if o != nil {
		out = append(out, o)
	}
	return out
}

// othersSection is the section of the other people's open pull requests (#15 design.md
// 6 章): shown even with no rows, to tell why; while filtering (on), only with rows that
// pass (nil when none).
func (c *CrossModel) othersSection(o *readmodel.Others, m readmodel.CrossMatch, on bool, now time.Time, nw, w int, labels map[string]string) *crossSection {
	s := &crossSection{id: secOthers, count: -1}
	switch {
	case c.othBusy:
		s.extra = "  (読んでいます…)"
	case o != nil:
		s.extra = "  (GitHub から " + ago(now, o.ReadAt) + ")"
	}
	if c.othErr != "" {
		s.add(stWarn.Render(" GitHub から読めません: "+c.othErr), nil)
	}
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
	for _, g := range groups {
		if g.id == secTeam {
			if k := c.teamSection(o, m, on, now, nw, w, labels); k != nil {
				s.kids = append(s.kids, k)
			}
			continue
		}
		k := &crossSection{id: g.id}
		for _, p := range o.PRs {
			if p.Ask != g.ask {
				continue
			}
			k.total++
			if m.Other(p) {
				p := p
				k.add(c.otherLine(p, now, nw, w, true, nil, labels), &crossItem{kind: itemOther, repo: p.RepoKey(), pr: &p})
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
		if c.fRepo == "" || n.RepoKey() == c.fRepo {
			s.addTail(stDim.Render("   "+labelOf(labels, n.RepoKey(), n.Repo)+": "+n.Text.String()), nil)
		}
	}
	return s
}

var teamHeadingRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)

func validTeamHeading(s string) bool {
	return s != "" && oneLine(s) == s && termsafe.Visible(s) == s && teamHeadingRe.MatchString(s)
}

func teamSubheadingID(team string) string { return secTeam + "/" + team }

func plusSlug(team string) string {
	if _, slug, ok := strings.Cut(team, "/"); ok {
		return "+" + termsafe.Visible(slug)
	}
	return "+" + termsafe.Visible(team)
}

type teamPlan struct {
	prs     []readmodel.OtherPR
	teams   []string   // sorted, up to maxTeamSubheadings
	matched [][]string // per-PR sorted teams in teams (empty -> unknown bucket)
}

func planTeamSubheadings(prs []readmodel.OtherPR) teamPlan {
	var teamPRs []readmodel.OtherPR
	for _, p := range prs {
		if p.Ask == "team" {
			teamPRs = append(teamPRs, p)
		}
	}
	if len(teamPRs) == 0 {
		return teamPlan{}
	}
	teamSet := map[string]bool{}
	cands := make([][]string, len(teamPRs))
	for i, p := range teamPRs {
		src := p.Teams
		if p.TeamsKnown {
			src = p.ViewerTeams
		}
		seen := map[string]bool{}
		for _, x := range src {
			t := x.String() // a key of the sections (validTeamHeading checks its form)
			if !validTeamHeading(t) || seen[t] {
				continue
			}
			seen[t] = true
			cands[i] = append(cands[i], t)
			teamSet[t] = true
		}
	}
	teams := make([]string, 0, len(teamSet))
	for t := range teamSet {
		teams = append(teams, t)
	}
	slices.Sort(teams)
	if len(teams) > maxTeamSubheadings {
		teams = teams[:maxTeamSubheadings]
	}
	allowed := map[string]bool{}
	for _, t := range teams {
		allowed[t] = true
	}
	matched := make([][]string, len(teamPRs))
	for i := range teamPRs {
		for _, t := range cands[i] {
			if allowed[t] {
				matched[i] = append(matched[i], t)
			}
		}
		slices.Sort(matched[i])
	}
	return teamPlan{prs: teamPRs, teams: teams, matched: matched}
}

// teamSubheadingIDs are the team subheading section ids present in o (without filters).
func teamSubheadingIDs(o *readmodel.Others) map[string]bool {
	keep := map[string]bool{}
	if o == nil {
		return keep
	}
	plan := planTeamSubheadings(o.PRs)
	for _, t := range plan.teams {
		keep[teamSubheadingID(t)] = true
	}
	for _, m := range plan.matched {
		if len(m) == 0 {
			keep[secTeamUnknown] = true
			break
		}
	}
	return keep
}

// pruneFoldedTeams drops folded state of team subheadings that disappeared when others
// were read again (design.md 1.3).
func (c *CrossModel) pruneFoldedTeams(o *readmodel.Others) {
	keep := teamSubheadingIDs(o)
	prefix := secTeam + "/"
	for _, folded := range []map[string]bool{c.folded, c.foldedRepo} {
		for id := range folded {
			if strings.HasPrefix(id, prefix) && !keep[id] {
				delete(folded, id)
			}
		}
	}
}

// teamSection builds "チームに依頼" with per-team subheadings (design.md 5 章). A PR in
// multiple teams appears in each subheading with +slug extras, and is counted once in the
// parent section's count.
func (c *CrossModel) teamSection(o *readmodel.Others, m readmodel.CrossMatch, on bool, now time.Time, nw, w int, labels map[string]string) *crossSection {
	plan := planTeamSubheadings(o.PRs)
	k := &crossSection{id: secTeam, total: len(plan.prs)}
	if len(plan.prs) == 0 {
		if on || (o.TeamNote == "" && o.TeamMore == 0) {
			return nil
		}
		if o.TeamNote != "" {
			k.extra = "  " + stWarn.Render(tTeamCannotConfirm.In(c.lang))
		}
		if o.TeamMore > 0 {
			k.addTail(stDim.Render("   ほか "+countWord(o.TeamMore)+" 件 (依頼が多いため、一部だけ出しています)"), nil)
		}
		return k
	}

	byTeam := map[string]*crossSection{}
	for _, t := range plan.teams {
		byTeam[t] = &crossSection{id: teamSubheadingID(t), title: termsafe.Visible(t)}
	}
	unk := &crossSection{id: secTeamUnknown}

	ownerOfRepo := map[string]string{}
	for _, r := range c.reg.Repos {
		if owner, _, ok := strings.Cut(r.GitHub, "/"); ok {
			if safe := termsafe.Visible(oneLine(owner)); safe != "" {
				ownerOfRepo[r.RepoKey()] = safe
			}
		}
	}
	unknownOwner := false
	seenOwner := map[string]bool{}
	var unknownOwners []string

	matchedCount := 0
	for i, p := range plan.prs {
		passes := m.Other(p)
		if passes {
			matchedCount++
			if !p.TeamsKnown {
				unknownOwner = true
				if ow := ownerOfRepo[p.RepoKey()]; ow != "" && !seenOwner[strings.ToLower(ow)] {
					seenOwner[strings.ToLower(ow)] = true
					unknownOwners = append(unknownOwners, ow)
				}
			}
		}
		matched := plan.matched[i]
		if len(matched) == 0 {
			unk.total++
			if passes {
				p := p
				unk.add(c.otherLine(p, now, nw, w, false, nil, labels), &crossItem{kind: itemOther, repo: p.RepoKey(), pr: &p})
			}
			continue
		}
		for idx, t := range matched {
			sub := byTeam[t]
			sub.total++
			if !passes {
				continue
			}
			var extra []string
			for j, other := range matched {
				if j != idx {
					extra = append(extra, plusSlug(other))
				}
			}
			p := p
			sub.add(c.otherLine(p, now, nw, w, false, extra, labels), &crossItem{kind: itemOther, repo: p.RepoKey(), pr: &p, team: t})
		}
	}

	if on && matchedCount == 0 {
		return nil
	}
	for _, t := range plan.teams {
		sub := byTeam[t]
		sub.count = sub.rows()
		if sub.total == 0 || (on && sub.count == 0) {
			continue
		}
		k.kids = append(k.kids, sub)
	}
	if unk.total > 0 && (!on || unk.rows() > 0) {
		unk.count = unk.rows()
		k.kids = append(k.kids, unk)
	}

	k.count = matchedCount
	slices.Sort(unknownOwners)
	switch {
	case o.TeamNote != "":
		k.extra = "  " + stWarn.Render(tTeamCannotConfirm.In(c.lang))
	case len(unknownOwners) > 0:
		k.extra = "  " + stWarn.Render(tTeamAllShownOwners.F(c.lang, strings.Join(unknownOwners, ", ")))
	case unknownOwner:
		k.extra = "  " + stWarn.Render(tTeamAllShown.In(c.lang))
	}
	if o.TeamMore > 0 {
		k.addTail(stDim.Render("   ほか "+countWord(o.TeamMore)+" 件 (依頼が多いため、一部だけ出しています)"), nil)
	}
	return k
}
