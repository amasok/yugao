package tui

import (
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard (openspec/changes/archive/2026-12-17-tui-redesign design-dashboard.md 1, 2, 6 章; stage 7a):
// the table of sections 1 to 3 made of what the cross-repo view reads already
// (readmodel.DashRows), with its counts of the stores only, and a preview of the row (the
// summary only). It is the view's first screen (stage 7b; of the repository started in
// alone when started in one), screen 1 being R's management of the repositories; enter
// opens the row's review screen (tabsView) as screen 2's rows did, a repository's state
// (no data, not here, another version, bare) confirmed first, and esc there comes back.
//
// The rows do not move under the cursor: they are put in order on opening, on ctrl+r, on
// changing the section and on s, and the readings every 2 seconds change their values only
// (a row new to the section goes at its end). After opening and ctrl+r, till what their
// order waits for was read (settled) or the cursor is moved, they are sorted as the stores
// come in.

// DashModel is the dashboard's own state, kept while another page is shown.
type DashModel struct {
	sec   readmodel.DashSection
	order map[readmodel.DashSection][]string // the rows' IDs in the order shown
	sel   map[readmodel.DashSection]string   // the ID of the row the cursor is on
	alt   map[readmodel.DashSection]bool     // s: the other order
	live  bool                               // sorted at each reading, till settled or the cursor is moved
	off   int
	// laneCol: section 4's approvals show their lanes, as last drawn (laneColumn).
	laneCol bool
	// preview: p shows or hides it; till then, it is shown on a screen 100 wide or more.
	preview, previewSet bool
	pending             string // "]" or "[" waiting for u or r, "g" for t or T
	gSeq                int    // which g is waited after (dashGMsg)
	// filters are each section's condition (dash_filter.go), kept in the process only; the
	// repository the TUI started in is repo:<it> in each at first.
	filters map[readmodel.DashSection]dashFilter
	pick    *dashPick // the f screen, while open
	// typing: / is open on the line on top, with input; bad are its words not known.
	typing bool
	input  string
	bad    []int
	tab    tabKind // the preview's tab (dash_preview.go)
	// res are the requests' results read, by repository and change (dash_results.go);
	// canceled the requests c canceled here, till they are read so.
	res      map[string]*dashRes
	resStamp map[string]string // by repository, its store's stamp last read for res
	canceled map[string]bool
	// marks are the stacks' lines of the rows as last drawn, by the rows' IDs (dash_stack.go;
	// nil when none is shown).
	marks map[string]stackMark
}

func newDash() *DashModel {
	return &DashModel{sec: readmodel.DashReview, order: map[readmodel.DashSection][]string{},
		sel: map[readmodel.DashSection]string{}, alt: map[readmodel.DashSection]bool{}, live: true,
		filters: map[readmodel.DashSection]dashFilter{}, res: map[string]*dashRes{}, resStamp: map[string]string{},
		canceled: map[string]bool{}}
}

// onDashOf reports whether the dashboard is shown narrowed to the one repository key.
func (c *CrossModel) onDashOf(key string) bool {
	return c.page == pageDash && c.dash != nil && key != "" && c.dash.oneRepo() == key
}

var (
	tDashTitle    = i18n.New("yugao ─ ダッシュボード", "yugao ─ dashboard")
	tDashGHAgo    = i18n.New("GitHub: %sに読んだ", "GitHub: read %s")
	tDashGHNot    = i18n.New("GitHub: まだ読んでいません", "GitHub: not read yet")
	tDashGHBusy   = i18n.New("GitHub: 読んでいます", "GitHub: reading")
	tDashSec1     = i18n.New("レビュー待ち", "to review")
	tDashSec2     = i18n.New("自分の PR", "my PRs")
	tDashSec3     = i18n.New("ローカルの変更", "local changes")
	tDashColRepo  = i18n.New("リポジトリ", "repo")
	tDashColTitle = i18n.New("題", "title")
	tDashColWho   = i18n.New("作成者", "author")
	tDashColWhen  = i18n.New("更新", "updated")
	tDashColTalk  = i18n.New("やりとり", "threads")
	tDashColLocal = i18n.New("ロ", "lo")
	tDashCount    = i18n.NewN("%d 件 ・ 並び: %s", "%d row, order: %s", "%d rows, order: %s")
	tDashPreview  = i18n.New("プレビュー", "preview") // the preview's panel (#209)
	tDashByUpdate = i18n.New("更新の新しい順", "newest update")
	tDashByReply  = i18n.New("返事待ちの多い順", "most awaiting your reply")
	tDashByTurn   = i18n.New("あなたの番が上", "your turn first")
	tDashLegend   = i18n.New("●新しい返事 !自分の返事待ち …相手の返事待ち +修正が入った ✓解決 ✎下書き ◆提案 ◉見張り中",
		"●new reply !awaiting you …awaiting them +fixed ✓resolved ✎draft ◆proposal ◉watched")
	tDashEmpty   = i18n.New("  このセクションに行はありません", "  nothing in this section")
	tDashMany    = i18n.New("多数", "many")
	tDashOthers  = i18n.New("ほか%d", "others %d")
	tDashPlanned = i18n.New("PR 予定", "planned")
	tDashTitleOf = i18n.New("yugao ─ ダッシュボード (%s だけ)", "yugao ─ dashboard (%s only)")
	// tDashTitleLane is the heading of a TUI of a lane (#221).
	tDashTitleLane = i18n.New("%s ・ レーン %s", "%s, lane %s")
	tDashNoRepos   = i18n.New("  まだ登録したリポジトリがありません。R のリポジトリの管理で a を押して登録します",
		"  no repository registered yet: press a on R, the repositories, to register one")
	tDashRepoGone = i18n.New("%s の登録がなくなったので、全部のリポジトリを出します", "%s is no longer registered: every repository is shown")
	tDashUseR     = i18n.New("リポジトリの登録は R のリポジトリの管理でします", "repositories are registered on R, the repositories")
	tDashHelp5    = i18n.New("             R リポジトリの管理 (登録・外す・PR 予定の場所・W Web の承認の鍵)  g GitHub から読み直す  q 終わる",
		"             R the repositories (register, unregister, planned places, W the browser approvals' keys)  g read GitHub again  q quit")
	tDashHelp6 = i18n.New(" ロの列の印: ? データなし  ↓ 手元にない  !v 版が違う (enter で、作る・取ってくる・移すかを確かめます)",
		" Marks of the lo column: ? no data  ↓ not here  !v another version (enter asks to make, fetch or migrate it)")
	tDashHelpTitle = i18n.New("yugao ─ キー (ダッシュボード)", "yugao ─ keys (dashboard)")
	tDashHelp1     = i18n.New(" ダッシュボード  @ agent に頼む  セクション: 1 レビュー待ち  2 自分の PR  3 ローカルの変更  4 承認待ち",
		" Dashboard  @ ask the agent  sections: 1 to review  2 my PRs  3 local changes  4 approvals")
	tDashHelp3 = i18n.New("             s 並びを替える (3 は 更新順 / あなたの番が上)  p プレビューを出す・隠す  enter レビューの画面を開く  b base を合わせる (⚠ base が変わった行)",
		"             s change the order (3: newest update / your turn first)  p show/hide the preview  enter open the review  b align the base (a row with ⚠ base changed)")
	tDashHelpCopy = i18n.New("             y 行の PR を写す (acme/api#52)  Y その URL を写す  ctrl+r 読み直して並べ直す",
		"             y copy the row's PR (acme/api#52)  Y copy its URL  ctrl+r read and sort again")
	tDashHelpFilter = i18n.New("             f 絞り込みを選ぶ  / 文字で絞る (repo:・to:・author:・is:new/unreplied/waiting/fixed/draft/closed)  F 外す (セクションごと)",
		"             f pick a filter  / type one (repo:, to:, author:, is:new/unreplied/waiting/fixed/draft/closed)  F off (each section's own)")
	// tDashHelpMarks is proposal: and is:reviewed (approval-marks design.md 3 章).
	tDashHelpMarks = i18n.New("             proposal:approve/comment/changes/none (1 と 4 だけ。agent が置いた種類の案で絞る)",
		"             proposal:approve/comment/changes/none (sections 1 and 4 only; by the kind an agent proposed)")
	tDashHelpReviewed = i18n.New("             is:reviewed (1 と 4 だけ。agent が案か下書きを置いて、まだ送っていない PR に絞る)",
		"             is:reviewed (sections 1 and 4 only; an agent left a proposal or a draft, not sent yet)")
	// tDashHelpLane is lane: in the keys' screen (approval-lane design-ui.md 1.6).
	tDashHelpLane = i18n.New("             lane:<レーン>・lane:- (4 承認待ちだけ。レーンは確かめていない目印。頼んだことの行は絞らない)",
		"             lane:<lane>, lane:- (section 4 only; a lane is a mark not checked; the requests' rows are not narrowed)")
	tDashHelpTabs = i18n.New("             gt・gT プレビューのタブを替える (enter はそのタブで開く)  a・e・x・]p/[p プレビューの agent タブの提案を受け入れる・直す・捨てる・次・前",
		"             gt/gT change the preview's tab (enter opens on it)  a/e/x/]p/[p accept, edit, drop, next, previous proposal on the preview's agent tab")
	tDashHelp4 = i18n.New(" 並べ直すのは、開いたとき・セクションを替えたとき・s・ctrl+r だけです。数は store だけから作ります。",
		" Rows are sorted only on opening, on changing the section, on s and on ctrl+r. The counts are the stores' only.")
	tDashNoNew       = i18n.New("新しい返事のある PR はほかにありません", "no other PR has a new reply")
	tDashNoUnreplied = i18n.New("自分の返事待ちのある PR はほかにありません", "no other PR awaits your reply")
	tDashPrevNotIn   = i18n.New("まだ取り込んでいません。enter でレビューを始めると取り込みます", "not imported yet: enter starts the review and imports it")
	tDashPrevPlanned = i18n.New("PR 予定のブランチ。enter でレビューを始めます", "a planned branch: enter starts a review")
	tDashPrevLocal   = i18n.New("%s ・ %s", "%s, %s") // the two under it
	tDashPrevDrafts  = i18n.New("下書き %d", "drafts %d")
	tDashPrevProps   = i18n.New("提案 %d", "proposals %d")
	tDashPrevBranch  = i18n.New("ブランチ %s", "branch %s")
	tDashPrevWhen    = i18n.New("更新 %s", "updated %s")
	tDashPrevCI      = i18n.New("CI %s", "CI %s")
	tDashPrevTalk    = i18n.New("やりとり %s", "threads %s")
	tDashPrevEnter   = i18n.New("enter 開く", "enter open")
	tDashGHDraft     = i18n.New("下書きの PR", "draft PR")
	tDashHelpBack    = i18n.New("何かキーを押すと戻る", "press any key to go back")
)

// sectionName is section s's name.
func (d *DashModel) sectionName(l i18n.Lang, s readmodel.DashSection) string {
	switch s {
	case readmodel.DashMine:
		return tDashSec2.In(l)
	case readmodel.DashLocal:
		return tDashSec3.In(l)
	case readmodel.DashApprovals:
		return tDashSec4.In(l)
	}
	return tDashSec1.In(l)
}

// dashAll are the dashboard's rows of every section as last read, in no order.
func (c *CrossModel) dashAll() map[readmodel.DashSection][]readmodel.DashRow {
	mine, _, planned := c.mineRows()
	var prows []readmodel.PlannedRow
	if planned != nil && planned.State == readmodel.PlannedOK && c.reg.HasPlanned() && c.reg.Refused == "" {
		prows = planned.Rows
	}
	return readmodel.DashRows(c.crossRepos(), c.others, mine, prows)
}

// dashSort puts the rows of section sec its condition passes in their order
// (readmodel.SortDash).
func (c *CrossModel) dashSort(sec readmodel.DashSection) {
	rows := c.dashFiltered(c.dashAll(), sec)
	readmodel.SortDash(rows, sec, c.dash.alt[sec])
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID()
	}
	c.dash.order[sec] = ids
}

// dashRows are the rows of the section shown in the order kept: those read since go at
// the end in their own order, those gone are left out.
func (c *CrossModel) dashRows() []readmodel.DashRow {
	d := c.dash
	if d.live {
		c.dashSort(d.sec)
	}
	all := c.dashAll()
	rows := c.dashFiltered(all, d.sec)
	readmodel.SortDash(rows, d.sec, d.alt[d.sec])
	place := make(map[string]int, len(d.order[d.sec]))
	for i, id := range d.order[d.sec] {
		place[id] = i
	}
	slices.SortStableFunc(rows, func(a, b readmodel.DashRow) int {
		pa, oka := place[a.ID()]
		pb, okb := place[b.ID()]
		switch {
		case oka && okb:
			return pa - pb
		case oka:
			return -1
		case okb:
			return 1
		}
		return 0
	})
	if d.sec == readmodel.DashApprovals {
		// Each request's results under its row (dash_results.go).
		rows = c.dashWithResults(rows)
	} else {
		// Each stack's rows together whatever the order kept, with the faint rows of its
		// layers of another section that the condition passes (dash_stack.go).
		var refs []readmodel.DashRow
		for _, r := range readmodel.DashStackRefs(all, d.sec) {
			if c.dashMatch(d.filters[d.sec], r) {
				refs = append(refs, r)
			}
		}
		rows = readmodel.WithStackRefs(rows, refs)
	}
	return rows
}

// dashCursor is the index of the row the cursor is on among rows (0 when it is gone; a
// result gone, its request's row).
func (d *DashModel) cursor(rows []readmodel.DashRow) int {
	sel := d.sel[d.sec]
	for i, r := range rows {
		if r.ID() == sel {
			return i
		}
	}
	if req, ok := resultRequestID(sel); ok {
		for i, r := range rows {
			if r.ID() == req {
				return i
			}
		}
	}
	// Not on a faint row of a stack, which is a layer of another section.
	for i, r := range rows {
		if r.Kind != readmodel.DashStackRef {
			return i
		}
	}
	return 0
}

// dashKeyMsg handles a key of the dashboard: of the f screen or of / while open.
func (c *CrossModel) dashKeyMsg(k tea.KeyPressMsg) tea.Cmd {
	switch {
	case c.dash.pick != nil:
		return c.dashPickKey(k)
	case c.dash.typing:
		return c.dashTypeKey(k)
	}
	return c.dashKey(k.String())
}

// dashKey handles a key of the dashboard.
func (c *CrossModel) dashKey(s string) tea.Cmd {
	d := c.dash
	c.enterTab, c.enterAsk, c.enterThen, c.enterBand = tabOverview, false, nil, ""
	rows := c.dashRows()
	cur := d.cursor(rows)
	if p := d.pending; p != "" {
		d.pending = ""
		switch {
		case (p == "]" || p == "[") && (s == "u" || s == "r"):
			c.dashJump(rows, cur, p == "]", s == "u")
			return nil
		case p == "g" && (s == "t" || s == "T"):
			c.dashTabStep(s == "t")
			return nil
		case (p == "]" || p == "[") && s == "p" && len(rows) > 0 && !rows[cur].IsGroup():
			// The agent tab's next and previous proposal.
			cmd, _ := c.peekKey(rows[cur], p+s)
			return cmd
		case p == "g":
			// g alone: GitHub read again, then the key as it is.
			return tea.Batch(c.dashReadGitHub(), c.dashKey(s))
		}
	}
	if (s == "a" || s == "e" || s == "x") && len(rows) > 0 && rows[cur].Kind == readmodel.DashResult {
		// On a request's result of section 4 (dash_results.go).
		return c.dashResultKey(rows[cur], s)
	}
	if (s == "a" || s == "e" || s == "x") && len(rows) > 0 && rows[cur].IsGroup() {
		// A group's band and items take none of the preview's a, e and x (design-ui.md 1.1).
		return nil
	}
	if (s == "a" || s == "e" || s == "x") && len(rows) > 0 {
		// On the preview's agent tab: the proposal accepted, edited or thrown away, as on
		// the review screen's (design-dashboard.md 5 章).
		if cmd, ok := c.peekKey(rows[cur], s); ok {
			return cmd
		}
	}
	move := func(i int) {
		d.live = false
		if len(rows) > 0 {
			d.sel[d.sec] = rows[max(min(i, len(rows)-1), 0)].ID()
		}
	}
	switch s {
	case "q":
		return tea.Quit
	case "?":
		c.help = true
	case "R":
		// The repositories' management (design.md 8 の 2 A): screen 1 as it was.
		c.toPage(pageRepos)
	case "a":
		// The repository started in, not registered yet, is registered here as on its
		// screen 2 (design-inrepo.md 4 章); the others are registered on R.
		if c.opt.Here != nil && c.isHere(d.oneRepo()) && !c.hereReg {
			return c.registerHere()
		}
		c.setStatus(tDashUseR.In(c.lang))
	case "f":
		c.openDashPick()
	case "/":
		d.typing, d.bad = true, nil
		d.input = c.filterWords(d.filters[d.sec])
		if d.input != "" {
			d.input += " "
		}
		c.setStatus(tDashTypeHelp.In(c.lang))
	case "F":
		c.dashFilterOff()
	case "j", "down":
		move(cur + 1)
	case "k", "up":
		move(cur - 1)
	case "home":
		move(0)
	case "g":
		// GitHub read again (60 seconds apart), as on the other pages, unless t or T comes
		// next, changing the preview's tab (gt, gT): the next key, or a moment after.
		d.pending = "g"
		d.gSeq++
		seq := d.gSeq
		return tea.Tick(dashGWait, func(time.Time) tea.Msg { return dashGMsg{seq: seq} })
	case "G", "end":
		move(len(rows) - 1)
	case "ctrl+d", "ctrl+f":
		move(cur + c.dashPage())
	case "ctrl+u", "ctrl+b":
		move(cur - c.dashPage())
	case "1", "2", "3", "4":
		c.dashTo(readmodel.DashSection(s[0] - '0'))
	case "l", "right", "tab":
		c.dashTo(d.sec%dashSectionCount + 1)
	case "h", "left", "shift+tab":
		c.dashTo((d.sec+dashSectionCount-2)%dashSectionCount + 1)
	case "c":
		if len(rows) > 0 {
			return c.dashCancel(rows[cur])
		}
	case "X":
		// What a merge's cleanup left (dash_merged.go).
		if len(rows) > 0 {
			return c.dashClean(rows[cur])
		}
	case "@":
		if len(rows) > 0 {
			return c.dashAsk(stackReal(rows[cur]))
		}
	case "y", "Y":
		// The row's pull request copied (copyref.go): the confirmations in the footer took
		// y before this (CrossModel.key), and the inputs take it as a letter.
		if len(rows) > 0 {
			return c.dashCopy(rows[cur], s == "Y")
		}
	case "}", "{":
		// The next or previous request of section 4 (dash_results.go).
		if d.sec == readmodel.DashApprovals {
			c.dashNextRequest(rows, cur, s == "}")
		}
	case "S":
		if d.sec == readmodel.DashApprovals && len(rows) > 0 {
			return c.dashSend(rows[cur])
		}
	case "s":
		d.alt[d.sec] = !d.alt[d.sec]
		c.dashSort(d.sec)
	case "p":
		d.preview, d.previewSet = !c.dashPreviewOn(), true
	case "]", "[":
		d.pending = s
	case "ctrl+r":
		c.setStatus(tReposRereading.In(c.lang))
		c.dashSort(d.sec)
		d.live = true
		return c.loadReg()
	case "enter":
		if len(rows) == 0 {
			return nil
		}
		if rows[cur].IsGroup() {
			return c.dashOpenGroup(rows[cur])
		}
		if artifactsOnly(rows[cur]) {
			c.enterThen = func(m *Model) tea.Cmd { return m.openArtifacts() }
			cmd := c.dashEnterOn(rows[cur], tabOverview)
			if cmd == nil {
				c.enterThen = nil
			}
			return cmd
		}
		return c.dashEnter(rows[cur])
	case "b":
		// The base GitHub changed (#367), or the row's layer is to be stacked again
		// (stacked-prs design-tui.md 1 章): the row's change opened with what the overview's
		// b opens on top (baseKey decides, on the change as read then).
		if len(rows) == 0 || rows[cur].IsGroup() {
			return nil
		}
		switch r := stackReal(rows[cur]); {
		case dashBaseMoved(c.lang, r) != "":
		case r.Stack != nil && r.Stack.Next.Kind == readmodel.NextFixBase:
			c.setStatus(baseFixLine(c.lang, r.Stack))
			return nil
		case r.Stack != nil && r.Stack.Restack != nil && r.ChangeID != "":
		case r.Kind == readmodel.DashChange && r.ChangeID != "" && r.Number == 0 && !r.Closed:
			// (One's own before its pull request: its base is changed.)
		default:
			c.setStatus(tBaseNothing.In(c.lang))
			return nil
		}
		c.enterThen = func(m *Model) tea.Cmd { return m.baseKey() }
		cmd := c.dashEnterOn(rows[cur], tabOverview)
		if cmd == nil {
			c.enterThen = nil
		}
		return cmd
	}
	return nil
}

// dashGWait is how long g waits for t or T before reading GitHub again.
const dashGWait = 300 * time.Millisecond

// dashGMsg is the end of g's wait (seq: which g's).
type dashGMsg struct{ seq int }

// dashReadGitHub reads GitHub again (60 seconds apart), as on the other pages.
func (c *CrossModel) dashReadGitHub() tea.Cmd {
	return tea.Batch(c.readOthers(true), c.syncOwn(true))
}

// dashGDone is g's wait over: GitHub read again when no key came since.
func (c *CrossModel) dashGDone(msg dashGMsg) tea.Cmd {
	d := c.dash
	if d == nil || d.pending != "g" || d.gSeq != msg.seq {
		return nil
	}
	d.pending = ""
	return c.dashReadGitHub()
}

// dashTo shows section sec, its rows put in order again.
func (c *CrossModel) dashTo(sec readmodel.DashSection) {
	c.dash.sec, c.dash.off = sec, 0
	c.dashSort(sec)
}

// dashJump puts the cursor on the next (or, back, the previous) row from cur with a new
// reply (isNew; in section 3, with a word of an agent not seen, its ●) or a thread awaiting
// your reply.
func (c *CrossModel) dashJump(rows []readmodel.DashRow, cur int, fwd, isNew bool) {
	local := c.dash.sec == readmodel.DashLocal
	has := func(r readmodel.DashRow) bool {
		if r.Many || r.Kind == readmodel.DashLeft {
			return false
		}
		if isNew && local {
			return !r.Closed && localUnread(r) > 0
		}
		if isNew {
			return r.States.New > 0
		}
		return r.States.Unreplied > 0
	}
	step := 1
	if !fwd {
		step = -1
	}
	for i := cur + step; i >= 0 && i < len(rows); i += step {
		if has(rows[i]) {
			c.dash.live = false
			c.dash.sel[c.dash.sec] = rows[i].ID()
			return
		}
	}
	switch {
	case isNew && local:
		c.setStatus(tLocalNoNew.In(c.lang))
	case isNew:
		c.setStatus(tDashNoNew.In(c.lang))
	default:
		c.setStatus(tDashNoUnreplied.In(c.lang))
	}
}

// dashEnter opens row r as the row of screen 2 it is made of would be (enterItem): a
// change's review screen, or the start of a review asked first.
func (c *CrossModel) dashEnter(r readmodel.DashRow) tea.Cmd { return c.dashEnterOn(r, -1) }

// dashEnterOn is dashEnter opening the change on tab want (below 0: the preview's).
func (c *CrossModel) dashEnterOn(r readmodel.DashRow, want tabKind) tea.Cmd {
	it := crossItem{repo: r.Key}
	switch r.Kind {
	case readmodel.DashOther:
		it.kind, it.pr = itemOther, r.Other
	case readmodel.DashTheirs:
		it.kind, it.th = itemTheirs, r.Theirs
	case readmodel.DashResult:
		// The change's own row, with the result's thread open (the PR's place of it).
		return c.dashEnterResult(r)
	case readmodel.DashRequest:
		// The change's own row (of section 1 or 2), on the agent tab.
		under, ok := c.dashRowOf(r)
		if !ok {
			c.setStatus(tDashReqNoRow.In(c.lang))
			return nil
		}
		cmd := c.dashEnterOn(under, tabAgent)
		c.dash.sel[c.dash.sec] = r.ID()
		return cmd
	case readmodel.DashLeft:
		it.kind, it.row, want = itemChange, r.Change, tabOverview
	case readmodel.DashChange, readmodel.DashApproval:
		it.kind, it.row = itemChange, r.Change
	case readmodel.DashMinePR:
		it.kind, it.mine = itemMine, r.Mine
	case readmodel.DashPlanned:
		it.kind, it.plan = itemPlanned, r.Plan
	case readmodel.DashStackRef:
		// A layer of another section: the row it stands for (design.md 2.4).
		if r.Ref == nil || r.Ref.Kind == readmodel.DashStackRef {
			c.setStatus(tStackRefNoRow.In(c.lang))
			return nil
		}
		cmd := c.dashEnterOn(*r.Ref, want)
		c.dash.sel[c.dash.sec] = r.ID()
		return cmd
	default:
		return nil
	}
	c.dash.live = false
	c.dash.sel[c.dash.sec] = r.ID()
	// The preview's tab is the review screen's at first (design-dashboard.md 5 章), when the
	// preview is shown; a change gone into another way opens on its overview.
	c.enterTab = tabOverview
	switch {
	case want >= 0:
		c.enterTab = want
	case c.dashPreviewOn() && r.Imported():
		c.enterTab = c.dashTabFor(r)
	}
	if cr, ok := c.repos[r.Key]; ok && !cr.Bare && !c.isHere(r.Key) {
		switch cr.Status {
		case readmodel.CrossOK, readmodel.CrossMissing, readmodel.CrossNoData:
			// Fetched or made by the row's own way in, as screen 2's rows (enterItem).
		default:
			// A store to migrate, of a newer yugao or not readable: screen 2's state row's
			// confirmation, now the row's (design-dashboard.md 2 章).
			return c.enterState(r.Key, &cr)
		}
	}
	return c.enterItem(it)
}

// dashMark is the mark of the state of the repository of row r (design-dashboard.md 2 章):
// ? no data, ↓ not here, !v another version or not readable ("" none).
func (c *CrossModel) dashMark(r readmodel.DashRow) string {
	cr, ok := c.repos[r.Key]
	if !ok || c.isHere(r.Key) {
		return ""
	}
	switch cr.Status {
	case readmodel.CrossOK:
		return ""
	case readmodel.CrossNoData:
		return "?"
	case readmodel.CrossMissing:
		return gl().DownArrow
	}
	return "!v"
}

// dashPreviewOn reports whether the preview is shown.
func (c *CrossModel) dashPreviewOn() bool {
	if c.dash.previewSet {
		return c.dash.preview
	}
	return max(c.width, 20) >= 100
}

// dashRoom is how many rows of the table fit.
func (c *CrossModel) dashRoom() int {
	room, _ := c.dashRooms()
	return room
}

// dashRooms is how many rows of the table fit, and the lines of the merge's card over it
// (dash_merged.go), which leave the table 3 rows.
func (c *CrossModel) dashRooms() (int, []string) {
	room := c.room(c.dashKeys()) - dashChrome
	card := c.cardLines(max(c.width, 20), room-3)
	return max(room-len(card), 1), card
}

// dashChrome is how many lines of the body are not the table's rows: the sections' line,
// the panel's frame (2), the filter's, the columns' line and the legend (#209).
const dashChrome = 6

// dashPage is how many rows ctrl+d and ctrl+u move: half of those that show, a row of 2
// lines counted as 2 (#206).
func (c *CrossModel) dashPage() int {
	room := c.dashRoom()
	if c.dash != nil && c.dash.sec != readmodel.DashLocal && tallRows(room) &&
		(c.dash.sec != readmodel.DashApprovals || hasMarksLine(c.dashRows())) {
		room /= 2
	}
	return max(room/2, 1)
}

// dashHeader is the dashboard's heading: when GitHub was read, the lanes the agents watch
// (watch.go, agent-watch design-status.md 10.4) and the agent connected (local-canvas
// design-dash.md 3). What has no room is left out from the right; GitHub's stays.
func (c *CrossModel) dashHeader(w int) string {
	right := tDashGHNot.In(c.lang)
	switch {
	case c.othBusy:
		right = tDashGHBusy.In(c.lang)
	case c.others != nil:
		right = tDashGHAgo.F(c.lang, ago(c.lang, c.opt.Now(), c.others.ReadAt))
	}
	title := tDashTitle.In(c.lang)
	if c.dash != nil && c.dash.oneRepo() != "" {
		title = tDashTitleOf.F(c.lang, oneLine(c.repoLabel(c.dash.oneRepo(), "")))
	}
	if c.opt.Lane != "" {
		// The TUI's lane (approval-lane design-ui.md 1.2).
		title = tDashTitleLane.F(c.lang, title, string(c.opt.Lane))
	}
	parts := []string{right}
	for _, s := range []string{c.watchDashText(), c.agentText()} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	for len(parts) > 1 && cellWidth(title)+1+cellWidth(strings.Join(parts, tSep.In(c.lang))) > w-1 {
		parts = parts[:len(parts)-1]
	}
	return spread(title, strings.Join(parts, tSep.In(c.lang)), w-1)
}

// dashPreviewW is the width of the preview's panel (0: hidden). With it, the table keeps the
// width it had before the panels (w - pw - 1, the preview of pw on its right after a rule):
// the preview's panel gives up the cells of the frames.
func (c *CrossModel) dashPreviewW() int {
	w := max(c.width, 20)
	if !c.dashPreviewOn() || w < 60 {
		return 0
	}
	return min(max(w*2/5, 30), 56) - 2
}

// renderDash draws the dashboard.
func (c *CrossModel) renderDash() string {
	d := c.dash
	c.peek.whole = nil
	if d.pick != nil {
		return c.renderDashPick()
	}
	if c.peekTyping() {
		// The input of e on the preview's agent tab, as the review screen draws it.
		pm := c.peek.m
		pm.width, pm.height = max(c.width, 20), max(c.height, 5)
		pm.remote = remoteLine{mark: c.remoteMark()} // a place kept (remote_keys.go)
		return pm.render()
	}
	w := max(c.width, 20)
	all := c.dashAll()
	rows := c.dashRows()
	cur := d.cursor(rows)
	if len(rows) > 0 {
		d.sel[d.sec] = rows[cur].ID()
	}
	// The sections' line, then the table and the preview each in a panel (#209): the
	// table's frame in the accent (the keys are on it), its title the count and the order.
	pw := c.dashPreviewW()
	panelW := w - pw
	lw := panelInner(panelW)
	var left []string
	var tabs []string
	for _, s := range readmodel.DashSections {
		// The counts are those the sections' conditions pass (design-dashboard.md 2 章).
		n := itoa(dashCount(c.dashFiltered(all, s), d.filters[s]))
		if s == readmodel.DashApprovals && d.filters[s].lane != "" {
			// With lane:, shown / all of the approvals and groups (design-ui.md 1.3).
			shown, of, _ := c.laneCounts(all)
			n = itoa(shown) + "/" + itoa(of)
		}
		t := " " + itoa(int(s)) + " " + d.sectionName(c.lang, s) + " " + n + " "
		if s == d.sec {
			t = stSectionOn.Render(t)
		}
		tabs = append(tabs, t)
	}
	sections := strings.Join(tabs, " ")
	if d.typing {
		left = append(left, c.typedLine(lw))
	} else {
		f := d.filters[d.sec]
		left = append(left, c.filterBar(dashCount(rows, f), dashCount(all[d.sec], f), lw))
	}
	local := d.sec == readmodel.DashLocal
	room, card := c.dashRooms()
	// The stacks' lines (dash_stack.go): a row of one line says its joint to the row above.
	d.marks = stackMarks(rows, func(r readmodel.DashRow) bool {
		return local || !tallRows(room) || r.Kind == readmodel.DashStackRef
	})
	// The legend of the stacks' lines, only while one is shown (design-tui.md 2 章) and the
	// rows have the room to spare.
	stackLegend := d.marks != nil && room > 3
	cols := c.dashColumns(rows, lw)
	var lcols localCols
	if local {
		lcols = c.localColumns(rows, lw)
	}
	now := c.opt.Now()
	shown := dashCount(rows, d.filters[d.sec])
	laneEmpty := ""
	if d.sec == readmodel.DashApprovals && d.filters[d.sec].lane != "" {
		switch shown, _, hidden := c.laneCounts(all); {
		case shown == 0 && hidden > 0:
			laneEmpty = tDashLaneEmpty.F(c.lang, c.laneWord(d.filters[d.sec].lane), hidden)
		case shown == 0:
			laneEmpty = tDashLaneNoneAll.F(c.lang, c.laneWord(d.filters[d.sec].lane))
		}
	}
	// Why some rows or marks are not shown: one line each, taking at most half of the rows'
	// lines (#199, dash_reviews.go).
	dnotes := c.dashReviewNotes()
	if d.sec == readmodel.DashMine {
		dnotes = c.dashMineNotes()
	}
	notes := c.dashNoteLines(dnotes, lw, room/2)
	if d.sec == readmodel.DashApprovals && len(rows) > 0 {
		// The requests' 段 with their results, and approval list's rows (dash_results.go).
		left = append(left, c.dashApprovalBody(rows, cur, lw, room, tallRows(room), notes, now)...)
		if laneEmpty != "" {
			left = append(left, stDim.Render(cut(laneEmpty, lw)))
		}
	} else {
		// Section 3's rows are one line each whatever the room (local-canvas design-dash.md 2).
		tall := tallRows(room) && !local
		switch {
		case tall:
			// The rows of 2 lines say what their columns are: a line of room below the
			// sections instead of the columns' names (#206).
			left = append(left, "")
		case local:
			left = append(left, stDim.Render(cut(lcols.header(c.lang), lw)))
		default:
			left = append(left, stDim.Render(cols.header(c.lang)))
		}
		switch {
		case len(rows) > 0:
		case c.regOK && len(c.reg.Repos) == 0:
			left = append(left, stDim.Render(tDashNoRepos.In(c.lang)))
		case laneEmpty != "":
			left = append(left, stDim.Render(cut(laneEmpty, lw)))
		default:
			left = append(left, stDim.Render(tDashEmpty.In(c.lang)))
		}
		left = append(left, notes...)
		rowRoom := max(room-len(notes), 1)
		if stackLegend {
			rowRoom = max(rowRoom-1, 1) // the stacks' legend takes a line
		}
		var items itemLines
		for _, r := range rows {
			switch {
			case r.Kind == readmodel.DashStackRef && local:
				items.add(c.stackRefLocal(lcols, r, lw))
			case r.Kind == readmodel.DashStackRef:
				items.add(c.stackRefLine(cols, r, lw, tall))
			case r.Kind == readmodel.DashLeft:
				items.add(c.leftLines(r, now, lw, tall)...)
			case c.mergedRow(r):
				items.add(cols.mergedLine(c, r, now, lw, tall)...)
			case tall:
				items.add(cols.tallLines(c, r, now, lw)...)
			case local:
				items.add(lcols.line(c, r, now))
			default:
				items.add(cols.line(c, r, now))
			}
		}
		left = append(left, items.view(&d.off, cur, rowRoom, lw)...)
	}
	keep := room + 2
	if stackLegend {
		keep-- // the stacks' legend, under the marks'
	}
	for len(left) < keep {
		left = append(left, "")
	}
	left = left[:keep]
	order := tDashByUpdate
	switch {
	case d.sec == readmodel.DashMine && !d.alt[d.sec], d.sec == readmodel.DashReview && d.alt[d.sec]:
		order = tDashByReply
	case local && d.alt[d.sec]:
		order = tDashByTurn
	case d.sec == readmodel.DashApprovals && !d.alt[d.sec]:
		order = tDashByAsked
	}
	// The legend's marks are in the colours they have in the rows (#363).
	newMark, planMark := inkMark{gl().New, stNew}, inkMark{gl().Agent, stProposal}
	legend, marks := tDashLegend, []inkMark{newMark, {"!", stThread}, {"✎", stYou}, planMark}
	if local {
		legend, marks = tLocalLegend, []inkMark{planMark, newMark}
	}
	if d.sec == readmodel.DashApprovals && tallRows(room) && hasMarksLine(rows) {
		// The rows have no threads' marks but the reviews' (approval-marks design.md 2.5).
		legend, marks = tDashMarksLegend, nil
	}
	left = append(left, dimLegend(" "+legend.In(c.lang), marks...))
	count := tDashCount
	if d.marks != nil {
		count = tDashCountStack
	}
	if stackLegend {
		left = append(left, stDim.Render(cut(" "+tStackLegend.In(c.lang), lw)))
	}
	h := room + dashChrome - 1 // the panels: all of the body but the sections' line
	body := append([]string{sections},
		panel(count.N(c.lang, shown, shown, order.In(c.lang)), left, panelW, h, true)...)
	if pw > 0 {
		var prev []string
		if len(rows) > 0 {
			prev = c.dashPreview(rows[cur], panelInner(pw), now)
			// What the panel (its frame 2 lines) has no room for is not shown.
			maps.DeleteFunc(c.peek.whole, func(_ string, end int) bool { return end > h-2 })
		}
		body = append([]string{sections}, besides(body[1:], panel(tDashPreview.In(c.lang), prev, pw, h, false))...)
	}
	return c.frame(c.dashHeader(w), slices.Insert(body, 1, card...), c.dashKeys())
}

// dashCols are the widths of the table's columns (0: not shown).
type dashCols struct {
	repo, num, title, who, when, ci, talk, local int
	// gutter is the cells of the stacks' lines before the rows (dash_stack.go; 0: none).
	gutter int
}

// dashColumns fits the columns to w cells: the author goes first on a narrow screen,
// then the repository's name; the title takes what is left.
func (c *CrossModel) dashColumns(rows []readmodel.DashRow, w int) dashCols {
	k := dashCols{repo: cellWidth(tDashColRepo.In(c.lang)), num: 5, who: 10, when: 8, ci: 2, talk: 14, local: 6}
	for _, r := range rows {
		k.repo = max(k.repo, cellWidth(c.repoLabel(r.Key, r.Repo)))
		if s := dashLocal(r); c.watchedLocal(r, s) != s {
			k.local = max(k.local, min(cellWidth(c.watchedLocal(r, s)), 10)) // room for ◉
		}
	}
	k.repo = min(k.repo, 12)
	if c.dash != nil && c.dash.sec == readmodel.DashApprovals {
		// The requests' states and the approvals' are longer than the threads' marks.
		k.talk = 18
	}
	if c.dash != nil && c.dash.oneRepo() != "" {
		// One repository: its name is in the heading (design-dashboard.md 1 章).
		k.repo = 0
	}
	k.gutter = c.stackGutter()
	fixed := func() int {
		n := 2 + k.gutter + k.num + 1 + k.when + 1 + k.ci + 1 + k.talk + 1 + k.local
		if k.repo > 0 {
			n += k.repo + 1
		}
		if k.who > 0 {
			n += k.who + 1
		}
		return n
	}
	if w-fixed() < 24 {
		k.who = 0
	}
	if w-fixed() < 16 {
		k.repo = 0
	}
	k.title = max(w-fixed()-1, 8)
	return k
}

func (k dashCols) header(l i18n.Lang) string {
	s := "  " + strings.Repeat(" ", k.gutter)
	if k.repo > 0 {
		s += fit(tDashColRepo.In(l), k.repo) + " "
	}
	s += fit("#", k.num) + " " + fit(tDashColTitle.In(l), k.title) + " "
	if k.who > 0 {
		s += fit(tDashColWho.In(l), k.who) + " "
	}
	return s + fit(tDashColWhen.In(l), k.when) + " " + fit("CI", k.ci) + " " + fit(tDashColTalk.In(l), k.talk) + " " +
		fit(tDashColLocal.In(l), k.local)
}

// line is row r of the table.
func (k dashCols) line(c *CrossModel, r readmodel.DashRow, now time.Time) string {
	s := "  " + dimMark(c.stackMark(r).first)
	if k.repo > 0 {
		s += fit(c.repoLabel(r.Key, r.Repo), k.repo) + " "
	}
	num := "-"
	if r.Number > 0 {
		num = itoa(r.Number)
	}
	title, talk := oneLine(r.Title), dashTalk(c.lang, r)
	if r.Section == readmodel.DashApprovals {
		title, talk = c.dashApprovalCols(r, now)
	}
	cm := convMarks(c.lang, r.Unread, r.AwaitingSince, now)
	if bm := dashBaseMoved(c.lang, r); bm != "" {
		// A base GitHub changed is said after the title too (#367, stacked-prs design-tui.md 2 章).
		cm = strings.TrimSpace(bm + " " + cm)
	}
	if sw := stackWarn(c.lang, r); sw != "" {
		cm = strings.TrimSpace(sw + " " + cm) // to be stacked again, likewise
	}
	if cm != "" && k.title > cellWidth(cm)+8 {
		// After the title, kept in sight (conv_read.go, agent-watch design-status.md 11.3).
		s += fit(num, k.num) + " " + fit(title, k.title-cellWidth(cm)-1) + " " + cm + " "
	} else {
		s += fit(num, k.num) + " " + fit(title, k.title) + " "
	}
	if k.who > 0 {
		s += fit(r.Author, k.who) + " "
	}
	local := c.watchedLocal(r, dashLocal(r))
	if m := c.dashMark(r); m != "" {
		local = m
	}
	return s + fit(ago(c.lang, now, r.Updated), k.when) + " " + fit(dashCI(r.Checks), k.ci) + " " +
		fit(talk, k.talk) + " " + fit(local, k.local)
}

// tallLines is row r on 2 lines of w cells (#206): the number, the title and the marks of
// the threads and of the drafts, then dim, under the title, the repository, the author,
// when, CI and the branch.
func (k dashCols) tallLines(c *CrossModel, r readmodel.DashRow, now time.Time, w int) []string {
	num := "-"
	if r.Number > 0 {
		num = "#" + itoa(r.Number)
	}
	title, talk := oneLine(r.Title), dashTalk(c.lang, r)
	if r.Section == readmodel.DashApprovals {
		title, talk = c.dashApprovalCols(r, now)
	}
	local := c.watchedLocal(r, dashLocal(r))
	if m := c.dashMark(r); m != "" {
		local = m
	}
	var marks []string
	for _, s := range []string{convMarks(c.lang, r.Unread, r.AwaitingSince, now), talk, local} {
		if s != "" && s != "-" {
			marks = append(marks, s)
		}
	}
	nw := max(k.num+1, cellWidth(num))
	sm := c.stackMark(r) // the stack's lines, before the number (dash_stack.go)
	head := "  " + dimMark(sm.first) + fit(num, nw) + " "
	right := strings.Join(marks, "  ")
	tw := max(w-cellWidth(head)-cellWidth(right)-2, 8)
	line1 := head + fit(title, tw)
	if right != "" {
		line1 += "  " + right
	}
	var meta []string
	if bm := dashBaseMoved(c.lang, r); bm != "" {
		meta = append(meta, bm) // on the second line (#367, stacked-prs design-tui.md 2 章)
	}
	if c.dash != nil && c.dash.oneRepo() == "" {
		// The second line has room for the repository the narrow table leaves out.
		meta = append(meta, c.repoLabel(r.Key, r.Repo))
	}
	if r.Author != "" {
		meta = append(meta, oneLine(r.Author))
	}
	if a := ago(c.lang, now, r.Updated); a != "" {
		meta = append(meta, a)
	}
	if ci := dashCI(r.Checks); ci != "" {
		meta = append(meta, "CI "+ci)
	}
	if r.Head != "" {
		meta = append(meta, oneLine(r.Head))
	}
	sep := " " + gl().Dot + " "
	indent, rest := "  "+sm.rest+strings.Repeat(" ", cellWidth(head)-2-cellWidth(sm.rest)), strings.Join(meta, sep)
	p := c.proposedHead(r, sep)
	if r.Stack != nil {
		// A row of a stack: where it is in it first, what is to be done about its base last
		// and kept in sight (dash_stack.go).
		repo := ""
		if c.dash != nil && c.dash.oneRepo() == "" {
			repo = c.repoLabel(r.Key, r.Repo)
		}
		ci := ""
		if m := dashCI(r.Checks); m != "" {
			ci = "CI " + m
		}
		plain, warn := c.stackMeta(r, repo, oneLine(r.Author), ago(c.lang, now, r.Updated), ci, w-cellWidth(indent)-cellWidth(p))
		line2 := dimMark(indent) + p
		if warn != "" && plain != "" {
			plain += sep
		}
		line2 += paint(stDim, plain) + paint(stWarn, warn)
		return []string{cut(line1, w), fitStyled(line2, w)}
	}
	if p != "" {
		return []string{cut(line1, w), fitStyled(indent+p+stDim.Render(rest), w)}
	}
	return []string{cut(line1, w), stDim.Render(cut(indent+rest, w))}
}

// dashBaseMoved is the mark of a row whose change's base GitHub changed ("" for the others).
func dashBaseMoved(l i18n.Lang, r readmodel.DashRow) string {
	if r.Change == nil || r.Change.BaseMoved == nil {
		return ""
	}
	return tGhListBaseMoved.In(l)
}

// dashCI is the CI column of checks (○ for pending: … is a thread awaiting them).
func dashCI(checks string) string {
	switch checks {
	case "SUCCESS":
		return "✓"
	case "FAILURE", "ERROR":
		return "✗"
	case "PENDING", "EXPECTED":
		return gl().Other
	}
	return ""
}

// dashTalk is the column of the threads by their state as you see them
// (design-dashboard.md 1 章): - for a pull request not imported yet.
func dashTalk(l i18n.Lang, r readmodel.DashRow) string {
	if r.Kind == readmodel.DashPlanned {
		return tDashPlanned.In(l)
	}
	if !r.Imported() {
		return "-"
	}
	if r.Many {
		return tDashMany.In(l)
	}
	n := r.States
	var parts []string
	if n.New > 0 {
		parts = append(parts, stNew.Render(gl().New+itoa(n.New)))
	}
	if n.Unreplied > 0 {
		parts = append(parts, stThread.Render("!"+itoa(n.Unreplied)))
	}
	if n.Waiting > 0 {
		parts = append(parts, gl().Waiting+itoa(n.Waiting))
	}
	if n.Fixed > 0 {
		parts = append(parts, "+")
	}
	switch {
	case len(parts) > 0:
	case n.Resolved > 0:
		parts = append(parts, "✓"+itoa(n.Resolved))
	case n.Others > 0:
		parts = append(parts, tDashOthers.F(l, n.Others))
	}
	return strings.Join(parts, " ")
}

// dashLocal is the column of the drafts (✎) and the agent's proposals (◆).
func dashLocal(r readmodel.DashRow) string {
	if r.Many {
		return "-"
	}
	var parts []string
	if r.Drafts > 0 {
		parts = append(parts, stYou.Render("✎"+itoa(r.Drafts)))
	}
	if r.Proposals > 0 {
		parts = append(parts, stProposal.Render(gl().Agent+itoa(r.Proposals)))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "")
}

// renderDashHelp is the dashboard's keys.
func (c *CrossModel) renderDashHelp() string {
	help := helpSections(c.lang, texts(c.lang, tCrossHelpAnywhere), texts(c.lang, tDashHelpVim, tDashHelpVim2),
		texts(c.lang, dashHelpTexts...))
	return c.frame(tDashHelpTitle.In(c.lang), help, tDashHelpBack.In(c.lang))
}

// dashHelpTexts are the dashboard's own part of its key list.
var dashHelpTexts = []i18n.Text{tDashHelp1, tDashHelp3, tDashHelpCopy, tDashHelpFilter, tDashHelpMarks, tDashHelpReviewed, tDashHelpLane, tDashHelpTabs,
	tDashHelpLeft, tDashHelpLeftX, tDashHelpSec4, tDashHelpSec4Keys, tDashHelpSec4Group, tDashHelp5, tDashHelp4, tDashHelp6}
