package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

// Screen 2 of the cross-repo view, the screen of one repository's pull requests and
// changes (openspec/changes/archive/2026-12-15-cross-repo-first design.md 3 章): the sections of the summary
// (sectionsFor with the repository's key: no column of the names, no section of the
// repositories' states), a state row above them (3.2), the other people's pull requests
// under review that GitHub's list does not have, and a last row that opens the
// repository's list. Its sections are folded apart from the summary's (foldedRepo). The
// texts are in cross_repos_text.go.

// nameCol is the column of a row's repository name nw wide and a space; none when nw is
// 0 (screen 2).
func nameCol(label string, nw int) string {
	if nw <= 0 {
		return ""
	}
	return fit(label, nw) + " "
}

// foldState is the folded sections of the page shown: screen 2 has its own, one for every
// repository (design.md 1 章).
func (c *CrossModel) foldState() map[string]bool {
	if c.page == pageRepo {
		return c.foldedRepo
	}
	return c.folded
}

// filterOn reports whether a filter the user chose is on: screen 2's repository is not
// one.
func (c *CrossModel) filterOn() bool {
	f := c.crossFilter()
	if c.page == pageRepo {
		f.Repo = ""
	}
	return f.Active()
}

// scopeMine are the rows of the repository key.
func scopeMine(rows []readmodel.MinePR, key string) []readmodel.MinePR {
	var out []readmodel.MinePR
	for _, r := range rows {
		if r.RepoKey() == key {
			out = append(out, r)
		}
	}
	return out
}

// scopeNotes are the notes of the repository key (and those of no repository).
func scopeNotes(notes []readmodel.RepoNote, key string) []readmodel.RepoNote {
	var out []readmodel.RepoNote
	for _, n := range notes {
		if n.Repo == "" && n.Key == "" || n.RepoKey() == key {
			out = append(out, n)
		}
	}
	return out
}

// scopePlanned is p with the rows and notes of the repository key only.
func scopePlanned(p *readmodel.StatusPlanned, key string) *readmodel.StatusPlanned {
	if p == nil {
		return nil
	}
	s := *p
	s.Rows, s.Notes = nil, nil
	for _, r := range p.Rows {
		if r.RepoKey() == key {
			s.Rows = append(s.Rows, r)
		}
	}
	for _, n := range p.Notes {
		if n.RepoKey() == key {
			s.Notes = append(s.Notes, n)
		}
	}
	return &s
}

// scopeOthers is o with the pull requests and notes of the repository key only.
func scopeOthers(o *readmodel.Others, key string) *readmodel.Others {
	if o == nil {
		return nil
	}
	s := *o
	s.PRs, s.Notes = nil, nil
	for _, p := range o.PRs {
		if p.RepoKey() == key {
			s.PRs = append(s.PRs, p)
		}
	}
	for _, n := range o.Notes {
		if n.RepoKey() == key {
			s.Notes = append(s.Notes, n)
		}
	}
	return &s
}

// theirsFetch reports whether GitHub had a newer head of pull request number of the
// registered repository key under review, as its store was last read (新しい push).
func (c *CrossModel) theirsFetch(key string, number int) bool {
	if r, ok := c.repos[key]; ok {
		return r.TheirsFetch[number]
	}
	return false
}

// summaryOf is the counts of the registered repository key.
func (c *CrossModel) summaryOf(key string) (readmodel.RepoSummary, bool) {
	for _, s := range c.summaries() {
		if s.Key == key {
			return s, true
		}
	}
	return readmodel.RepoSummary{}, false
}

// othersListFull reports whether GitHub's list of the open pull requests of the
// registered repository key was read whole: read, without a reason it could not be, and
// none beyond the bounds (design.md 3.1).
func (c *CrossModel) othersListFull(key string) bool {
	o := c.others
	if o == nil || c.othErr != "" || o.DirectMore > 0 || o.TeamMore > 0 {
		return false
	}
	s, ok := c.summaryOf(key)
	return ok && s.Asks != nil
}

// withTheirs puts at the end of the section of the other people's pull requests o those
// under review in the repository key that GitHub's list does not have (design.md 3.1),
// those m passes; o made when there was none to show.
func (c *CrossModel) withTheirs(o *crossSection, key string, m readmodel.CrossMatch, w int) *crossSection {
	cr, ok := c.repos[key]
	if !ok || len(cr.TheirsOpen) == 0 {
		return o
	}
	listed := map[int]bool{}
	if c.others != nil {
		for _, p := range c.others.PRs {
			if p.RepoKey() == key {
				listed[p.Number] = true
			}
		}
	}
	full := c.othersListFull(key)
	type row struct {
		text string
		th   readmodel.TheirsRow
	}
	var rows []row
	for _, t := range cr.TheirsOpen {
		if listed[t.Number] || !m.Other(readmodel.OtherPR{Key: key, Repo: cr.Name, Number: t.Number, Title: t.Title}) {
			continue
		}
		rows = append(rows, row{c.theirsLine(key, t, full, w), t})
	}
	if len(rows) == 0 {
		return o
	}
	if o == nil {
		o = &crossSection{id: secOthers, count: -1}
	}
	tail, its := o.tail, o.tIts
	o.tail, o.tIts = nil, nil
	for _, r := range rows {
		th := r.th
		o.addTail(r.text, &crossItem{kind: itemTheirs, repo: key, th: &th})
	}
	for _, l := range tail {
		if l.item < 0 {
			o.addTail(l.text, nil)
			continue
		}
		it := its[l.item]
		o.addTail(l.text, &it)
	}
	return o
}

// theirsLine is the row of another person's pull request under review that GitHub's list
// does not have: "  #41    Fix parser    ▸ レビュー中  返事あり 1  (GitHub の一覧にありません)".
func (c *CrossModel) theirsLine(key string, t readmodel.TheirsRow, full bool, w int) string {
	tags := []string{"▸ レビュー中"}
	if n := c.theirsAwaiting(key, t.Number); n > 0 {
		tags = append(tags, "返事あり "+countWord(n))
	}
	if c.theirsFetch(key, t.Number) {
		tags = append(tags, tTheirsNewPush.In(c.lang))
	}
	if full {
		tags = append(tags, stDim.Render(tTheirsNotListed.In(c.lang)))
	} else {
		tags = append(tags, stDim.Render(tTheirsUnread.In(c.lang)))
	}
	// The title as wide as the others' rows give it, the tags after it.
	tw := min(max(w-2-7-1-56, 12), 40)
	return cut("  "+fit("#"+itoa(t.Number), 7)+fit(oneLine(t.Title.String()), tw)+" "+strings.Join(tags, "  "), w)
}

// repoTop adds screen 2's lines above its sections: the state row of the repository key
// when its store is not there to read (design.md 3.2; a bare repository has none, 3.3),
// and the note of its sync.
func (c *CrossModel) repoTop(key string, w int, add func(string, *crossItem)) {
	now := c.opt.Now()
	cr, read := c.repos[key]
	var text string
	switch {
	case !read:
		text = stDim.Render(tRowLoading.In(c.lang))
	case cr.Status == readmodel.CrossOK:
	case cr.Bare:
		// No state row: the store is dealt with once the worktree is chosen (design.md
		// 3.3); what it is, said above the sections.
		why := oneLine(cr.Reason.String())
		if why == "" {
			why = tStateUnreadable.In(c.lang)
		}
		add(cut("  "+stDim.Render(c.bareMark(cr)+"  "+why), w), nil)
	case cr.Status == readmodel.CrossNoData:
		text = tStateNoData.In(c.lang)
	case cr.Status == readmodel.CrossMissing:
		text = tStateMissing.In(c.lang)
	case cr.Status == readmodel.CrossOlder:
		text = tStateOlder.In(c.lang)
	case cr.Status == readmodel.CrossNewer:
		text = tStateNewer.In(c.lang)
	default: // unreadable: why
		text = oneLine(cr.Reason.String())
		if text == "" {
			text = tStateUnreadable.In(c.lang)
		}
	}
	if text != "" {
		it := &crossItem{kind: itemState, repo: key}
		if read {
			cr := cr
			it.cr = &cr
		}
		add(cut("  "+text+c.stale(cr, now), w), it)
	}
	if n := c.noteText(c.syncNotes()[key+"\x00"], now); n != "" {
		add(cut(" "+n, w), nil)
	}
}

// repoBottom adds screen 2's last row: every change of the repository key, in its list
// (design.md 3.1), with how many there are beyond those shown.
func (c *CrossModel) repoBottom(key string, w int, add func(string, *crossItem)) {
	cr, read := c.repos[key]
	// A bare repository's whatever its store: the worktree chosen deals with it (3.3).
	if !read || cr.Status != readmodel.CrossOK && !cr.Bare {
		return
	}
	text := "  " + tRepoAll.In(c.lang)
	if cr.More > 0 {
		text += stDim.Render(tRepoAllMore.F(c.lang, countWord(cr.More)))
	}
	cr2 := cr
	add(cut(text, w), &crossItem{kind: itemAll, repo: key, cr: &cr2})
}

// repoHeader is screen 2's heading: the crumb, and on the right the repository's counts
// and when GitHub was read (design.md 3.1).
func (c *CrossModel) repoHeader(key string, w int) string {
	label, gh := c.repoLabel(key, ""), c.githubOf(key)
	title := tRepoTitle.F(c.lang, label)
	if gh != "" && !strings.EqualFold(gh, label) {
		title = tRepoTitleGH.F(c.lang, label, gh)
	}
	if done, total := c.syncProgress(); c.syncBusy {
		title += tReposSyncing.F(c.lang, done, total)
	}
	var parts []string
	if s, ok := c.summaryOf(key); ok {
		if n := addCount(s.User, s.TheirsUser); n > 0 {
			parts = append(parts, tReposSumYou.F(c.lang, countWord(n)))
		}
		if s.Asks != nil && *s.Asks > 0 && c.othErr == "" {
			parts = append(parts, tReposSumAsks.F(c.lang, countWord(*s.Asks)))
		}
		if s.Answered > 0 {
			parts = append(parts, tReposSumAns.F(c.lang, countWord(s.Answered)))
		}
	}
	right := strings.Join(parts, " ・ ")
	var gtext string
	switch {
	case c.othErr != "":
		gtext = tReposGHErr.F(c.lang, c.othErr)
	case c.others == nil && c.othBusy:
		gtext = tReposGHBusy.In(c.lang)
	case c.others == nil:
		gtext = tReposGHUnread.In(c.lang)
	default:
		gtext = tRepoGHAgo.F(c.lang, ago(c.opt.Now(), c.others.ReadAt))
	}
	if right != "" {
		right += "   "
	}
	right += gtext
	if rw := ansi.StringWidth(right); w-1-rw-1 >= 24 && ansi.StringWidth(title)+rw+1 > w-1 {
		title = cut(title, w-1-rw-1)
	}
	return spread(title, cut(right, max(w-1-ansi.StringWidth(title)-1, 0)), w-1)
}

// repoPageKey is a key screen 2 has its own way with (design.md 3.1); ok false for the
// keys it shares with the summary.
func (c *CrossModel) repoPageKey(s string) (cmd tea.Cmd, ok bool) {
	if c.isHere(c.pageKey) && !c.hereReg {
		if cmd, ok := c.hereKey(s); ok {
			return cmd, true
		}
	}
	switch s {
	case "r":
		c.setStatus(tRepoNoR.In(c.lang))
	case "a", "P":
		c.setStatus(tRepoUseScreen1.In(c.lang))
	case "x":
		if c.reg.Refused != "" {
			c.status, c.isErr = c.reg.Refused, true
			return nil, true
		}
		return c.askUnregister(c.pageKey), true
	case "p":
		return c.askRepoPlace(c.pageKey), true
	case "esc":
		// The filters typed and u go first; then back to screen 1.
		if c.filter != "" || c.fAuthor != "" {
			c.filter, c.fAuthor = "", ""
			c.refilter()
			return nil, true
		}
		c.toPage(pageRepos, "")
	default:
		return nil, false
	}
	return nil, true
}

// enterState is enter on a repository's state: as the store was last read (cr; nil while
// it is being read), its list opened, the store made, fetched or migrated after the user
// says yes, or why not (design.md 3.2).
func (c *CrossModel) enterState(key string, cr *readmodel.CrossRepo) tea.Cmd {
	name := c.repoLabel(key, "")
	if cr == nil {
		c.setStatus(name + " を読んでいます")
		return nil
	}
	switch cr.Status {
	case readmodel.CrossOK:
		return c.enter(enterReq{name: key})
	case readmodel.CrossMissing:
		// Once fetched, the confirmation of "no data" follows (design-tui.md 2 章).
		return c.enterMissing(key, &fetchFollow{})
	case readmodel.CrossNoData:
		if c.opt.Create != nil {
			c.askNoData(key, name)
			return nil
		}
		c.setStatus(name + " にはまだ yugao のレビューがありません (エージェントが yugao review start で始めます)")
	case readmodel.CrossNewer:
		c.status, c.isErr = name+" は新しい yugao のデータです。新しい yugao で開いてください", true
	case readmodel.CrossOlder:
		return c.migPeek(key)
	default:
		c.status, c.isErr = name+": "+cr.Reason.String(), true
	}
	return nil
}
