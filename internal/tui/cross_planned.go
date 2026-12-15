package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's 「PR 予定」 (openspec/changes/cross-planned design.md 4 章): the
// worktrees, under the place set with p, of the registered repositories whose branch has
// no change yet (app.Cross.Planned, only read); enter on one starts its review in the
// repository's screen once the user said yes (4.2); p sets or takes away the place (4.3).

type (
	plannedMsg struct {
		gen int
		p   readmodel.StatusPlanned
		err error
	}
	plannedTickMsg struct{}
	// plannedStartedMsg is the review of a planned branch started (or not) in the screen
	// gone into.
	plannedStartedMsg struct {
		head termsafe.Text
		id   string
		err  error
	}
)

// planAsk is the confirmation to start the review of a planned branch.
type planAsk struct {
	repo   string // the registered name
	row    readmodel.PlannedRow
	create bool // the repository has no store: it is made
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
	if !c.regOK {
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
	cross, gen, ctx, key, text := c.opt.Cross, c.gen, c.ctx, p.key, p.text
	return func() tea.Msg {
		chk, err := cross.CheckRepoWorktrees(ctx, me, key, places)
		return placeCheckedMsg{gen: gen, key: key, text: text, places: places, check: chk, err: err}
	}
}

// placeCheckedMsg is places checked before they are written.
type placeCheckedMsg struct {
	gen       int
	key, text string
	places    []string
	check     app.PlaceCheck
	err       error
}

// gotPlaceChecked writes the places checked, unless the entry changed meanwhile; saving
// them stopping [mcp] repos is said first, for enter again.
func (c *CrossModel) gotPlaceChecked(msg placeCheckedMsg) tea.Cmd {
	p := c.place
	if msg.gen != c.gen || p == nil || p.key != msg.key || p.text != msg.text {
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
	return c.writeRepoPlace(msg.key, msg.places)
}

// writeRepoPlace writes the places of key's worktrees (none: the default) and reads the
// registration again.
func (c *CrossModel) writeRepoPlace(key string, places []string) tea.Cmd {
	cross, gen, ctx := c.opt.Cross, c.gen, c.ctx
	name := c.repoLabel(key, "")
	done := tRepoPlaceReset.F(c.lang, name)
	if len(places) > 0 {
		done = tRepoPlaceSet.F(c.lang, name, termsafe.Visible(strings.Join(places, ", ")))
	}
	return func() tea.Msg {
		err := cross.SetRepoWorktrees(ctx, me, key, places)
		return crossWriteMsg{gen: gen, status: done, err: err}
	}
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
	if !c.regOK || !c.reg.HasPlanned() || c.reg.Refused != "" {
		c.planned = nil
		return nil
	}
	if c.inner != nil || c.waitIn != nil || c.opening != "" || c.opt.Cross == nil {
		return nil
	}
	if c.planBusy {
		c.planAgain = true
		return nil
	}
	c.planBusy = true
	gen, ctx, cross := c.gen, c.bg, c.opt.Cross
	return func() tea.Msg {
		p, err := cross.Planned(ctx)
		return plannedMsg{gen: gen, p: p, err: err}
	}
}

// gotPlanned shows the planned branches read, unless the view went into a repository
// meanwhile.
func (c *CrossModel) gotPlanned(msg plannedMsg) tea.Cmd {
	c.planBusy = false
	if msg.gen != c.gen || c.inner != nil {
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

// plannedSection is the section of the planned branches, between the own changes and the
// others' pull requests (cross-planned design.md 4.1, cross-organize design.md 1.1): nil
// when the registration has no place for them.
func (c *CrossModel) plannedSection(p *readmodel.StatusPlanned, m readmodel.CrossMatch, on bool, nw, w int, labels map[string]string) *crossSection {
	if !c.regOK || !c.reg.HasPlanned() || c.reg.Refused != "" {
		return nil
	}
	s := &crossSection{id: secPlanned, count: -1}
	if c.planBusy {
		s.extra = "  (読んでいます…)"
	}
	switch {
	case (p == nil || p.State != readmodel.PlannedOK) && on:
		return nil // no row passes (design.md 1.2)
	case p == nil:
		s.add(stDim.Render("  読んでいます…"), nil)
		return s
	case p.State != readmodel.PlannedOK:
		s.add(stWarn.Render(" "+p.Reason.String()), nil)
		return s
	}
	if len(p.Rows) == 0 && p.More == 0 {
		s.add("  PR 予定のブランチはありません", nil)
	}
	for _, row := range p.Rows {
		if !m.Planned(row) {
			continue
		}
		row := row
		s.add(c.plannedLine(row, nw, w, labels), &crossItem{kind: itemPlanned, repo: row.RepoKey(), plan: &row})
	}
	s.count, s.total = s.rows(), len(p.Rows)
	if on && s.count == 0 {
		return nil
	}
	if p.More > 0 {
		s.add(stDim.Render("  ほか "+countWord(p.More)+" 件"), nil)
	}
	for _, n := range p.Notes {
		if s2 := plannedNoteText(n); s2 != "" && (!on || m.Planned(readmodel.PlannedRow{Key: n.Key, Repo: n.Repo})) {
			s.add("  "+nameCol(labelOf(labels, n.RepoKey(), n.Repo), nw)+stDim.Render(s2), nil)
		}
	}
	return s
}

// plannedLine is a planned branch's row: "  api    add-cache        .worktrees/add-cache".
func (c *CrossModel) plannedLine(r readmodel.PlannedRow, nw, w int, labels map[string]string) string {
	bw := 30
	if w >= 120 {
		bw = 50
	}
	return cut("  "+nameCol(labelOf(labels, r.RepoKey(), r.Repo), nw)+fit(oneLine(r.Branch), bw)+" "+oneLine(r.Worktree), w)
}

// plannedNoteText is what of a repository is not a row: why it was not read, or its counts.
func plannedNoteText(n readmodel.PlannedNote) string {
	if n.Text != "" {
		return oneLine(n.Text)
	}
	var s []string
	if n.Excluded > 0 {
		s = append(s, "対象外 "+countWord(n.Excluded))
	}
	if n.NoBranch > 0 {
		s = append(s, "ブランチなし "+countWord(n.NoBranch))
	}
	if n.More > 0 {
		s = append(s, "ほか "+countWord(n.More)+" 件")
	}
	if n.Unusable > 0 {
		s = append(s, tPlacesUnusable.F(i18n.Default(), n.Unusable))
	}
	return strings.Join(s, "・")
}

// askPlanned is enter on a planned branch: the confirmation, when the repository's store
// as last read allows starting (design.md 4.2).
func (c *CrossModel) askPlanned(it crossItem) tea.Cmd {
	name := c.repoLabel(it.repo, "")
	cr, ok := c.repos[it.repo]
	switch {
	case !ok:
		c.setStatus(name + " を読んでいます")
		return nil
	case cr.Status == readmodel.CrossOlder:
		c.status, c.isErr = name+" は古い yugao のデータです。先に enter で移してください", true
		return nil
	case cr.Status != readmodel.CrossOK && cr.Status != readmodel.CrossNoData:
		c.status, c.isErr = name+": "+cr.Reason.String(), true
		return nil
	}
	c.planAsk = &planAsk{repo: it.repo, row: *it.plan, create: cr.Status == readmodel.CrossNoData}
	return nil
}

// planAskKey is a key on the confirmation: y starts, anything else does not.
func (c *CrossModel) planAskKey(s string) tea.Cmd {
	a := c.planAsk
	c.planAsk = nil
	if s != "y" && s != "Y" {
		c.setStatus("やめました")
		return nil
	}
	row := a.row
	return c.enter(enterReq{name: a.repo, plan: &row, create: a.create})
}

// renderPlanAsk draws the confirmation (design.md 4.2).
func (c *CrossModel) renderPlanAsk() string {
	a := c.planAsk
	name := c.repoLabel(a.repo, "")
	branch := oneLine(a.row.Branch)
	body := []string{
		" " + name + " の " + branch + " のレビューを始めますか",
		"",
		"   head  " + fit(branch, 30) + " (" + oneLine(a.row.Worktree) + ")",
		"   base  " + fit("リポジトリの既定のブランチ", 30) + " (始めるときに git で決めます)",
		"   題    " + fit(branch, 30) + " (PR を出す確かめの画面で直せます)",
	}
	if a.create {
		body = append(body, "", stWarn.Render(" "+name+" に yugao のデータを作ります (.git/yugao)"))
	}
	body = append(body, "", stDim.Render(" worktree の中のファイルには触りません。GitHub には問い合わせません。"))
	return c.frame(c.header(max(c.width, 20)), body, "y で始めて "+name+" の画面に入る ・ n やめる")
}

// askPlace is p (design.md 4.3): the entry of the place when there is none, else whether
// to take it away (e changes it).
func (c *CrossModel) askPlace() tea.Cmd {
	if c.reg.Refused != "" {
		c.status, c.isErr = c.reg.Refused, true
		return nil
	}
	if !c.regOK {
		return nil
	}
	if c.reg.Worktrees == "" {
		c.place = &placeInput{text: ".worktrees"}
		return nil
	}
	cur := c.reg.Worktrees
	c.confirm = &confirmState{text: "PR 予定を出さないようにしますか (worktree には触りません) y/n ・ e で場所を変える",
		yes: func() tea.Cmd { return c.writePlace("", "PR 予定を出さないようにしました") },
		keys: map[string]func() tea.Cmd{"e": func() tea.Cmd {
			c.place = &placeInput{text: cur}
			return nil
		}}}
	return nil
}

// writePlace writes the folder's worktrees' place (dir, "" none) and reads the
// registration again.
func (c *CrossModel) writePlace(dir, done string) tea.Cmd {
	cross, gen, ctx := c.opt.Cross, c.gen, c.ctx
	return func() tea.Msg {
		err := cross.SetWorktrees(ctx, me, dir)
		return crossWriteMsg{gen: gen, status: done, err: err}
	}
}

// placeKey edits the place: typed text, backspace, enter writes it, esc gives up.
func (c *CrossModel) placeKey(k tea.KeyPressMsg) tea.Cmd {
	p := c.place
	switch k.String() {
	case "esc":
		c.place = nil
		c.setStatus("やめました")
	case "enter":
		dir := strings.TrimSpace(p.text)
		if p.key != "" {
			return c.placeEnter(p)
		}
		if dir == "" {
			c.status, c.isErr = "場所を入れてください (P で出さないようにできます)", true
			return nil
		}
		c.place = nil
		return c.writePlace(dir, "PR 予定の場所を "+termsafe.Visible(dir)+" にしました")
	case "backspace":
		if r := []rune(p.text); len(r) > 0 {
			p.text = string(r[:len(r)-1])
		}
	default:
		limit := maxPlaceRunes
		if p.form != placeNormal {
			limit = maxAbsPlaceRunes
		}
		if k.Text != "" && len([]rune(p.text)) < limit {
			p.text += termsafe.Visible(termsafe.String(k.Text))
		}
	}
	return nil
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
		body := append([]string{title, "", "   > " + p.text + "▏"}, tip...)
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
		" PR 予定の場所: worktree を置くフォルダ (登録したリポジトリの中の相対パス)",
		"",
		"   > " + c.place.text + "▏",
		"",
		" このフォルダ (" + c.folderName() + ") の登録したリポジトリすべてに使います。",
		" 設定 (" + termsafe.Visible(termsafe.String(c.opt.ConfigFile)) + ") に保存し、リポジトリと worktree には何も書きません。",
	}
	return c.frame(c.header(max(c.width, 20)), body, "enter 保存  esc やめる")
}

// startPlanned starts the review of the planned branch head in the screen gone into
// (design.md 4.2 の 4, user:tui), titled head, and opens its overview: a live change of
// head already is opened instead.
func (m *Model) startPlanned(head termsafe.Text) tea.Cmd {
	rv := m.opt.Review
	if rv == nil {
		return nil
	}
	m.setStatus(oneLine(head) + " のレビューを始めています…")
	return m.track(func() tea.Msg {
		c, err := rv.StartReview(m.ctx, me, app.StartInput{Head: head.String(), Title: head.String()})
		return plannedStartedMsg{head: head, id: string(c.ID), err: err}
	})
}

func (m *Model) gotPlannedStarted(msg plannedStartedMsg) tea.Cmd {
	var ex *app.ExistsError
	switch {
	case errors.As(msg.err, &ex):
		m.setStatus(oneLine(msg.head) + " は既に始めています")
		return tea.Batch(m.loadBoard(), m.open(ex.ID))
	case msg.err != nil:
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus(oneLine(msg.head) + " のレビューを始めました")
	return tea.Batch(m.loadBoard(), m.open(msg.id))
}
