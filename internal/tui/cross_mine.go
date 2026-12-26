package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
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
	if !a.create {
		// Started without asking when it is sure to be the branch's; the repository's screen
		// asks when it is not (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 1 章).
		return c.enter(a.enterReq(true))
	}
	c.mineAsk = a
	return nil
}

// enterReq goes into the repository to start the review of a's pull request (auto:
// Model.startMine's).
func (a *mineAsk) enterReq(auto bool) enterReq {
	return enterReq{name: a.repo, mine: a.pr.Number, head: a.pr.Head.String(), base: a.pr.Base.String(), expect: a.expect, create: a.create,
		wt: a.wt, auto: auto}
}

// startMine is what the repository's screen starts of r.
func (r enterReq) startMine() app.StartMineInput {
	return app.StartMineInput{Number: r.mine, Head: r.head, Base: r.base, Expect: r.expect, Auto: r.auto}
}

// mineAskKey is a key on the confirmation: y starts, anything else does not.
func (c *CrossModel) mineAskKey(s string) tea.Cmd {
	a := c.mineAsk
	c.mineAsk = nil
	if s != "y" && s != "Y" {
		c.setStatus(tMineCancel.In(c.lang))
		return nil
	}
	return c.enter(a.enterReq(false))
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
