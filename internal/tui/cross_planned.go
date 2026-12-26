package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The cross-repo view's 「PR 予定」 (openspec/changes/cross-planned design.md 4 章): the
// worktrees, under the place set with p, of the registered repositories whose branch has
// no change yet (app.Cross.Planned, only read); enter on one starts its review in the
// repository's screen once the user said yes (4.2); p sets or takes away the place (4.3).

type (
	plannedMsg  = late.Reply[crossTicket, plannedRead]
	plannedRead struct {
		p   readmodel.StatusPlanned
		err error
	}
	plannedTickMsg struct{}
	// plannedStartedMsg is the review of a planned branch started (or not) in the screen
	// gone into.
	plannedStartedMsg struct {
		head termsafe.Text
		// lower are the branches of the layers under it started before it.
		lower                          []string
		err                            error
		late.Reply[startPlace, string] // the change, the one there already when err says so
	}
	// planBasesMsg is what the branch of a planAsk may be stacked on.
	planBasesMsg = late.Reply[planTicket, planBases]
	// planTicket is the confirmation asked for.
	planTicket struct {
		view crossTicket
		ask  *planAsk
	}
	planBases struct {
		b   readmodel.BaseChoices
		err error
	}
)

// planAsk is the confirmation to start the review of a planned branch.
type planAsk struct {
	repo   string // the registered name
	row    readmodel.PlannedRow
	create bool // the repository has no store: it is made
	// reading: what it may be stacked on is being read. pick is the choice of it (stacked-prs
	// design-tui.md 11 章): nil while it is read, and for a branch with the default branch
	// only, asked as before.
	reading bool
	pick    *basePick
}

// placeForm is the form of the repository whose places p sets (openspec/changes/
// mcp-repos-bare design-mcp.md 4.1).
type placeForm int

const (
	placeNormal placeForm = iota // one place relative to the repository
	placeBare12                  // a bare .git or .bare: right under it always, and places written
	placeBare3                   // a bare name.git: absolute places only
)

// placeInput is p's entry of the worktrees' place.
type placeInput struct {
	text string
	// key is the registered repository whose own place p sets (openspec/changes/
	// ghq-anywhere design-tui.md 4 章); "" for P, the default of every repository.
	key string
	// form is the repository's form (placeNormal for P).
	form placeForm
	// orig are the places when p was pressed: enter on them unchanged writes nothing.
	orig []string
	// mcpFor is the text whose saving was said to stop [mcp] repos: enter on it again saves.
	mcpFor string
}

// The texts of p (design-tui.md 4 章, mcp-repos-bare design-mcp.md 4.1).
var (
	tRepoPlaceTitle   = i18n.New(" %s の PR 予定の場所: worktree を置くフォルダ (リポジトリの中の相対パス)", " Planned PRs' place of %s: the folder of its worktrees (relative to the repository)")
	tRepoPlaceAbs     = i18n.New(" %s の worktree の置き場所: worktree を置くフォルダ (絶対パス、, で区切って %d か所まで)", " Places of %s's worktrees: the folders of its worktrees (absolute paths, up to %d, separated by ,)")
	tRepoPlaceBare    = i18n.New(" %[1]s の worktree の置き場所 (%[1]s の直下はいつも探します。足す場所を , で区切って書きます)", " Places of %[1]s's worktrees (right under %[1]s is always looked in; write the places to add, separated by ,)")
	tRepoPlaceBareTip = i18n.New("   相対は %s の下、絶対パスも書けます (%d か所まで)", "   relative ones are under %s; absolute paths may be written too (up to %d)")
	tRepoPlaceOld     = i18n.New(" 2 か所以上を保存すると、古い yugao では登録を読めなくなります", " With 2 places or more saved, an older yugao cannot read the registration")
	tRepoPlaceMCPOff  = i18n.New(" この置き場所では MCP の [mcp] repos が使えなくなります (もう一度 enter で保存)", " With these places the MCP server's [mcp] repos can no longer be used (enter again saves)")
	tRepoPlaceEmpty   = i18n.New(" 空にすると既定に戻します (P で決めた場所。bare の .git・.bare の形はリポジトリの直下)。", " Empty puts the default back (the place set with P; right under the repository for a bare .git or .bare).")
	tRepoPlaceSaved   = i18n.New(" 設定 (%s) に保存し、リポジトリと worktree には何も書きません。", " It is saved in the settings (%s); nothing is written to the repository or its worktrees.")
	tRepoPlaceSet     = i18n.New("%s の PR 予定の場所を %s にしました", "the planned PRs' place of %s is now %s")
	tRepoPlaceReset   = i18n.New("%s の PR 予定の場所を既定に戻しました", "the planned PRs' place of %s is the default again")
	tRepoPlaceSame    = i18n.New("置き場所は変わっていません", "the places are unchanged")
	tRepoPlaceKeys    = i18n.New("enter 保存  esc やめる", "enter save  esc cancel")
	tRepoPlaceRow     = i18n.New("リポジトリの行の上で押してください (P は全体の既定)", "press it on a repository's row (P sets the default of all)")
	tRepoPlaceCLI     = i18n.New("この置き場所は CLI で直してください (yugao repos set-worktrees)", "fix these places with the CLI (yugao repos set-worktrees)")
	tRepoPlaceBlank   = i18n.New("空の置き場所があります (, の間に場所を書いてください)", "a place is empty (write one between the commas)")
	tRepoPlaceOne     = i18n.New("ふつうの形の置き場所は 1 か所です", "a normal repository has one place")
	tPlacesUnusable   = i18n.New("使えない置き場所 %d", "%d unusable places")
)

// askRepoPlace is p: the entry of the places of the registered repository key's
// worktrees, with their value now joined with ", " (design-mcp.md 4.1). Places that ,
// cannot give back as they are (holding , or spaces around) are left to the CLI.
func (c *CrossModel) askRepoPlace(key string) tea.Cmd {
	if c.reg.Refused != "" {
		c.status, c.isErr = c.reg.Refused, true
		return nil
	}
	if !c.reg.ok {
		return nil
	}
	for _, r := range c.reg.Repos {
		if key == "" || r.RepoKey() != key {
			continue
		}
		for _, p := range r.Worktrees {
			if strings.Contains(p, ",") || strings.TrimSpace(p) != p {
				c.status, c.isErr = tRepoPlaceCLI.In(c.lang), true
				return nil
			}
		}
		form := placeNormal
		switch {
		case r.Form == app.FormBare && r.NeedsPlace:
			form = placeBare3
		case r.Form == app.FormBare:
			form = placeBare12
		}
		c.place = &placeInput{key: key, text: strings.Join(r.Worktrees, ", "), form: form, orig: slices.Clone(r.Worktrees)}
		return nil
	}
	c.setStatus(tRepoPlaceRow.In(c.lang))
	return nil
}

// splitPlaces are the places written in text, separated by , with the spaces around
// them taken (none for an empty text); ok is false when one is empty.
func splitPlaces(text string) (places []string, ok bool) {
	if strings.TrimSpace(text) == "" {
		return nil, true
	}
	for _, p := range strings.Split(text, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, false
		}
		places = append(places, p)
	}
	return places, true
}

// placeEnter is enter on a repository's places: they are checked (app.Cross.
// CheckRepoWorktrees) and written, once more enter was pressed when saving them stops
// [mcp] repos. Unchanged places write nothing.
func (c *CrossModel) placeEnter(p *placeInput) tea.Cmd {
	places, ok := splitPlaces(p.text)
	switch {
	case !ok:
		c.status, c.isErr = tRepoPlaceBlank.In(c.lang), true
		return nil
	case p.form == placeNormal && len(places) > 1:
		c.status, c.isErr = tRepoPlaceOne.In(c.lang), true
		return nil
	case slices.Equal(places, p.orig):
		c.place = nil
		c.setStatus(tRepoPlaceSame.In(c.lang))
		return nil
	case p.mcpFor != "" && p.mcpFor == p.text:
		c.place = nil
		return c.writeRepoPlace(p.key, places)
	}
	cross, at, ctx := c.opt.Cross, c.placeTicket(p), c.ctx
	return func() tea.Msg {
		chk, err := cross.CheckRepoWorktrees(ctx, me, at.key, places)
		return late.Of(at, placeChecked{places: places, check: chk, err: err})
	}
}

type (
	// placeCheckedMsg is places checked before they are written.
	placeCheckedMsg = late.Reply[placeTicket, placeChecked]
	// placeTicket is the entry of the repository key's places, with the text checked.
	placeTicket struct {
		view      crossTicket
		key, text string
	}
	placeChecked struct {
		places []string
		check  app.PlaceCheck
		err    error
	}
)

func (c *CrossModel) placeTicket(p *placeInput) placeTicket {
	return placeTicket{view: c.ticket(), key: p.key, text: p.text}
}

// gotPlaceChecked writes the places checked, unless the entry changed meanwhile; saving
// them stopping [mcp] repos is said first, for enter again.
func (c *CrossModel) gotPlaceChecked(got placeCheckedMsg) tea.Cmd {
	p := c.place
	if p == nil {
		return nil
	}
	msg, ok := got.Take(late.At(c.placeTicket(p)))
	if !ok {
		return nil
	}
	switch {
	case msg.err != nil:
		c.status, c.isErr = i18n.Message(c.lang, msg.err), true
		return nil
	case msg.check.MCPOff:
		p.mcpFor = p.text
		c.status, c.isErr = strings.TrimSpace(tRepoPlaceMCPOff.In(c.lang)), true
		return nil
	}
	c.place = nil
	return c.writeRepoPlace(p.key, msg.places)
}

// writeRepoPlace writes the places of key's worktrees (none: the default) and reads the
// registration again.
func (c *CrossModel) writeRepoPlace(key string, places []string) tea.Cmd {
	cross, at, ctx := c.opt.Cross, c.ticket(), c.ctx
	name := c.repoLabel(key, "")
	done := tRepoPlaceReset.F(c.lang, name)
	if len(places) > 0 {
		done = tRepoPlaceSet.F(c.lang, name, termsafe.Visible(strings.Join(places, ", ")))
	}
	return c.track(func() tea.Msg {
		err := cross.SetRepoWorktrees(ctx, me, key, places)
		return crossWriteMsg{err: err, Reply: late.Of(at, crossWritten{status: done})}
	})
}

// maxPlaceRunes bounds what p's entry takes.
const maxPlaceRunes = 100

// maxAbsPlaceRunes bounds what p's entry takes of a name.git's absolute place.
const maxAbsPlaceRunes = 1024

func (c *CrossModel) plannedTick() tea.Cmd {
	if c.opt.PlannedPoll < 0 {
		return nil
	}
	return tea.Tick(c.opt.PlannedPoll, func(time.Time) tea.Msg { return plannedTickMsg{} })
}

// readPlanned reads the planned branches again, when the folder has a place for them (none
// is read, and none shown, without one). One asked for while one runs follows it.
func (c *CrossModel) readPlanned() tea.Cmd {
	if !c.reg.ok || !c.reg.HasPlanned() || c.reg.Refused != "" {
		c.planned = nil
		return nil
	}
	if c.inner != nil || c.way.on() || c.opt.Cross == nil {
		return nil
	}
	if c.planBusy {
		c.planAgain = true
		return nil
	}
	c.planBusy = true
	at, ctx, cross := c.ticket(), c.bg, c.opt.Cross
	return func() tea.Msg {
		p, err := cross.Planned(ctx)
		return late.Of(at, plannedRead{p: p, err: err})
	}
}

// gotPlanned shows the planned branches read, unless the view went into a repository
// meanwhile.
func (c *CrossModel) gotPlanned(got plannedMsg) tea.Cmd {
	c.planBusy = false
	msg, ok := got.Take(c.slot())
	if !ok {
		c.planAgain = false
		return c.next()
	}
	switch {
	case errors.Is(msg.err, app.ErrPlannedRunning), errors.Is(msg.err, context.Canceled):
	case msg.err != nil:
		p := readmodel.PlannedNotRead(msg.err.Error())
		c.planned = &p
	default:
		p := msg.p
		c.planned = &p
	}
	if !c.reg.HasPlanned() {
		c.planned = nil // taken away while it was read
	}
	c.clamp()
	if c.planAgain {
		c.planAgain = false
		return tea.Batch(c.readPlanned(), c.next())
	}
	return c.next()
}

// plannedCount is how many planned branches there are, after those already shown in 自分の PR.
func (c *CrossModel) plannedCount() int {
	_, _, p := c.mineRows()
	if p == nil || p.State != readmodel.PlannedOK || !c.reg.HasPlanned() {
		return 0
	}
	return len(p.Rows) + p.More
}

// askPlanned is enter on a planned branch: the confirmation, when the repository's store
// as last read allows starting (design.md 4.2).
func (c *CrossModel) askPlanned(it crossItem) tea.Cmd {
	name := c.repoLabel(it.repo, "")
	cr, ok := c.repos[it.repo]
	switch {
	case !ok:
		c.setStatus(tCrossReading.F(c.lang, name))
		return nil
	case cr.Status == readmodel.CrossOlder:
		c.status, c.isErr = tPlanOlder.F(c.lang, name), true
		return nil
	case cr.Status != readmodel.CrossOK && cr.Status != readmodel.CrossNoData:
		c.status, c.isErr = name+": "+cr.Reason.String(), true
		return nil
	}
	a := &planAsk{repo: it.repo, row: *it.plan, create: cr.Status == readmodel.CrossNoData}
	c.planAsk = a
	read := c.opt.PlannedBases
	if read == nil {
		return nil
	}
	a.reading = true
	entries := readmodel.StackEntriesWithLists(cr.StackEntries, it.repo, c.others)
	at, ctx, dir, branch := planTicket{view: c.ticket(), ask: a}, c.ctx, a.row.OpenDir().String(), a.row.Head.String()
	return func() tea.Msg {
		b, err := read(ctx, at.ask.repo, dir, branch, entries)
		return late.Of(at, planBases{b: b, err: err})
	}
}

// gotPlanBases puts what the planned branch may be stacked on on its confirmation. With
// the default branch only, or when git cannot tell, it asks as before (the start checks
// the branch again, and says what is wrong with it).
func (c *CrossModel) gotPlanBases(got planBasesMsg) {
	a := c.planAsk
	msg, ok := got.Take(late.At(planTicket{view: c.ticket(), ask: a}))
	if !ok || a == nil {
		return
	}
	a.reading = false
	if msg.err == nil && len(msg.b.Near()) > 0 {
		a.pick = newBasePick(msg.b, 0)
	}
}

// planAskKey is a key on the confirmation: y starts, anything else does not (with the
// choice of the base, j, k and space make it, and only esc, q and n give up).
func (c *CrossModel) planAskKey(s string) tea.Cmd {
	a := c.planAsk
	yes := s == "y" || s == "Y"
	if a.reading && s != "esc" && s != "q" && s != "n" && s != "N" {
		return nil // (what it would be stacked on is not shown yet)
	}
	if a.pick != nil && yes {
		if _, ok := c.planPickBody(); !ok {
			c.setStatus(tPlanPickLow.In(c.lang))
			return nil
		}
	}
	if a.pick != nil && !yes {
		switch s {
		case "j", "down":
			a.pick.move(1)
			return nil
		case "k", "up":
			a.pick.move(-1)
			return nil
		case "space", " ":
			a.pick.toggle()
			return nil
		case "esc", "q", "n", "N":
		default:
			return nil
		}
	}
	c.planAsk = nil
	if !yes {
		c.setStatus(tCancelled.In(c.lang))
		return nil
	}
	row := a.row
	req := enterReq{name: a.repo, plan: &row, create: a.create}
	if a.pick != nil {
		req.planBase, req.planLower = a.pick.at().Branch, a.pick.together()
	}
	return c.enter(req)
}

var (
	tPlanPickTitle = i18n.New("始める %s %s の %s   PR 予定", "Start %s %[3]s of %[2]s   planned PR")
	tPlanPickKeys  = i18n.New("y 始める  j/k base を選ぶ  space 一緒に始める段  esc やめる", "y start  j/k pick the base  space layers started together  esc cancel")
	tPlanPickLow   = i18n.New("画面が低くて、始めるものを出しきれません。高くしてから y を押します", "the screen is too low to show what is started: make it taller, then y")
	tPlanReading   = i18n.New("積む先の候補を読んでいます…", "reading what it may be stacked on…")
	tPlanLowerDone = i18n.New("%s のレビューを始めました (下の %s も)", "the review of %s started (and of %s under it)")
	tPlanLowerPart = i18n.New("%s は始めました。%s は始められませんでした: %s", "%s started, but %s could not be: %s")
)

// renderPlanPick draws the confirmation with the choice of the base (stacked-prs
// design-tui.md 11 章).
func (c *CrossModel) renderPlanPick() string {
	body, _ := c.planPickBody()
	header := " " + tPlanPickTitle.F(c.lang, gl().Rule, c.repoLabel(c.planAsk.repo, ""), oneLine(c.planAsk.row.Branch))
	return c.frame(header, body, tPlanPickKeys.In(c.lang))
}

// planPickBody are the confirmation's lines. Where they have no room, how the layers stand
// is left out, then all but the bases and what y starts. ok is false when not even that is
// on the screen: y does not start what is not shown.
func (c *CrossModel) planPickBody() (body []string, ok bool) {
	a, l, w := c.planAsk, c.lang, max(c.width, 20)
	branch := oneLine(a.row.Branch)
	top := []string{
		"   head  " + branch + " @ " + shortOID(a.pick.b.HeadOID) + " (" + oneLine(a.row.Worktree) + ")",
		tPlanTitleLabel.In(l) + branch + tPlanTitleNote.In(l),
	}
	var create []string
	if a.create {
		create = []string{stWarn.Render(tPlanCreate.F(l, c.repoLabel(a.repo, "")))}
	}
	top = append(append(top, create...), a.pick.rows(l, w)...)
	bottom := a.pick.lowerRows(l, w)
	for _, s := range wrap(tBaseTitles.In(l), " ", w) {
		bottom = append(bottom, stDim.Render(s))
	}
	// (frame's own lines: the header, the two rules and the status.)
	keys := tPlanPickKeys.In(l)
	room := max(c.height, 6) - 4 - len(c.fitHereLines(keys)) - len(c.keyLines(keys))
	top = top[:len(top):len(top)]
	if body = append(append(top, a.pick.figure(l, w, tBaseStarting.In(l))...), bottom...); len(body) <= room {
		return body, true
	}
	if body = append(top, bottom...); len(body) <= room {
		return body, true
	}
	return a.pick.short(l, w, room, create)
}

// renderPlanAsk draws the confirmation (design.md 4.2).
func (c *CrossModel) renderPlanAsk() string {
	a := c.planAsk
	if a.pick != nil {
		return c.renderPlanPick()
	}
	name := c.repoLabel(a.repo, "")
	branch := oneLine(a.row.Branch)
	base := fit(tPlanBaseDefault.In(c.lang), 30) + tPlanBaseNote.In(c.lang)
	if a.reading {
		base = stDim.Render(tPlanReading.In(c.lang))
	}
	body := []string{
		tPlanAsk.F(c.lang, name, branch),
		"",
		"   head  " + fit(branch, 30) + " (" + oneLine(a.row.Worktree) + ")",
		"   base  " + base,
		tPlanTitleLabel.In(c.lang) + fit(branch, 30) + tPlanTitleNote.In(c.lang),
	}
	if a.create {
		body = append(body, "", stWarn.Render(tPlanCreate.F(c.lang, name)))
	}
	body = append(body, "", stDim.Render(tPlanNoTouch.In(c.lang)))
	return c.frame(c.header(max(c.width, 20)), body, tPlanKeys.F(c.lang, name))
}

// askPlace is p (design.md 4.3): the entry of the place when there is none, else whether
// to take it away (e changes it).
func (c *CrossModel) askPlace() tea.Cmd {
	if c.reg.Refused != "" {
		c.status, c.isErr = c.reg.Refused, true
		return nil
	}
	if !c.reg.ok {
		return nil
	}
	if c.reg.Worktrees == "" {
		c.place = &placeInput{text: ".worktrees"}
		return nil
	}
	cur := c.reg.Worktrees
	c.confirm = &confirmState{text: tPlaceAskOff.In(c.lang),
		yes: func() tea.Cmd { return c.writePlace("", tPlaceOff.In(c.lang)) },
		keys: map[string]func() tea.Cmd{"e": func() tea.Cmd {
			c.place = &placeInput{text: cur}
			return nil
		}}}
	return nil
}

// writePlace writes the folder's worktrees' place (dir, "" none) and reads the
// registration again.
func (c *CrossModel) writePlace(dir, done string) tea.Cmd {
	cross, at, ctx := c.opt.Cross, c.ticket(), c.ctx
	return c.track(func() tea.Msg {
		err := cross.SetWorktrees(ctx, me, dir)
		return crossWriteMsg{err: err, Reply: late.Of(at, crossWritten{status: done})}
	})
}

// placeKey edits the place: typed text, backspace, enter writes it, esc gives up.
func (c *CrossModel) placeKey(k tea.KeyPressMsg) tea.Cmd {
	p := c.place
	switch k.String() {
	case "esc":
		c.place = nil
		c.setStatus(tCancelled.In(c.lang))
	case "enter":
		dir := strings.TrimSpace(p.text)
		if p.key != "" {
			return c.placeEnter(p)
		}
		if dir == "" {
			c.status, c.isErr = tPlaceEmpty.In(c.lang), true
			return nil
		}
		c.place = nil
		return c.writePlace(dir, tPlaceSet.F(c.lang, termsafe.Visible(dir)))
	default:
		p.entry().key(&p.text, k)
	}
	return nil
}

// entry is how the place's text is typed.
func (p *placeInput) entry() lineInput {
	if p.form != placeNormal {
		return absPlaceEntry
	}
	return placeEntry
}

// renderPlace draws p's entry.
func (c *CrossModel) renderPlace() string {
	if p := c.place; p.key != "" {
		name := c.repoLabel(p.key, "")
		title := tRepoPlaceTitle.F(c.lang, name)
		var tip []string
		switch p.form {
		case placeBare3:
			title = tRepoPlaceAbs.F(c.lang, name, app.MaxRepoPlaces)
		case placeBare12:
			title = tRepoPlaceBare.F(c.lang, name)
			tip = append(tip, tRepoPlaceBareTip.F(c.lang, name, app.MaxRepoPlaces))
		}
		body := append([]string{title, "", "   > " + p.text + caretBar()}, tip...)
		if places, _ := splitPlaces(p.text); len(places) > 1 && p.form != placeNormal {
			body = append(body, stWarn.Render(tRepoPlaceOld.In(c.lang)))
		}
		if p.mcpFor != "" && p.mcpFor == p.text {
			body = append(body, stWarn.Render(tRepoPlaceMCPOff.In(c.lang)))
		}
		body = append(body, "", tRepoPlaceEmpty.In(c.lang),
			tRepoPlaceSaved.F(c.lang, termsafe.Visible(termsafe.String(c.opt.ConfigFile))))
		return c.frame(c.header(max(c.width, 20)), body, tRepoPlaceKeys.In(c.lang))
	}
	body := []string{
		tPlannedPlaceTitle.In(c.lang),
		"",
		"   > " + c.place.text + caretBar(),
		"",
		tPlaceAll.F(c.lang, c.folderName()),
		tPlaceSaved.F(c.lang, termsafe.Visible(termsafe.String(c.opt.ConfigFile))),
	}
	return c.frame(c.header(max(c.width, 20)), body, tPlannedPlaceKeys.In(c.lang))
}

// startPlanned starts the review of the planned branch head in the screen gone into
// (design.md 4.2 の 4, user:tui), titled head, and opens its overview: a live change of
// head already is opened instead.
func (m *Model) startPlanned(head termsafe.Text) tea.Cmd { return m.startPlannedOn(head, "", nil) }

// startPlannedOn is startPlanned on base ("" the repository's default branch), the layers
// lower under it (the bottom one first, each titled by its branch too) started before it.
func (m *Model) startPlannedOn(head, base termsafe.Text, lower []readmodel.BaseCandidate) tea.Cmd {
	rv := m.opt.Review
	if rv == nil {
		return nil
	}
	m.setStatus(tPlanStarting.F(m.lang, oneLine(head)))
	at := m.startPlace()
	return m.track(func() tea.Msg {
		in := app.StartStackInput{StartInput: app.StartInput{Head: head.String(), Base: base.String(), Title: head.String()}}
		for _, x := range lower {
			in.Lower = append(in.Lower, app.StartInput{Head: x.Branch.String(), Base: x.Under.String(), Title: x.Branch.String()})
		}
		var c review.Change
		var started []string
		var err error
		if len(in.Lower) == 0 {
			c, err = rv.StartReview(m.ctx, me, in.StartInput)
		} else {
			c, started, err = rv.StartStack(m.ctx, me, in)
		}
		id := string(c.ID)
		var ex *app.ExistsError
		if errors.As(err, &ex) {
			id = ex.ID
		}
		return plannedStartedMsg{head: head, lower: started, err: err, Reply: late.Of(at, id)}
	})
}

func (msg plannedStartedMsg) apply(m *Model) tea.Cmd { return m.gotPlannedStarted(msg) }

func (m *Model) gotPlannedStarted(msg plannedStartedMsg) tea.Cmd {
	var ex *app.ExistsError
	lower := termsafe.Visible(strings.Join(msg.lower, ", "))
	switch {
	case errors.As(msg.err, &ex):
		m.setStatus(tPlanExists.F(m.lang, oneLine(msg.head)))
	case msg.err != nil && lower != "":
		// The layers started before it stay.
		m.setErr(i18n.Errorf(tPlanLowerPart, lower, oneLine(msg.head), i18n.Message(m.lang, msg.err)))
		return m.reload()
	case msg.err != nil:
		m.setErr(msg.err)
		return m.reload()
	case lower != "":
		m.setStatus(tPlanLowerDone.F(m.lang, oneLine(msg.head), lower))
	default:
		m.setStatus(tPlanStarted.F(m.lang, oneLine(msg.head)))
	}
	cmd, _ := m.openStarted(msg.Reply)
	return cmd
}
