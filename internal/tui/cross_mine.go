package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

// The cross-repo view's 「自分の PR (まだ yugao にない)」 (openspec/changes/archive/2026-12-10-cross-organize
// design.md 4 章, design-read.md 8 章): the viewer's own open pull requests of the
// registered repositories that no change of yugao is linked to, read with the others' pull
// requests (kept in memory only); enter on one starts its review in the repository's
// screen once the user said yes.

// mineAsk is the confirmation to start the review of one of the viewer's pull requests.
type mineAsk struct {
	repo   string // the registered name
	pr     readmodel.MinePR
	expect string // the registration's owner/name the pull request was read of
	create bool   // the repository has no store: it is made
	wt     string // a bare repository's worktree to start in ("" none)
}

// crossRepos are the repositories as last read, in the registration's order, with each
// registration's GitHub owner/name (Peek leaves it empty).
func (c *CrossModel) crossRepos() []readmodel.CrossRepo {
	out := make([]readmodel.CrossRepo, 0, len(c.reg.Repos))
	for _, r := range c.reg.Repos {
		rk := r.RepoKey()
		if cr, ok := c.repos[rk]; ok {
			cr.Key = rk
			if cr.Name == "" {
				cr.Name = r.Name
			}
			cr.GitHub = r.GitHub
			out = append(out, cr)
		}
	}
	return out
}

// mineRows are the viewer's pull requests yugao has no change of, with why some are not
// shown (nil rows and notes while the others' pull requests are not read), and the planned
// branches without those whose branch has a pull request (design-read.md 2.3).
func (c *CrossModel) mineRows() ([]readmodel.MinePR, []readmodel.RepoNote, *readmodel.StatusPlanned) {
	p := c.planned
	if c.others == nil {
		return nil, nil, p
	}
	rows, notes := readmodel.UnlinkedMine(*c.others, c.crossRepos())
	if p != nil && p.State == readmodel.PlannedOK {
		var np readmodel.StatusPlanned
		rows, np = readmodel.ApplyMinePlanned(rows, *p)
		p = &np
	}
	return rows, notes, p
}

// mineCount is how many of the viewer's pull requests the section shows without filters.
func (c *CrossModel) mineCount() int {
	rows, _, _ := c.mineRows()
	return len(rows)
}

// mineSection is the section of the viewer's pull requests (nil when there is none to
// show: the others' pull requests are not read, or no row passes the filters).
func (c *CrossModel) mineSection(rows []readmodel.MinePR, notes []readmodel.RepoNote, m readmodel.CrossMatch, on bool, now time.Time, nw, w int, labels map[string]string) *crossSection {
	if c.others == nil {
		return nil
	}
	s := &crossSection{id: secMine, total: len(rows)}
	s.extra = tMineAgo.F(c.lang, ago(now, c.others.ReadAt))
	for _, p := range rows {
		if !m.Mine(p) {
			continue
		}
		p := p
		s.add(c.mineLineWith(p, now, nw, w, labels), &crossItem{kind: itemMine, repo: p.RepoKey(), mine: &p})
	}
	s.count = s.rows()
	if on && s.count == 0 {
		return nil
	}
	for _, n := range notes {
		hasRepo := n.Repo != "" || n.Key != ""
		if !hasRepo && on || hasRepo && !m.RepoByKey(n.RepoKey(), n.Repo) {
			continue
		}
		text := oneLine(n.Text)
		if hasRepo {
			text = nameCol(labelOf(labels, n.RepoKey(), n.Repo), nw) + text
		}
		s.addTail(stDim.Render("  "+text), nil)
	}
	if s.rows() == 0 && len(s.tail) == 0 {
		return nil
	}
	return s
}

// mineLine is a pull request's row: "  api    #41   Fix sync retry    fix-sync → main  3 日前".
func (c *CrossModel) mineLine(p readmodel.MinePR, now time.Time, nw, w int) string {
	return c.mineLineWith(p, now, nw, w, c.repoLabels())
}

func (c *CrossModel) mineLineWith(p readmodel.MinePR, now time.Time, nw, w int, labels map[string]string) string {
	var tags []string
	if p.Draft {
		tags = append(tags, tMineDraft.In(c.lang))
	}
	wt, extra := "", 0
	if p.Worktree != "" {
		// A worktree of the branch is where the planned branch was (design-read.md 2.3).
		wt = "  " + tMineWorktree.F(c.lang, oneLine(p.Worktree))
		extra = ansi.StringWidth(wt)
	}
	branch := oneLine(p.Head) + " → " + oneLine(p.Base)
	tw := max(w-2-(nw+1)-7-1-27-9-10-extra, 12)
	line := "  " + nameCol(labelOf(labels, p.RepoKey(), p.Repo), nw) + fit("#"+itoa(p.Number), 7) + fit(p.Title, tw) + " " +
		fit(branch, 26) + " " + fit(strings.Join(tags, " "), 8) + " " + ago(now, p.UpdatedAt) + wt
	return cut(line, w)
}

// askMine is enter on one of the viewer's pull requests: the confirmation, when the
// repository's store as last read allows starting (design-read.md 8 章 の 1).
func (c *CrossModel) askMine(it crossItem) tea.Cmd {
	name := c.repoLabel(it.repo, "")
	cr, ok := c.repos[it.repo]
	expect := ""
	for _, r := range c.reg.Repos {
		if r.RepoKey() == it.repo {
			expect = r.GitHub
		}
	}
	switch {
	case !ok:
		c.setStatus(tMineReading.F(c.lang, name))
		return nil
	case cr.Status == readmodel.CrossMissing && c.opt.Repos != nil && expect != "":
		// Not here: fetched first, then started (design-tui.md 2 章).
		pr := *it.mine
		return c.enterMissing(it.repo, &fetchFollow{mine: &pr, expect: expect})
	case cr.Status == readmodel.CrossOlder:
		c.status, c.isErr = tMineOlder.F(c.lang, name), true
		return nil
	case cr.Status != readmodel.CrossOK && cr.Status != readmodel.CrossNoData:
		c.status, c.isErr = name+": "+cr.Reason.String(), true
		return nil
	case expect == "":
		c.status, c.isErr = tMineNoGitHub.F(c.lang, name), true
		return nil
	}
	a := &mineAsk{repo: it.repo, pr: *it.mine, expect: expect, create: cr.Status == readmodel.CrossNoData}
	if cr.Bare && !c.isHere(it.repo) {
		// Started in the worktree of its head, else the one chosen (design-tui.md 3 章).
		return c.toWorktree(it.repo, wtFollow{branch: it.mine.Head.String(), mine: a})
	}
	c.mineAsk = a
	return nil
}

// mineAskKey is a key on the confirmation: y starts, anything else does not.
func (c *CrossModel) mineAskKey(s string) tea.Cmd {
	a := c.mineAsk
	c.mineAsk = nil
	if s != "y" && s != "Y" {
		c.setStatus(tMineCancel.In(c.lang))
		return nil
	}
	return c.enter(enterReq{name: a.repo, mine: a.pr.Number, head: a.pr.Head.String(), base: a.pr.Base.String(), expect: a.expect, create: a.create, wt: a.wt})
}

// renderMineAsk draws the confirmation (design-read.md 8 章).
func (c *CrossModel) renderMineAsk() string {
	a := c.mineAsk
	name := c.repoLabel(a.repo, "")
	title := a.pr.Title
	body := []string{
		tMineAskTitle.F(c.lang, name, a.pr.Number, cut(title, 60)),
		"",
		tMineAskHead.F(c.lang, cut(a.pr.Head, 40)),
		tMineAskBase.F(c.lang, cut(a.pr.Base, 40)),
		tMineAskTitle2.F(c.lang, cut(title, 40)),
	}
	if a.create {
		body = append(body, "", stWarn.Render(tMineAskCreate.F(c.lang, name)))
	}
	body = append(body, "", stDim.Render(tMineAskRead.In(c.lang)))
	return c.frame(c.header(max(c.width, 20)), body, tMineAskKeys.F(c.lang, name))
}
