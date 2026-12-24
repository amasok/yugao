package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen to choose the repositories to register (design.md 8.2) and the confirmation
// before migrating a store of an older yugao (8.5).

// regPickState is the screen to choose repositories.
type regPickState struct {
	loading   bool
	err       string
	list      []app.Candidate
	excluded  int
	truncated bool
	chosen    map[string]bool
	cursor    int
	off       int
	filter    string
	filtering bool
	saving    bool
	page      int // the rows the last drawing had room for (0 before one)
}

func (c *CrossModel) openPick() tea.Cmd {
	c.pick = &regPickState{loading: true, chosen: map[string]bool{}}
	gen, ctx, cross := c.gen, c.bg, c.opt.Cross
	return func() tea.Msg {
		cs, err := cross.Candidates(ctx)
		return pickMsg{gen: gen, cs: cs, err: err}
	}
}

func (c *CrossModel) gotPick(msg pickMsg) tea.Cmd {
	p := c.pick
	if p == nil || msg.gen != c.gen {
		return nil
	}
	p.loading = false
	if msg.err != nil {
		p.err = termsafe.ErrorText(msg.err).String()
		return nil
	}
	p.list, p.excluded, p.truncated = msg.cs.List, msg.cs.Excluded, msg.cs.Truncated
	return nil
}

// rows are the candidates the filter keeps.
func (p *regPickState) rows() []app.Candidate {
	f := strings.ToLower(p.filter)
	var out []app.Candidate
	for _, cd := range p.list {
		if match(f, cd.Name, cd.GitHub) {
			out = append(out, cd)
		}
	}
	return out
}

func (c *CrossModel) pickKey(k tea.KeyPressMsg) tea.Cmd {
	p := c.pick
	s := k.String()
	if p.saving {
		return nil
	}
	rows := p.rows()
	if p.filtering {
		// While typing the filter, space still chooses the cursor's row and ↑/↓ still move
		// (#106): a folder's name has no spaces, so the filter does not need one.
		before := p.filter
		switch s {
		case "enter":
			p.filtering = false
		case "esc":
			p.filtering, p.filter = false, ""
		case "backspace":
			if r := []rune(p.filter); len(r) > 0 {
				p.filter = string(r[:len(r)-1])
			}
		case "space", " ":
			p.toggle(rows)
		case "down":
			p.cursor = min(p.cursor+1, max(len(rows)-1, 0))
		case "up":
			p.cursor = max(p.cursor-1, 0)
		default:
			if k.Text != "" && len([]rune(p.filter)) < 100 {
				p.filter += termsafe.Visible(termsafe.String(k.Text))
			}
		}
		if p.filter != before {
			p.cursor = 0
		}
		p.cursor = max(p.cursor, 0)
		return nil
	}
	switch s {
	case "tab":
		if c.ghReg != nil { // back to the GitHub tab (cross_register.go)
			c.ghReg.away = false
		}
	case "esc", "q":
		if p.filter != "" && s == "esc" {
			p.filter = ""
			return nil
		}
		c.closeRegister()
		c.setStatus(tCancelled.In(c.lang))
	case "j", "down":
		p.cursor = min(p.cursor+1, max(len(rows)-1, 0))
	case "k", "up":
		p.cursor = max(p.cursor-1, 0)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u":
		p.cursor = pageMove(p.cursor, len(rows), c.pickRoom(), s)
	case "home":
		p.cursor = 0
	case "G", "end":
		p.cursor = max(len(rows)-1, 0)
	case "/":
		p.filtering = true
	case "space", " ":
		p.toggle(rows)
	case "enter":
		var repos []app.RegisteredRepo
		for _, cd := range p.list {
			if p.chosen[pickCandidateKey(cd)] && !cd.Registered {
				repos = append(repos, app.RegisteredRepo{Key: cd.Path, Name: cd.Name, GitHub: cd.GitHub, Path: cd.Path})
			}
		}
		if len(repos) == 0 {
			c.setStatus(tPickChooseFirst.In(c.lang))
			return nil
		}
		p.saving = true
		cross, gen, ctx := c.opt.Cross, c.gen, c.ctx
		done := tPickRegisteredN.N(c.lang, len(repos), len(repos))
		return c.track(func() tea.Msg {
			err := cross.Register(ctx, me, repos)
			return crossWriteMsg{gen: gen, status: done, err: err, closePick: true}
		})
	}
	p.cursor = max(p.cursor, 0)
	return nil
}

// pickCandidateKey returns the unique key for choosing candidate cd.
func pickCandidateKey(cd app.Candidate) string {
	if cd.Path != "" {
		return cd.Path
	}
	return cd.Name
}

// toggle chooses the cursor's row of rows, or takes it out (registered rows are not
// chosen).
func (p *regPickState) toggle(rows []app.Candidate) {
	if p.cursor < 0 || p.cursor >= len(rows) || rows[p.cursor].Registered {
		return
	}
	n := pickCandidateKey(rows[p.cursor])
	p.chosen[n] = !p.chosen[n]
	if !p.chosen[n] {
		delete(p.chosen, n)
	}
}

// pickRoom is how many rows of candidates show (renderPick's room when there are rows).
func (c *CrossModel) pickRoom() int {
	p := c.pick
	if p.page > 0 {
		return p.page // as drawn: the lines of the head and the notes at this width
	}
	used := 1 // the line kept free above the tail
	if p.filtering || p.filter != "" {
		used++
	}
	if p.excluded > 0 {
		used++
	}
	if p.truncated {
		used++
	}
	room := max(c.panelRoom(p.pickKeys(c.lang))-used, 1)
	if tallRows(room) {
		room /= 2 // rows of 2 lines (#206), as pickLines draws them
	}
	return max(room, 1)
}

// pickKeys are the screen's keys; while typing the filter, the ones that work there.
func (p *regPickState) pickKeys(l i18n.Lang) string {
	if p.filtering {
		return tPickFilterKeys.In(l)
	}
	return tPickKeys.In(l)
}

func (c *CrossModel) renderPick() string {
	p := c.pick
	w := max(c.width, 20)
	header := spread(tPickTitle.F(c.lang, c.folderName()), tGhChosen.F(c.lang, len(p.chosen)), w-1)
	keys := p.pickKeys(c.lang)
	if c.ghReg != nil {
		header = spread(tFolderTabs.F(c.lang, c.folderName()), tGhChosen.F(c.lang, len(p.chosen)), w-1)
		if !p.filtering {
			keys += "  " + tFolderTabKey.In(c.lang)
		}
	}
	var body []string
	if p.filtering || p.filter != "" {
		cursor := ""
		if p.filtering {
			cursor = caretBar()
		}
		body = append(body, " / "+p.filter+cursor)
	}
	switch {
	case p.loading:
		body = append(body, tPickSearching.In(c.lang))
	case p.err != "":
		body = append(body, stErr.Render(tPickReadErr.F(c.lang, p.err)))
	}
	rows := p.rows()
	if !p.loading && p.err == "" && len(rows) == 0 {
		body = append(body, tPickNone.In(c.lang))
	}
	nw := 4
	for _, cd := range rows {
		nw = max(nw, cellWidth(cd.Name))
	}
	nw = min(nw, 24)
	var tail []string
	if p.excluded > 0 {
		tail = append(tail, stDim.Render(tPickExcluded.F(c.lang, p.excluded)))
	}
	if p.truncated {
		tail = append(tail, stDim.Render(tPickTruncated.In(c.lang)))
	}
	// The candidates in a panel (#209), the lines above them and the notes below in it.
	head := body
	return c.frame(header, c.inPanel("", keys, func(w, room int) []string {
		return c.pickLines(p, rows, head, tail, nw, w, room)
	}), keys)
}

// pickLines are the lines of the screen to register: head (the filter, what is going on),
// the candidates in rows from p.off with the cursor's whole, then tail (notes) under a
// rule, in room lines of w cells.
func (c *CrossModel) pickLines(p *regPickState, rows []app.Candidate, head, tail []string, nw, w, room int) []string {
	body := head
	room = max(room-len(body)-len(tail)-1, 1)
	p.cursor = max(min(p.cursor, len(rows)-1), 0)
	// On a screen with room, a candidate takes 2 lines (#206): the box and its folder, then
	// dim its GitHub repository and what is known of it.
	tall := tallRows(room)
	h := 1
	if tall {
		h = 2
	}
	p.page = max(room/h, 1) // what the paging keys move (pickRoom)
	list := uniformView(len(rows), h, &p.off, p.cursor, room, w, true, func(i int) []string {
		cd := rows[i]
		box := "[ ]"
		if p.chosen[pickCandidateKey(cd)] {
			box = "[x]"
		}
		gh := cd.GitHub
		if gh == "" {
			gh = tPickNotGitHub.In(c.lang)
		}
		var tags []string
		if cd.HasData {
			tags = append(tags, tPickHasData.In(c.lang))
		}
		if cd.Registered {
			tags = append(tags, tPickRegistered.In(c.lang))
		}
		if tall {
			head := cut("   "+box+" "+termsafe.Visible(cd.Name), w)
			if cd.Registered {
				head = stDim.Render(head)
			}
			return []string{head, metaLine("       ", w, append([]string{termsafe.Visible(gh)}, tags...)...)}
		}
		line := cut("   "+box+" "+fit(termsafe.Visible(cd.Name), nw)+" "+fit(termsafe.Visible(gh), 36)+" "+strings.Join(tags, "  "), w)
		if cd.Registered {
			line = stDim.Render(line)
		}
		return []string{line}
	})
	body = append(body, list...)
	if len(tail) > 0 {
		body = append(body, rule("", w))
		body = append(body, tail...)
	}
	return body
}

// migState is the confirmation before migrating the store of name from version have.
type migState struct {
	name string
	have int
	wt   string // a bare repository's worktree to go in by ("" none)
	// req is what the row asked for, done once migrated (a bare repository's worktree
	// chosen; nil: the list is opened).
	req *enterReq
	// gitDir is the name of a bare repository's git directory (.git, .bare, name.git;
	// "" a repository with a work tree, .git).
	gitDir string
}

// gotMigPeek shows the migration's confirmation when the store read again is still of an
// older yugao; otherwise its row is what was read.
func (c *CrossModel) gotMigPeek(msg migPeekMsg) tea.Cmd {
	if msg.gen != c.gen || c.inner != nil {
		return nil
	}
	c.repos[msg.name] = msg.repo
	n := c.repoLabel(msg.name, "")
	switch {
	case msg.repo.Status == readmodel.CrossOlder:
		c.mig = &migState{name: msg.name, have: msg.repo.Version}
		if c.page == pageDash {
			// From a dashboard's row: migrated, the view stays
			// there (design.md 3.2), the row entered again by enter.
			c.mig.req = &enterReq{name: msg.name, stay: true}
		}
	case msg.repo.Status == readmodel.CrossOK:
		c.setStatus(tMigNotNeeded.F(c.lang, n))
	default:
		c.status, c.isErr = n+": "+msg.repo.Reason.String(), true
	}
	c.clamp()
	return nil
}

func (c *CrossModel) migKey(s string) tea.Cmd {
	mg := c.mig
	switch s {
	case "y", "Y":
		c.mig = nil
		req := enterReq{name: mg.name}
		if mg.req != nil {
			req = *mg.req
		}
		req.migrate, req.from, req.wt = true, mg.have, mg.wt
		return c.enter(req)
	case "n", "N", "esc", "q":
		c.mig = nil
		c.setStatus(tCancelled.In(c.lang))
	}
	return nil
}

// migBackups is where the copy before the migration is left: under the git directory
// gitDir of the repository shown as n (.git when ""; a bare name.git is itself the git
// directory, design-bare.md 2 章).
func migBackups(n, gitDir string) string {
	switch gitDir {
	case "", ".git", ".bare":
		if gitDir == "" {
			gitDir = ".git"
		}
		return n + "/" + gitDir + "/yugao/backups/"
	}
	return gitDir + "/yugao/backups/"
}

func (c *CrossModel) renderMig() string {
	mg := c.mig
	n := c.repoLabel(mg.name, "")
	body := []string{
		tMigVersions.F(c.lang, mg.have, c.opt.Version),
		tMigOldCannot.F(c.lang, n),
		tMigSandbox1.In(c.lang),
		tMigSandbox2.In(c.lang),
		tMigBackup.F(c.lang, migBackups(n, mg.gitDir)),
	}
	if mg.req != nil && mg.req.stay {
		// From screen 2's state row: migrated only, not opened (design.md 3.2).
		return c.frame(tMigStayTitle.F(c.lang, n), body, tMigStayKeys.In(c.lang))
	}
	return c.frame(tMigTitle.F(c.lang, n), body, tMigKeys.In(c.lang))
}
