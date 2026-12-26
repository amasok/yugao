package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The registration screen's GitHub tab (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 1.1,
// 1.3), the confirmation before ghq get and the fetch (design-github.md 3 章), and the
// enter on a status row of a repository not here or without data (design-tui.md 2 章).
// GitHub is read only on enter in the input and on g (the same owner within a minute from
// memory: CrossOptions.Repos). The folder tab is cross_pick.go's screen.

// maxOwnerInput is the most runes the owner's input takes (owner/name: 39 + 1 + 100).
const maxOwnerInput = 140

// ghRegState is the GitHub tab.
type ghRegState struct {
	input    string
	list     bool // the list has the focus (else the input)
	away     bool // the folder tab shows
	loading  string
	seq      int // the reading's number: an older one's answer is dropped
	noGitHub bool
	noSize   bool // the rows were looked up here only (no GitHub): their size is unknown
	err      string
	query    string // what got was read for
	archived bool
	got      *readmodel.OwnerRepos
	looks    map[string]app.RepoLook // lower-case owner/name → where it is
	// chosen are kept across owners (design-tui.md 1.1) until the screen is left.
	chosen    map[string]ghChoice
	page      int // the rows the last drawing had room for (0 before one)
	filter    string
	filtering bool
	cursor    int
	off       int
	busy      bool
}

// ghChoice is a chosen repository as GitHub answered it.
type ghChoice struct {
	repo      readmodel.OwnerRepo
	sizeKnown bool
}

// Messages of the registration and the fetch.
type (
	ghOwnerMsg = late.Reply[crossTicket, ghOwner]
	ghOwner    string

	ghSearchMsg = late.Reply[searchTicket, ghFound]
	// searchTicket is the search numbered seq of the GitHub tab.
	searchTicket struct {
		view crossTicket
		seq  int
	}
	ghFound struct {
		query    string
		got      readmodel.OwnerRepos
		looks    []app.RepoLook
		noGitHub bool
		err      error
	}
	// regLookMsg is where the chosen repositories are, before they are registered.
	regLookMsg = late.Reply[crossTicket, regLooks]
	regLooks   struct {
		looks []app.RepoLook
		unmov error
		err   error
	}
	regPlanMsg = late.Reply[crossTicket, regPlanned]
	regPlanned struct {
		plan  *getPlan
		unmov error
	}
	regWrittenMsg struct {
		err error // told wherever the user is by then (cross_tell.go)
		late.Reply[crossTicket, regWritten]
	}
	regWritten struct {
		plan   *getPlan
		status string
	}
	// rowLookMsg is where a registered repository not here is (the enter on its row).
	rowLookMsg struct {
		at  *crossSpot
		key string
		late.Reply[crossTicket, rowLook]
	}
	rowLook struct {
		gh     string
		look   app.RepoLook
		plan   *getPlan
		unmov  error
		err    error
		follow *fetchFollow
	}
	getRanMsg struct {
		g   app.RepoGet
		ran bool
		err error
	}
	fetchedMsg struct {
		g    app.RepoGet
		path string
		err  error
	}
	fetchPeekMsg struct {
		at  *crossSpot
		key string
		late.Reply[crossTicket, fetchedRepo]
	}
	fetchedRepo struct {
		repo   readmodel.CrossRepo
		follow *fetchFollow
	}
)

// getPlan is what the confirmation before ghq get shows and does.
type getPlan struct {
	rows []getRow
	// adds are registered (y and r), those to fetch without a path.
	adds []app.RepoAdd
	// row: the enter on a registered row (no r; nothing more is registered).
	row    bool
	follow *fetchFollow
	unmov  error // what would be left of folders.toml (withLeave), set as it is asked (askGet)
	leave  bool
}

// getRow is a repository of the confirmation: here, or to fetch (plan) or not fetchable
// (err).
type getRow struct {
	gh    string
	here  bool
	fetch bool
	plan  app.RepoGet
	err   string
}

// fetchFollow is what follows the fetch of one registered repository: the confirmation
// to make its data, the start of the viewer's pull request mine, or the start of another
// person's pull request pr (label: how its confirmation names it) with the data made
// (cross-repo-first design.md 3.2). expect is the registration's owner/name either was
// read of.
type fetchFollow struct {
	mine   *readmodel.MinePR
	pr     int
	label  string
	expect string
}

// fetchRun is ghq get run for one repository after another: from startFetch till the last is
// here or one failed (endFetch), and then cleared as a whole.
type fetchRun struct {
	q      []app.RepoGet // those to run, the one running first (none: no fetch runs)
	follow *fetchFollow  // what is done once all are here (nil: nothing)
	done   []string      // those here already, as shown
}

// placePick is the choice of one of the places a repository was found in (design-tui.md
// 1.3).
type placePick struct {
	gh     string
	places []app.RepoPlace
	cursor int
	then   func(p app.RepoPlace) tea.Cmd
}

// openRegister opens the registration screen: the GitHub tab when there is a searcher,
// else the folder tab alone.
func (c *CrossModel) openRegister() tea.Cmd {
	if c.opt.Repos == nil {
		return c.openPick()
	}
	c.ghReg = &ghRegState{chosen: map[string]ghChoice{}, looks: map[string]app.RepoLook{}}
	at, ctx, repos, folder := c.ticket(), c.bg, c.opt.Repos, c.opt.Folder
	return func() tea.Msg { return late.Of(at, ghOwner(repos.OwnerOf(ctx, folder))) }
}

// closeRegister leaves the registration screen; what was chosen is dropped.
func (c *CrossModel) closeRegister() {
	c.ghReg, c.pick, c.places, c.getAsk = nil, nil, nil, nil
}

func (c *CrossModel) gotOwner(msg ghOwnerMsg) {
	g := c.ghReg
	owner, ok := msg.Take(c.genSlot())
	if !ok || g == nil || g.input != "" || g.loading != "" || g.got != nil {
		return
	}
	g.input = termsafe.Visible(string(owner))
}

// ghSearch reads g.input (or query again) from GitHub.
func (c *CrossModel) ghSearch(query string) tea.Cmd {
	g := c.ghReg
	query = strings.TrimSpace(query)
	if _, _, ok := app.ParseRepoQuery(query); !ok {
		g.err = tSearchWhatTUI.In(c.lang)
		return nil
	}
	g.seq++
	g.loading, g.err = query, ""
	at, ctx, repos, archived := c.searchTicket(g), c.bg, c.opt.Repos, g.archived
	return func() tea.Msg {
		got, err := repos.Search(ctx, query, archived)
		noGH := errors.Is(err, outbox.ErrNoGH) || errors.Is(err, outbox.ErrNotLoggedIn)
		var ghs []string
		switch {
		case noGH && strings.Contains(query, "/"):
			// Not read from GitHub: the one owner/name typed is looked up here only.
			got = readmodel.OwnerRepos{Owner: termsafe.VisibleText(query), Repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText(query)}}}
			err = nil
			ghs = []string{query}
		case err == nil:
			for _, r := range got.Repos {
				ghs = append(ghs, string(r.GitHub))
			}
		}
		var looks []app.RepoLook
		if err == nil && len(ghs) > 0 {
			looks, err = repos.Look(ctx, ghs)
		}
		return late.Of(at, ghFound{query: query, got: got, looks: looks, noGitHub: noGH, err: err})
	}
}

func (c *CrossModel) searchTicket(g *ghRegState) searchTicket {
	return searchTicket{view: c.ticket(), seq: g.seq}
}

func (c *CrossModel) gotSearch(found ghSearchMsg) {
	g := c.ghReg
	if g == nil {
		return
	}
	msg, ok := found.Take(late.At(c.searchTicket(g)))
	if !ok {
		return
	}
	g.loading = ""
	g.noGitHub = msg.noGitHub
	if msg.err != nil {
		if !msg.noGitHub {
			g.err = termsafe.ErrorText(msg.err).String()
		}
		return
	}
	got := msg.got
	g.got, g.query, g.noSize = &got, msg.query, msg.noGitHub
	for _, l := range msg.looks {
		g.looks[strings.ToLower(l.GitHub)] = l
	}
	g.list, g.cursor, g.off = true, 0, 0
}

// ghRows are the rows the name filter keeps.
func (g *ghRegState) rows() []readmodel.OwnerRepo {
	if g.got == nil {
		return nil
	}
	f := strings.ToLower(g.filter)
	var out []readmodel.OwnerRepo
	for _, r := range g.got.Repos {
		if match(f, string(r.GitHub)) {
			out = append(out, r)
		}
	}
	return out
}

func (g *ghRegState) registered(r readmodel.OwnerRepo) bool {
	return g.looks[strings.ToLower(string(r.GitHub))].Registered
}

func (g *ghRegState) toggle(rows []readmodel.OwnerRepo) {
	if g.cursor < 0 || g.cursor >= len(rows) || g.registered(rows[g.cursor]) {
		return
	}
	r := rows[g.cursor]
	k := strings.ToLower(string(r.GitHub))
	if _, ok := g.chosen[k]; ok {
		delete(g.chosen, k)
		return
	}
	g.chosen[k] = ghChoice{repo: r, sizeKnown: !g.noSize}
}

// ghKey is a key of the GitHub tab.
func (c *CrossModel) ghKey(k tea.KeyPressMsg) tea.Cmd {
	g := c.ghReg
	s := k.String()
	if g.busy {
		return nil
	}
	if !g.list {
		switch s {
		case "enter":
			return c.ghSearch(g.input)
		case "tab":
			return c.toFolderTab()
		case "esc":
			c.closeRegister()
			c.setStatus(tGhCancel.In(c.lang))
		default:
			// Every other character goes into the input, . - _ g included (design-tui.md 1.1).
			ownerEntry.key(&g.input, k)
		}
		return nil
	}
	rows := g.rows()
	if g.filtering {
		before := g.filter
		switch s {
		case "enter":
			g.filtering = false
		case "esc":
			g.filtering, g.filter = false, ""
		case "space", " ":
			g.toggle(rows)
		case "down":
			g.cursor = min(g.cursor+1, max(len(rows)-1, 0))
		case "up":
			g.cursor = max(g.cursor-1, 0)
		default:
			filterInput.key(&g.filter, k)
		}
		if g.filter != before {
			g.cursor = 0
		}
		return nil
	}
	switch s {
	case "esc":
		if g.filter != "" {
			g.filter, g.cursor = "", 0
			return nil
		}
		c.closeRegister()
		c.setStatus(tGhCancel.In(c.lang))
	case "tab":
		return c.toFolderTab()
	case "i":
		g.list = false
	case "j", "down":
		g.cursor = min(g.cursor+1, max(len(rows)-1, 0))
	case "k", "up":
		g.cursor = max(g.cursor-1, 0)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u":
		g.cursor = pageMove(g.cursor, len(rows), c.ghRoom(), s)
	case "home":
		g.cursor = 0
	case "G", "end":
		g.cursor = max(len(rows)-1, 0)
	case "/":
		g.filtering = true
	case "space", " ":
		g.toggle(rows)
	case ".":
		if g.noSize || g.query == "" {
			return nil
		}
		g.archived = !g.archived
		return c.ghSearch(g.query)
	case "g":
		if g.query == "" {
			return nil
		}
		return c.ghSearch(g.query)
	case "enter":
		return c.ghRegister()
	}
	g.cursor = max(g.cursor, 0)
	return nil
}

// toFolderTab shows the folder tab (cross_pick.go), read the first time.
func (c *CrossModel) toFolderTab() tea.Cmd {
	c.ghReg.away = true
	if c.pick == nil {
		return c.openPick()
	}
	return nil
}

// ghRegister registers the chosen repositories (design-tui.md 1.3): where each is looked
// up first.
func (c *CrossModel) ghRegister() tea.Cmd {
	g := c.ghReg
	var ghs []string
	for k := range g.chosen {
		ghs = append(ghs, string(g.chosen[k].repo.GitHub))
	}
	if len(ghs) == 0 {
		c.setStatus(tGhChooseFirst.In(c.lang))
		return nil
	}
	slices.SortFunc(ghs, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	g.busy = true
	at, ctx, repos := c.ticket(), c.bg, c.opt.Repos
	return func() tea.Msg {
		looks, err := repos.Look(ctx, ghs)
		return late.Of(at, regLooks{looks: looks, unmov: repos.Unmovable(), err: err})
	}
}

func (c *CrossModel) gotRegLook(got regLookMsg) tea.Cmd {
	g := c.ghReg
	msg, ok := got.Take(c.genSlot().If(g != nil))
	if !ok {
		return nil
	}
	if msg.err != nil {
		g.busy = false
		c.setErr(msg.err)
		return nil
	}
	var adds []app.RepoAdd
	var picks []app.RepoLook
	var missing []string
	for _, l := range msg.looks {
		g.looks[strings.ToLower(l.GitHub)] = l
		switch {
		case l.Registered:
		case l.Local == readmodel.LocalUnreadable:
			g.busy = false
			c.status, c.isErr = tGhUnreadable.F(c.lang, termsafe.Visible(l.GitHub), termsafe.Visible(l.Reason)), true
			return nil
		case len(l.Places) > 1:
			picks = append(picks, l)
		case len(l.Places) == 1:
			adds = append(adds, app.RepoAdd{GitHub: l.GitHub, Path: l.Places[0].Path, Shown: l.Places[0].Shown})
		default:
			missing = append(missing, l.GitHub)
		}
	}
	if len(adds)+len(picks)+len(missing) == 0 {
		g.busy = false
		c.setStatus(tGhAllHave.In(c.lang))
		return nil
	}
	return c.pickEach(picks, adds, func(adds []app.RepoAdd) tea.Cmd {
		return c.planRegister(adds, missing, msg.unmov)
	})
}

// pickEach asks for the place of each of picks in turn, then gives adds with them to done.
func (c *CrossModel) pickEach(picks []app.RepoLook, adds []app.RepoAdd, done func([]app.RepoAdd) tea.Cmd) tea.Cmd {
	if len(picks) == 0 {
		return done(adds)
	}
	l := picks[0]
	c.places = &placePick{gh: l.GitHub, places: l.Places, then: func(p app.RepoPlace) tea.Cmd {
		return c.pickEach(picks[1:], append(adds, app.RepoAdd{GitHub: l.GitHub, Path: p.Path, Shown: p.Shown}), done)
	}}
	return nil
}

// planRegister registers adds, after the confirmation of ghq get when some are not here.
func (c *CrossModel) planRegister(adds []app.RepoAdd, missing []string, unmov error) tea.Cmd {
	if len(missing) == 0 {
		return c.withLeave(unmov, func(leave bool) tea.Cmd { return c.writeRegister(&getPlan{adds: adds, leave: leave}, false) })
	}
	at, ctx, repos := c.ticket(), c.bg, c.opt.Repos
	return func() tea.Msg {
		p := &getPlan{adds: adds}
		for _, a := range adds {
			p.rows = append(p.rows, getRow{gh: a.GitHub, here: true})
		}
		for _, gh := range missing {
			p.adds = append(p.adds, app.RepoAdd{GitHub: gh})
			p.rows = append(p.rows, planRow(ctx, repos, gh))
		}
		return late.Of(at, regPlanned{plan: p, unmov: unmov})
	}
}

// planRow is what ghq get would do for gh (nothing is run).
func planRow(ctx context.Context, repos RepoRegistrar, gh string) getRow {
	pl, err := repos.PlanGet(ctx, gh)
	if err != nil {
		return getRow{gh: gh, fetch: true, err: termsafe.ErrorText(err).String()}
	}
	return getRow{gh: gh, fetch: true, plan: pl}
}

// withLeave runs fn, after asking first when the first write would leave something of
// folders.toml behind (design.md 1.3; unmov says what).
func (c *CrossModel) withLeave(unmov error, fn func(leave bool) tea.Cmd) tea.Cmd {
	if unmov == nil {
		return fn(false)
	}
	c.confirm = &confirmState{text: tGhUnmovable.F(c.lang, termsafe.ErrorText(unmov).String()), yes: func() tea.Cmd { return fn(true) }}
	if c.ghReg != nil {
		c.ghReg.busy = false
	}
	return nil
}

// cancelRegister is "no" on one of the registration's confirmations: nothing was written.
func (c *CrossModel) cancelRegister() {
	if c.ghReg != nil {
		c.ghReg.busy = false
	}
	c.setStatus(tGhCancel.In(c.lang))
}

// writeRegister writes p's registration under the lock (wire), then fetches p's rows to
// fetch when fetch.
func (c *CrossModel) writeRegister(p *getPlan, fetch bool) tea.Cmd {
	if c.ghReg != nil {
		c.ghReg.busy = true
	}
	// Not on bg, which going into a repository stops: a write goes on.
	at, ctx, repos := c.ticket(), c.ctx, c.opt.Repos
	status := tGhRegisteredN.N(c.lang, len(p.adds), len(p.adds))
	return c.track(func() tea.Msg {
		err := repos.RegisterRepos(ctx, p.adds, p.leave)
		var q *getPlan
		if fetch && err == nil {
			q = p
		}
		return regWrittenMsg{err: err, Reply: late.Of(at, regWritten{plan: q, status: status})}
	})
}

func (c *CrossModel) gotRegWritten(got regWrittenMsg) tea.Cmd {
	if got.err != nil && c.ghReg != nil {
		c.ghReg.busy = false
	}
	msg, ok := got.Take(c.genSlot())
	if !ok {
		if got.err != nil {
			c.tellErr(got.err)
		}
		return nil
	}
	if got.err != nil {
		c.setErr(got.err)
		return c.loadReg()
	}
	if msg.plan == nil {
		c.closeRegister()
		c.setStatus(msg.status)
		return c.loadReg()
	}
	var gets []app.RepoGet
	for _, r := range msg.plan.rows {
		if r.fetch {
			g := r.plan
			g.Registered = true // written just now, without a path
			gets = append(gets, g)
		}
	}
	return c.startFetch(gets, msg.plan.follow)
}

// askGet shows the confirmation before ghq get (design-github.md 3 章).
func (c *CrossModel) askGet(p *getPlan, unmov error) {
	p.unmov = unmov
	c.getAsk = p
}

// getKey is a key on the confirmation before ghq get.
func (c *CrossModel) getKey(s string) tea.Cmd {
	p := c.getAsk
	switch s {
	case "y", "Y":
		for _, r := range p.rows {
			if r.fetch && r.err != "" {
				if p.row {
					c.status, c.isErr = tGetRefusedR.In(c.lang), true
				} else {
					c.status, c.isErr = tGetRefused.In(c.lang), true
				}
				return nil
			}
		}
		c.getAsk = nil
		var big []app.RepoGet
		for _, r := range p.rows {
			if r.fetch && r.plan.BigConfirmation {
				big = append(big, r.plan)
			}
		}
		return c.askBig(big, func() tea.Cmd {
			if p.row {
				var gets []app.RepoGet
				for _, r := range p.rows {
					gets = append(gets, r.plan)
				}
				return c.startFetch(gets, p.follow)
			}
			return c.withLeave(p.unmov, func(leave bool) tea.Cmd {
				p.leave = leave
				return c.writeRegister(p, true)
			})
		})
	case "r", "R":
		if p.row {
			return nil
		}
		c.getAsk = nil
		return c.withLeave(p.unmov, func(leave bool) tea.Cmd {
			p.leave = leave
			return c.writeRegister(p, false)
		})
	case "n", "N", "esc", "q":
		c.getAsk = nil
		c.cancelRegister()
	}
	return nil
}

// askBig asks once more for each repository beyond a GiB (design.md 9 章の 10), then
// runs done.
func (c *CrossModel) askBig(big []app.RepoGet, done func() tea.Cmd) tea.Cmd {
	if len(big) == 0 {
		return done()
	}
	g := big[0]
	c.confirm = &confirmState{text: tGetBig.F(c.lang, termsafe.Visible(g.GitHub), sizeText(g.DiskKiB)),
		yes: func() tea.Cmd { return c.askBig(big[1:], done) }}
	if c.ghReg != nil {
		c.ghReg.busy = false
	}
	return nil
}

// startFetch runs ghq get for each of gets in turn on the terminal; one failing, the rest
// are not run.
func (c *CrossModel) startFetch(gets []app.RepoGet, follow *fetchFollow) tea.Cmd {
	if c.opt.RunGet == nil {
		if c.ghReg != nil {
			c.ghReg.busy = false
		}
		c.status, c.isErr = tGetNoRun.In(c.lang), true
		return c.loadReg()
	}
	c.fetch = fetchRun{q: gets, follow: follow}
	return c.runNextGet()
}

func (c *CrossModel) runNextGet() tea.Cmd {
	g := c.fetch.q[0]
	c.way.line = tGetRunning.F(c.lang, termsafe.Visible(g.GitHub))
	return c.opt.RunGet(c.ctx, g, func(ran bool, err error) tea.Msg { return getRanMsg{g: g, ran: ran, err: err} })
}

func (c *CrossModel) gotGetRan(msg getRanMsg) tea.Cmd {
	if len(c.fetch.q) == 0 {
		return nil
	}
	if !msg.ran {
		return c.endFetch(msg.err)
	}
	ctx, repos := c.ctx, c.opt.Repos
	return func() tea.Msg {
		path, err := repos.Fetched(ctx, msg.g, msg.err)
		return fetchedMsg{g: msg.g, path: path, err: err}
	}
}

func (c *CrossModel) gotFetched(msg fetchedMsg) tea.Cmd {
	if len(c.fetch.q) == 0 {
		return nil
	}
	if msg.err != nil {
		return c.endFetch(msg.err)
	}
	c.fetch.q = c.fetch.q[1:]
	c.fetch.done = append(c.fetch.done, termsafe.Visible(msg.g.GitHub))
	if len(c.fetch.q) > 0 {
		return c.runNextGet()
	}
	follow := c.fetch.follow
	cmd := c.endFetch(nil)
	if follow != nil {
		spot, at, key, ctx, cross := c.spot(), c.ticket(), msg.path, c.bg, c.opt.Cross
		return tea.Batch(cmd, func() tea.Msg {
			return fetchPeekMsg{at: spot, key: key, Reply: late.Of(at, fetchedRepo{repo: cross.Peek(ctx, key), follow: follow})}
		})
	}
	return cmd
}

// endFetch ends the fetch (err: why it stopped), leaves the registration screen and reads
// everything again.
func (c *CrossModel) endFetch(err error) tea.Cmd {
	c.way.line = ""
	done := c.fetch.done
	c.fetch = fetchRun{}
	c.closeRegister()
	var ge *app.GetFailedError
	switch {
	case errors.As(err, &ge):
		c.status, c.isErr = tGetFailed.F(c.lang, ge.Code), true
	case err != nil:
		c.setErr(err)
	case len(done) > 0:
		c.setStatus(tGetDone.F(c.lang, strings.Join(done, ", ")))
	}
	return tea.Batch(c.loadReg(), c.othersIfUnread())
}

// gotFetchPeek goes on after the fetch from a row: the data made after the user says yes
// (design-tui.md 2 章), or the start of the viewer's pull request.
func (c *CrossModel) gotFetchPeek(msg fetchPeekMsg) tea.Cmd {
	read, ok := msg.Take(c.slot())
	if !ok || read.repo.Status != readmodel.CrossNoData {
		return nil
	}
	if read.repo.Bare { // ([ghq] bare = true): gone into by a worktree (design-tui.md 3 章)
		if f := read.follow; f.mine != nil {
			a := &mineAsk{repo: msg.key, pr: *f.mine, expect: f.expect, create: true}
			return c.toWorktree(msg.key, wtFollow{branch: f.mine.Head.String(), mine: a})
		}
		if f := read.follow; f.pr > 0 {
			// The start is asked first, as of a bare repository here; then a worktree is
			// chosen without the screen (#203), asks for the data, and the pull request is
			// started. Not by enterVia: the key fetched may not be read yet, so not known
			// to be bare.
			key := msg.key
			c.confirm = &confirmState{text: tTheirsAsk.F(c.lang, f.label), yes: func() tea.Cmd {
				return c.toWorktree(key, wtFollow{req: enterReq{pr: f.pr, label: f.label, expect: f.expect}, auto: true})
			}}
			return nil
		}
		return c.toWorktree(msg.key, wtFollow{})
	}
	if f := read.follow; f.mine != nil {
		c.mineAsk = &mineAsk{repo: msg.key, pr: *f.mine, expect: f.expect, create: true}
		return nil
	}
	if f := read.follow; f.pr > 0 {
		c.askTheirs(msg.key, c.repoLabel(msg.key, termsafe.Visible(read.repo.Name)), f.pr, f.label, f.expect, true)
		return nil
	}
	c.askNoData(msg.key, c.repoLabel(msg.key, termsafe.Visible(read.repo.Name)))
	return nil
}

// askNoData asks before making the data of the registered repository key and opening it.
func (c *CrossModel) askNoData(key, name string) {
	c.confirm = &confirmState{text: tRowNoData.F(c.lang, name), yes: func() tea.Cmd {
		return c.enter(enterReq{name: key, fresh: true})
	}}
}

// enterMissing is enter on the row of a registered repository not here (design-tui.md 2
// 章): found under ghq's roots, its place is written after the user says yes; else the
// confirmation before ghq get (no r), then follow.
func (c *CrossModel) enterMissing(key string, follow *fetchFollow) tea.Cmd {
	name := c.repoLabel(key, "")
	gh := ""
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key {
			gh = r.GitHub
		}
	}
	if c.opt.Repos == nil || gh == "" {
		c.setStatus(tCrossMissingEnter.F(c.lang, name))
		return nil
	}
	c.setStatus(tRowLooking.F(c.lang, name))
	spot, at, ctx, repos := c.spot(), c.ticket(), c.bg, c.opt.Repos
	look := func() rowLook {
		l := rowLook{gh: gh, follow: follow, unmov: repos.Unmovable()}
		looks, err := repos.Look(ctx, []string{gh})
		if err != nil || len(looks) != 1 {
			l.err = err
			return l
		}
		l.look = looks[0]
		if len(looks[0].Places) == 0 && looks[0].Local != readmodel.LocalUnreadable {
			l.plan = &getPlan{row: true, follow: follow, rows: []getRow{planRow(ctx, repos, gh)}}
		}
		return l
	}
	return func() tea.Msg { return rowLookMsg{at: spot, key: key, Reply: late.Of(at, look())} }
}

func (c *CrossModel) gotRowLook(got rowLookMsg) tea.Cmd {
	msg, ok := got.Take(c.slot())
	if !ok {
		return nil
	}
	c.status = ""
	l := msg.look
	switch {
	case msg.err != nil:
		c.setErr(msg.err)
	case l.Local == readmodel.LocalUnreadable:
		c.status, c.isErr = tGhUnreadable.F(c.lang, termsafe.Visible(msg.gh), termsafe.Visible(l.Reason)), true
	case msg.plan != nil:
		c.askGet(msg.plan, nil)
	case len(l.Places) > 1:
		c.places = &placePick{gh: msg.gh, places: l.Places, then: func(p app.RepoPlace) tea.Cmd {
			return c.withLeave(msg.unmov, func(leave bool) tea.Cmd { return c.setFound(msg.gh, p, leave) })
		}}
	case len(l.Places) == 1:
		p := l.Places[0]
		c.confirm = &confirmState{text: tRowFound.F(c.lang, termsafe.Visible(p.Shown)), yes: func() tea.Cmd {
			return c.withLeave(msg.unmov, func(leave bool) tea.Cmd { return c.setFound(msg.gh, p, leave) })
		}}
	}
	return nil
}

func (c *CrossModel) setFound(gh string, p app.RepoPlace, leave bool) tea.Cmd {
	at, ctx, repos := c.ticket(), c.ctx, c.opt.Repos
	status := tRowPlaced.F(c.lang, termsafe.Visible(gh))
	return c.track(func() tea.Msg {
		err := repos.SetFound(ctx, gh, p.Path, leave)
		return crossWriteMsg{err: err, Reply: late.Of(at, crossWritten{status: status})}
	})
}

// placeKey is a key on the choice of a place.
func (c *CrossModel) placePickKey(s string) tea.Cmd {
	pp := c.places
	switch s {
	case "j", "down":
		pp.cursor = min(pp.cursor+1, len(pp.places)-1)
	case "k", "up":
		pp.cursor = max(pp.cursor-1, 0)
	case "enter":
		c.places = nil
		return pp.then(pp.places[pp.cursor])
	case "esc", "q", "n":
		c.places = nil
		c.cancelRegister()
	}
	return nil
}

func (c *CrossModel) renderPlacePick() string {
	pp := c.places
	// The places in a panel (#209).
	body := c.inPanel("", tPlaceKeys.In(c.lang), func(w, room int) []string {
		lines := make([]string, 0, len(pp.places))
		for _, p := range pp.places {
			line := "   " + termsafe.Visible(p.Shown)
			if p.Bare {
				line += "  " + tGhLocalBare.In(c.lang)
			}
			lines = append(lines, cut(line, w))
		}
		off := 0
		return oneLineView(lines, &off, pp.cursor, room, w)
	})
	return c.frame(tPlaceTitle.F(c.lang, termsafe.Visible(pp.gh), len(pp.places)), body, tPlaceKeys.In(c.lang))
}

// sizeText is a size in KiB as people read it.
func sizeText(kib int64) string {
	switch {
	case kib < 1024:
		return itoa(int(kib)) + " KB"
	case kib < 1024*1024:
		return oneDecimal(kib*10/1024) + " MB"
	}
	return oneDecimal(kib*10/(1024*1024)) + " GB"
}

// oneDecimal is tenths as "n.d" (whole numbers from 100 up).
func oneDecimal(tenths int64) string {
	if tenths >= 1000 {
		return itoa(int(tenths / 10))
	}
	return itoa(int(tenths/10)) + "." + itoa(int(tenths%10))
}

// ghRoom is how many rows of the list show.
func (c *CrossModel) ghRoom() int {
	if c.ghReg.page > 0 {
		return c.ghReg.page // as drawn
	}
	room := max(c.panelRoom(c.ghKeys())-4, 1)
	if tallRows(room) {
		room /= 2 // rows of 2 lines (#206), as ghLines draws them
	}
	return max(room, 1)
}

func (c *CrossModel) ghKeys() string {
	g := c.ghReg
	switch {
	case !g.list:
		return tGhInputKeys.In(c.lang)
	case g.filtering:
		return tGhFilterKeys.In(c.lang)
	}
	return tGhListKeys.In(c.lang)
}

// localMark is how the list marks where r is.
func (c *CrossModel) localMark(r readmodel.OwnerRepo) string {
	g := c.ghReg
	l, ok := g.looks[strings.ToLower(string(r.GitHub))]
	switch {
	case !ok:
		return ""
	case l.Registered:
		return tGhRegistered.In(c.lang)
	case len(l.Places) > 1:
		return tGhLocalTwo.F(c.lang, len(l.Places))
	case l.Local == readmodel.LocalBare:
		return tGhLocalBare.In(c.lang)
	case l.Local == readmodel.LocalOK:
		return tGhLocalHere.In(c.lang)
	case l.Local == readmodel.LocalUnreadable:
		return tGhLocalBad.In(c.lang)
	}
	return own("—")
}

func (c *CrossModel) renderGh() string {
	g := c.ghReg
	w := max(c.width, 20)
	tabs, chosen := tGhTabs.In(c.lang), tGhChosen.F(c.lang, len(g.chosen))
	header := spread(tabs, chosen, w-1)
	title := ""
	if more := tabs + "   " + tGhTabsKeys.In(c.lang); g.list && !g.filtering && cellWidth(more) <= w-1 {
		// The keys the line below leaves out (design-screens.md 2.10) on the header's
		// line; the count goes to the panel's title.
		header, title = more, chosen
	}
	keys := c.ghKeys()
	// The owner, the filter and the repositories in a panel (#209).
	return c.frame(header, c.inPanel(title, keys, c.ghLines), keys)
}

// ghLines are the lines of the screen to register from GitHub in room lines of w cells:
// the owner typed, the filter, then the repositories read, the cursor's whole.
func (c *CrossModel) ghLines(w, room int) []string {
	g := c.ghReg
	cursor := ""
	if !g.list {
		cursor = caretBar()
	}
	owner := tGhOwner.F(c.lang, g.input+cursor)
	if g.got != nil && g.loading == "" {
		ago := int(c.opt.Now().Sub(g.got.ReadAt).Minutes())
		read := tGhReadNow.In(c.lang)
		if ago > 0 {
			read = tGhReadAgo.N(c.lang, ago, ago)
		}
		owner = spread(owner, stDim.Render(read), w-1)
	}
	body := []string{owner}
	if g.filtering || g.filter != "" {
		fc := ""
		if g.filtering {
			fc = caretBar()
		}
		body = append(body, " / "+g.filter+fc)
	}
	body = append(body, rule("", w))
	if g.noGitHub {
		body = append(body, stWarn.Render(" "+tGhNoGitHub.In(c.lang)))
	}
	switch {
	case g.loading != "":
		body = append(body, tGhReading.F(c.lang, termsafe.Visible(g.loading)))
	case g.err != "":
		body = append(body, stErr.Render(" "+g.err))
	case g.got == nil:
		body = append(body, stDim.Render(tGhHint.In(c.lang)))
	}
	rows := g.rows()
	var tail []string
	if g.got != nil && g.loading == "" {
		if len(rows) == 0 {
			body = append(body, tGhNoRows.In(c.lang))
		}
		if !g.noSize {
			t := tGhTotal.F(c.lang, termsafe.Visible(g.got.Owner.String()), g.got.Total)
			if g.got.HiddenArchived > 0 {
				t += "  " + tGhHidden.N(c.lang, g.got.HiddenArchived, g.got.HiddenArchived)
			}
			if g.got.More > 0 {
				t += "  " + tGhMore.N(c.lang, g.got.More, g.got.More)
			}
			tail = append(tail, stDim.Render(t))
		}
	}
	nw := 4
	for _, r := range rows {
		nw = max(nw, cellWidth(string(r.GitHub)))
	}
	nw = min(nw, 36)
	room = max(room-len(body)-len(tail)-1, 1)
	if g.loading != "" || g.err != "" {
		rows = nil
	}
	g.cursor = max(min(g.cursor, len(rows)-1), 0)
	// On a screen with room, a repository takes 2 lines (#206): the box and owner/name,
	// then dim where it is here, its size and its kind.
	tall := tallRows(room)
	h := 1
	if tall {
		h = 2
	}
	g.page = max(room/h, 1) // what the paging keys move (ghRoom)
	list := uniformView(len(rows), h, &g.off, g.cursor, room, w, g.list, func(i int) []string {
		r := rows[i]
		k := strings.ToLower(string(r.GitHub))
		box := "[ ]"
		if _, ok := g.chosen[k]; ok {
			box = "[x]"
		}
		reg := g.registered(r)
		if reg {
			box = "   "
		}
		mark := c.localMark(r)
		var tags []string
		if mark == own("—") {
			if g.noSize {
				tags = append(tags, tGhSizeUnknown.In(c.lang))
			} else {
				tags = append(tags, sizeText(r.DiskKiB))
			}
		}
		switch {
		case r.Visibility == "INTERNAL":
			tags = append(tags, "internal")
		case r.Private:
			tags = append(tags, "private")
		}
		if r.Fork {
			tags = append(tags, tGetFork.In(c.lang))
		}
		if r.Archived {
			tags = append(tags, tGetArchived.In(c.lang))
		}
		if tall {
			head := cut("   "+box+" "+termsafe.Visible(string(r.GitHub)), w)
			if reg {
				head = stDim.Render(head)
			}
			return []string{head, metaLine("       ", w, append([]string{mark}, tags...)...)}
		}
		line := cut("   "+box+" "+fit(termsafe.Visible(string(r.GitHub)), nw)+"  "+fit(mark, 14)+" "+strings.Join(tags, "  "), w)
		if reg {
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

// renderGet draws the confirmation before ghq get (design-github.md 3 章).
func (c *CrossModel) renderGet() string {
	p := c.getAsk
	w := max(c.width, 20)
	title, keys := tGetTitle.In(c.lang), tGetKeys.In(c.lang)
	if p.row {
		title, keys = tGetTitleRow.In(c.lang), tGetKeysRow.In(c.lang)
	}
	nw := 4
	for _, r := range p.rows {
		nw = max(nw, cellWidth(r.gh))
	}
	nw = min(nw, 36)
	var body, notes []string
	lfs := false
	for _, r := range p.rows {
		line := "   " + fit(termsafe.Visible(r.gh), nw) + "  "
		switch {
		case r.here:
			line += tGetHere.In(c.lang)
		case r.err != "":
			line += stErr.Render(tGetCannot.F(c.lang, r.err))
		default:
			size := tGhSizeUnknown.In(c.lang)
			if r.plan.SizeKnown {
				size, lfs = sizeText(r.plan.DiskKiB), true
			}
			line += tGetMissing.F(c.lang, size)
			if r.plan.Fork {
				line += "  " + tGetFork.In(c.lang)
			}
			if r.plan.Archived {
				line += "  " + tGetArchived.In(c.lang)
			}
			notes = append(notes, tGetDest.F(c.lang, termsafe.Visible(r.plan.Shown)), tGetCommand.F(c.lang, termsafe.Visible(r.plan.Command)))
		}
		body = append(body, line)
	}
	body = append(body, rule("", w))
	body = append(body, notes...)
	if lfs {
		body = append(body, stDim.Render(tGetLFS.In(c.lang)))
	}
	body = append(body, tGetTerminal.In(c.lang))
	return c.frame(title, body, keys)
}
