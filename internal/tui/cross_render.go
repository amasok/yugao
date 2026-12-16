package tui

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's rows and drawing (design.md 8.1): the rows, their lines, the
// repositories' names, the header and the frame. The keys are in cross_keys.go, the
// filters in cross_filter.go.

// What a row of the view is.
type itemKind int

const (
	itemChange  itemKind = iota // a change of a repository
	itemStatus                  // a repository without changes shown: its status, or 変更なし
	itemMore                    // a repository's changes beyond those read
	itemOther                   // another person's pull request
	itemPlanned                 // a planned branch (a worktree with no change yet)
	itemSection                 // a section's heading (cross_sections.go)
	itemMine                    // one of the viewer's pull requests yugao has no change of (cross_mine.go)
	itemRepo                    // a repository of screen 1 (cross_repos.go)
	itemFold                    // screen 1's line of the repositories with nothing to do, folded
	itemState                   // screen 2's state row of its repository (cross_repo.go)
	itemAll                     // screen 2's last row: every change of its repository (the list)
	itemTheirs                  // screen 2: another person's pull request under review that GitHub's list does not have
)

// crossItem is a row the cursor can be on.
type crossItem struct {
	kind itemKind
	repo string // the registered name ("" for a heading)
	row  *readmodel.CrossRow
	cr   *readmodel.CrossRepo // itemStatus, itemMore, itemState: nil while it is being read
	pr   *readmodel.OtherPR
	th   *readmodel.TheirsRow // itemTheirs
	plan *readmodel.PlannedRow
	mine *readmodel.MinePR
	sec  string   // itemSection: the section's id
	team string   // itemOther under a team subheading: owner/slug ("" otherwise)
	path []string // the ids of the sections the row is in, outermost first
}

// key names the row, to keep the cursor on it when the rows are read again.
func (it crossItem) key() string {
	switch it.kind {
	case itemSection:
		return sectionKey(it.sec)
	case itemChange:
		return "c\x00" + it.repo + "\x00" + it.row.ChangeID
	case itemOther:
		if it.team != "" {
			return fmt.Sprintf("o\x00%s\x00%d\x00%s", it.repo, it.pr.Number, it.team)
		}
		return fmt.Sprintf("o\x00%s\x00%d", it.repo, it.pr.Number)
	case itemMore:
		return "m\x00" + it.repo
	case itemPlanned:
		return "p\x00" + it.repo + "\x00" + it.plan.OpenDir().String()
	case itemMine:
		return fmt.Sprintf("n\x00%s\x00%d", it.repo, it.mine.Number)
	case itemRepo:
		return "R\x00" + it.repo
	case itemFold:
		return "F"
	case itemState:
		return "S\x00" + it.repo
	case itemAll:
		return "A\x00" + it.repo
	case itemTheirs:
		return fmt.Sprintf("t\x00%s\x00%d", it.repo, it.th.Number)
	}
	return "s\x00" + it.repo
}

// crossLine is a line of the view's body: item is the row it shows (-1: none).
type crossLine struct {
	text string
	item int
}

func baseName(p string) string { return filepath.Base(p) }

// folderName is the folder's last element, made safe.
func (c *CrossModel) folderName() string { return termsafe.Visible(baseName(c.opt.Folder)) }

// layout is the view's rows and the lines of its body.
func (c *CrossModel) layout(w int) ([]crossItem, []crossLine) {
	var items []crossItem
	var lines []crossLine
	add := func(text string, it *crossItem) {
		if it == nil {
			lines = append(lines, crossLine{text: text, item: -1})
			return
		}
		items = append(items, *it)
		lines = append(lines, crossLine{text: text, item: len(items) - 1})
	}
	if c.filtering {
		add(" / "+c.filter+"▏", nil)
	}
	if l := c.filterLine(); l != "" {
		add(l, nil)
	}
	if c.opt.Upper != "" {
		add(stDim.Render(" 上のフォルダ ("+oneLine(termsafe.Path(c.opt.Upper))+") もリポジトリですが、直下にリポジトリがあるので横断の画面を開きました"), nil)
	}
	if c.reg.Refused != "" {
		add(stWarn.Render(" "+oneLine(termsafe.Visible(termsafe.String(c.reg.Refused)))), nil)
	}
	if c.regErr != "" {
		add(stErr.Render(" 登録を読めません: "+oneLine(termsafe.Visible(termsafe.String(c.regErr)))), nil)
	}
	if c.regOK && c.reg.FromFolders {
		if c.reg.Unmovable.Unusable != "" {
			add(stWarn.Render(" "+tRegFoldersUnusable.F(c.lang, oneLine(termsafe.Visible(termsafe.String(c.reg.Unmovable.Unusable))))), nil)
		} else if len(c.reg.Repos) > 0 {
			add(stDim.Render(" "+tRegFromFolders.N(c.lang, len(c.reg.Repos), len(c.reg.Repos))), nil)
		}
		if n := c.reg.Unmovable.Count(); n > 0 {
			add(stWarn.Render(" "+tRegFoldersUnmovable.N(c.lang, n, n)), nil)
		}
	}
	if c.reg.Skipped > 0 {
		file := "repos.toml"
		if c.reg.FromFolders {
			file = "folders.toml"
		}
		add(stWarn.Render(" "+tRegSkipped.N(c.lang, c.reg.Skipped, c.reg.Skipped, file)), nil)
	}
	if !c.regOK && c.regErr == "" {
		add(" 読み込み中…", nil)
		return items, lines
	}
	if len(c.reg.Repos) == 0 && c.reg.Refused == "" {
		add(tRegEmpty1.In(c.lang), nil)
		add(tRegEmpty2.In(c.lang), nil)
		add(tRegEmpty3.F(c.lang, termsafe.Path(c.opt.ConfigFile)), nil)
		return items, lines
	}

	if c.page == pageRepos {
		c.repoRows(w, add)
		return items, lines
	}
	if c.page == pageRepo {
		c.repoTop(c.pageKey, w, add)
	}
	secs := c.sections(w)
	if len(secs) == 0 && c.filterOn() {
		add(tFilterNone.In(c.lang), nil)
	}
	c.putSections(secs, nil, add)
	if c.page == pageRepo {
		c.repoBottom(c.pageKey, w, add)
	}
	return items, lines
}

// sameRegistered reports whether a and b are the same registered repository, field by
// field.
func sameRegistered(a, b app.RegisteredRepo) bool { return reflect.DeepEqual(a, b) }

// repoLabels returns the cached display name per registration key, recomputing when
// c.reg.Repos changes.
func (c *CrossModel) repoLabels() map[string]string {
	if c.labels != nil && slices.EqualFunc(c.labelsFor, c.reg.Repos, sameRegistered) {
		return c.labels
	}
	c.labels = c.computeRepoLabels()
	c.labelsFor = slices.Clone(c.reg.Repos)
	return c.labels
}

// computeRepoLabels computes the display name per registration key, disambiguating
// colliding names with owner/name and colliding github/path entries with a shortened path
// (design.md 2.2).
func (c *CrossModel) computeRepoLabels() map[string]string {
	out := make(map[string]string, len(c.reg.Repos))
	nameCount := map[string]int{}
	ghCount := map[string]int{}
	baseOf := func(r app.RegisteredRepo) string {
		if r.Name != "" {
			return r.Name
		}
		if _, name, ok := strings.Cut(r.GitHub, "/"); ok && name != "" {
			return name
		}
		if r.Path != "" {
			return filepath.Base(r.Path)
		}
		return r.RepoKey()
	}
	for _, r := range c.reg.Repos {
		nameCount[strings.ToLower(baseOf(r))]++
		if r.GitHub != "" {
			ghCount[strings.ToLower(r.GitHub)]++
		}
	}
	for _, r := range c.reg.Repos {
		rk := r.RepoKey()
		base := oneLine(termsafe.Visible(baseOf(r)))
		gh := oneLine(termsafe.Visible(r.GitHub))
		var label string
		switch {
		case nameCount[strings.ToLower(baseOf(r))] <= 1:
			label = base
		case r.GitHub != "" && ghCount[strings.ToLower(r.GitHub)] <= 1:
			label = gh
		case r.GitHub != "":
			if r.Path != "" {
				label = gh + " (" + c.shortPath(r.Path) + ")"
			} else {
				label = gh
			}
		case r.Path != "":
			label = base + " (" + c.shortPath(r.Path) + ")"
		default:
			label = base
		}
		out[rk] = label
	}
	return out
}

func labelOf(labels map[string]string, key, fallback string) string {
	if l := labels[key]; l != "" {
		return l
	}
	if fallback != "" {
		return oneLine(termsafe.Visible(fallback))
	}
	if filepath.IsAbs(key) {
		return termsafe.Path(filepath.Base(key))
	}
	return oneLine(termsafe.Visible(key))
}

func (c *CrossModel) repoLabel(key, fallback string) string {
	return labelOf(c.repoLabels(), key, fallback)
}

func (c *CrossModel) shortPath(p string) string {
	for _, h := range []string{c.home, c.realHome} {
		if h == "" {
			continue
		}
		if p == h {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, h+string(filepath.Separator)); ok {
			return termsafe.Path("~/" + filepath.ToSlash(rest))
		}
	}
	return termsafe.Path(p)
}

func (c *CrossModel) bareMark(cr readmodel.CrossRepo) string {
	if !cr.Bare {
		return ""
	}
	if cr.WorktreeNote != "" {
		return tBareNote.F(c.lang, oneLine(termsafe.Visible(cr.WorktreeNote)))
	}
	if cr.Worktrees >= 0 {
		return tBareWorktrees.N(c.lang, cr.Worktrees, cr.Worktrees)
	}
	return tBareTag.In(c.lang)
}

// nameWidth is the width of the repositories' column.
func (c *CrossModel) nameWidth(labels map[string]string, w int) int {
	nw := 4
	for _, r := range c.reg.Repos {
		lbl := labels[r.RepoKey()]
		if lbl == "" {
			lbl = termsafe.Visible(r.Name)
		}
		nw = max(nw, ansi.StringWidth(lbl))
	}
	return min(nw, max(w/3, 14))
}

// syncNotes are the sync's notes by repository key and change ("" for the repository).
func (c *CrossModel) syncNotes() map[string]readmodel.CrossSyncNote {
	out := map[string]readmodel.CrossSyncNote{}
	if c.opt.Cross == nil {
		return out
	}
	for _, n := range c.opt.Cross.SyncNotes() {
		out[n.RepoKey()+"\x00"+n.ChangeID] = n
	}
	return out
}

// noteText is a sync's note shown right of a row ("" none).
func (c *CrossModel) noteText(n readmodel.CrossSyncNote, now time.Time) string {
	if n.Text == "" {
		return ""
	}
	t := n.Text.String()
	if rest, ok := strings.CutPrefix(t, "取り込めませんでした: "); ok {
		t = "取り込めませんでした (前回 " + ago(now, n.At) + "): " + rest
	}
	return "  " + stWarn.Render(t)
}

// stale is "(前回 n 秒前)" for a repository whose last reading failed.
func (c *CrossModel) stale(cr readmodel.CrossRepo, now time.Time) string {
	if !cr.Stale {
		return ""
	}
	s := int(max(now.Sub(cr.ReadAt), 0) / time.Second)
	return stDim.Render(" (前回 " + itoa(s) + " 秒前)")
}

// countWord is a count as shown: 9999+ beyond the bound.
func countWord(n int) string {
	if n > readmodel.MaxCount {
		return itoa(readmodel.MaxCount) + "+"
	}
	return itoa(n)
}

// markWord is a change's mark, drawn from its record's values only (design.md 8.1).
func markWord(mark string) string {
	switch mark {
	case readmodel.MarkFailed:
		return "✗ 失敗"
	case readmodel.MarkHeld:
		return "⏸ 保留"
	case readmodel.MarkSending:
		return "⇡ 送り出し中"
	case readmodel.MarkUser:
		return "● あなたの番"
	case readmodel.MarkAgent:
		return "◆ エージェント"
	case readmodel.MarkPRClosed:
		return "✗ PR 閉じた"
	}
	return "?"
}

// approvalWord is what an approval was for.
func approvalWord(kind string) string {
	switch kind {
	case "publish_pr":
		return "PR を出す"
	case "respond_pr":
		return "返信を送る"
	case "merge_pr":
		return "merge"
	case "review_pr":
		return "レビューを送る"
	}
	return "?"
}

// changeLine is a change's row: "  api    ● あなたの番    feat/login → main    ラウンド 2  未解決 3    3 分前".
func (c *CrossModel) changeLine(r readmodel.CrossRow, now time.Time, nw, w int, notes map[string]readmodel.CrossSyncNote, labels map[string]string) string {
	var counts string
	switch r.Mark {
	case readmodel.MarkFailed:
		counts = approvalWord(r.Approval) + ": 失敗しました"
	case readmodel.MarkHeld:
		counts = approvalWord(r.Approval) + ": 承認し直してください"
	case readmodel.MarkSending:
		counts = approvalWord(r.Approval)
	default:
		if r.PRNumber > 0 && r.State == "published" {
			counts = "PR #" + itoa(r.PRNumber)
			switch d := decisionWord(r.ReviewDecision); {
			case d != "":
				counts += " " + d
			case r.ReviewDecision == "?":
				counts += " ?"
			}
			if r.Awaiting > 0 {
				counts += "  返事がまだ " + countWord(r.Awaiting)
			}
			switch m := ciMark(r.Checks); {
			case m != "":
				counts += "  CI " + m
			case r.Checks == "?":
				counts += "  CI ?"
			}
			if !r.SyncedAt.IsZero() {
				counts += "  取り込み " + ago(now, r.SyncedAt)
			}
		} else {
			counts = "ラウンド " + countWord(r.Round)
			if r.Unresolved > 0 {
				counts += "  未解決 " + countWord(r.Unresolved)
			}
		}
	}
	when := ago(now, r.Updated)
	if r.Mark == readmodel.MarkAgent {
		when = ""
		if !r.HandedOffAt.IsZero() {
			when = ago(now, r.HandedOffAt) + "に渡した"
		}
	}
	rk := r.RepoKey()
	extra := ""
	if cr, ok := c.repos[rk]; ok {
		extra = c.stale(cr, now)
	}
	extra += c.noteText(notes[rk+"\x00"+r.ChangeID], now)
	branch := oneLine(r.Head) + " → " + oneLine(r.Base)
	if r.Edit {
		// A proposal of rewriting the pull request's title and body (E on the overview).
		branch = "✎ " + branch
	}
	cw := 30
	if w >= 120 {
		cw = 50
	}
	bw := max(w-2-(nw+1)-15-(cw+1)-14, 12)
	line := "  " + nameCol(labelOf(labels, rk, r.Repo), nw) + fit(markWord(r.Mark), 15) + fit(branch, bw) + " " +
		fit(counts, cw) + " " + when + extra
	return cut(line, w)
}

// otherLine is another person's pull request: "  api    #52  Add rate limiter    @alice    3 時間前".
func (c *CrossModel) otherLine(p readmodel.OtherPR, now time.Time, nw, w int, includeTeams bool, extraTeams []string, labels map[string]string) string {
	author := oneLine(p.Author)
	if author == "" {
		author = "?"
	}
	if author != "?" {
		author = "@" + author
	}
	var tags []string
	rk := p.RepoKey()
	if c.theirsOf(rk, p.Number) != "" {
		tags = append(tags, "▸ レビュー中")
		// Someone answered the threads the viewer started there (design-review.md 4.1),
		// counted from the store only.
		if n := c.theirsAwaiting(rk, p.Number); n > 0 {
			tags = append(tags, "返事あり "+countWord(n))
		}
		// GitHub had a newer head of it when last synced (the list's 新しい push).
		if c.theirsFetch(rk, p.Number) {
			tags = append(tags, tTheirsNewPush.In(c.lang))
		}
	}
	if includeTeams && len(p.Teams) > 0 {
		safe := make([]string, 0, len(p.Teams))
		for _, t := range p.Teams {
			if s := oneLine(t); s != "" {
				safe = append(safe, s)
			}
		}
		if len(safe) > 0 {
			tags = append(tags, strings.Join(safe, ","))
		}
	}
	for _, t := range extraTeams {
		if s := termsafe.Visible(oneLine(t)); s != "" {
			tags = append(tags, s)
		}
	}
	if p.TeamUnsure {
		tags = append(tags, "チーム?")
	}
	if p.Draft {
		tags = append(tags, "下書き")
	}
	// Screen 2 has no column of names (nw 0): its tags take that room.
	tagW := 24
	if nw <= 0 {
		tagW = 36
	}
	tw := max(w-2-(nw+1)-7-1-17-(tagW+1)-10, 12)
	line := "  " + nameCol(labelOf(labels, rk, p.Repo), nw) + fit("#"+itoa(p.Number), 7) + fit(p.Title, tw) + " " +
		fit(author, 16) + " " + fit(strings.Join(tags, " "), tagW) + " " + ago(now, p.UpdatedAt)
	return cut(line, w)
}

// header is the view's heading: the registration count and config path, plus summary counts.
func (c *CrossModel) header(w int) string {
	switch c.page {
	case pageRepos:
		return c.reposHeader(w)
	case pageRepo:
		return c.repoHeader(c.pageKey, w)
	}
	n := len(c.reg.Repos)
	cfg := termsafe.Path(c.opt.ConfigFile)
	var title string
	switch {
	case n > 0 && cfg != "":
		title = tRegHeaderWithCount.N(c.lang, n, n, cfg)
	case n > 0:
		title = tRegHeaderNoFile.N(c.lang, n, n)
	case cfg != "":
		title = tRegHeaderEmpty.F(c.lang, cfg)
	default:
		title = tRegHeaderEmptyNoDir.In(c.lang)
	}
	if done, total := c.syncProgress(); c.syncBusy {
		title += "  取り込み中 (" + itoa(done) + "/" + itoa(total) + ")"
	}
	user, awaiting, held, failed := 0, 0, 0, 0
	for _, r := range c.changeRows(nil) {
		switch r.Mark {
		case readmodel.MarkUser:
			user++
		case readmodel.MarkHeld:
			held++
		case readmodel.MarkFailed:
			failed++
		}
		awaiting += r.Awaiting
	}
	right := "あなたの番 " + itoa(user)
	if awaiting > 0 {
		right += " ・ 返事がまだ " + countWord(awaiting)
	}
	if held > 0 {
		right += " ・ 保留 " + itoa(held)
	}
	if failed > 0 {
		right += " ・ 失敗 " + itoa(failed)
	}
	if c.others != nil {
		n := 0
		for _, p := range c.others.PRs {
			if p.Ask == "direct" {
				n++
			}
		}
		if n > 0 {
			right += " ・ あなたに依頼 " + itoa(n)
		}
	}
	if n := c.mineCount(); n > 0 {
		right += " ・ " + tHdrMine.F(c.lang, n)
	}
	if n := c.plannedCount(); n > 0 {
		right += " ・ PR 予定 " + countWord(n)
	}
	if rw := ansi.StringWidth(right); w-1-rw-1 >= 24 && ansi.StringWidth(title)+rw+1 > w-1 {
		title = cut(title, w-1-rw-1)
	}
	return spread(title, right, w-1)
}

func (c *CrossModel) syncProgress() (int, int) {
	if c.opt.Cross == nil {
		return 0, 0
	}
	return c.opt.Cross.SyncProgress()
}

// render draws the view or the screen on top of it.
func (c *CrossModel) render() string {
	w := max(c.width, 20)
	if c.wk != nil {
		header, body, keys, st, bad := c.wk.view()
		status, isErr, confirm := c.status, c.isErr, c.confirm
		c.status, c.isErr, c.confirm = st, bad, nil
		defer func() { c.status, c.isErr, c.confirm = status, isErr, confirm }()
		return c.frame(header, body, keys)
	}
	switch {
	case c.help && c.page == pageDash && c.dash != nil:
		return c.renderDashHelp()
	case c.help && c.page == pageRepos:
		help := make([]string, 0, len(tReposHelp))
		for _, t := range tReposHelp {
			help = append(help, t.In(c.lang))
		}
		return c.frame(tReposHelpTitle.In(c.lang), help, "何かキーを押すと戻る")
	case c.help && c.page == pageRepo:
		help := make([]string, 0, len(tRepoHelp))
		for _, t := range tRepoHelp {
			help = append(help, t.In(c.lang))
		}
		return c.frame(tRepoHelpTitle.In(c.lang), help, "何かキーを押すと戻る")
	case c.help:
		help := slices.Insert(slices.Clone(crossHelp), 2, tCrossHelpFold.In(c.lang), tCrossHelpFilter.In(c.lang))
		help = append(help, tAllHelpBack.In(c.lang))
		return c.frame("yugao ─ キー (横断の画面)", help, "何かキーを押すと戻る")
	case c.mig != nil:
		return c.renderMig()
	case c.wtPick != nil:
		return c.renderWtPick()
	case c.planAsk != nil:
		return c.renderPlanAsk()
	case c.mineAsk != nil:
		return c.renderMineAsk()
	case c.place != nil:
		return c.renderPlace()
	case c.places != nil:
		return c.renderPlacePick()
	case c.getAsk != nil:
		return c.renderGet()
	case c.ghReg != nil && !c.ghReg.away:
		return c.renderGh()
	case c.pick != nil:
		return c.renderPick()
	case c.page == pageDash && c.dash != nil:
		return c.renderDash()
	}
	keys := c.viewKeys()
	items, lines := c.layout(w)
	room := c.room(keys)
	c.cursor = max(min(c.cursor, len(items)-1), 0)
	sel := -1
	for i, l := range lines {
		if l.item == c.cursor && len(items) > 0 {
			sel = i
		}
	}
	if sel >= 0 {
		c.off = scrollTo(c.off, sel, room, len(lines))
	} else {
		c.off = max(min(c.off, len(lines)-room), 0)
	}
	var body []string
	for i := c.off; i < len(lines) && i < c.off+room; i++ {
		l := lines[i].text
		if i == sel {
			l = stCursor.Render(fit("▶"+ansi.Strip(l)[1:], w))
		}
		body = append(body, l)
	}
	return c.frame(c.header(w), body, keys)
}

var crossHelp = []string{
	" 横断の画面  j/k 動く  ctrl+f/ctrl+b 1 画面  ctrl+d/ctrl+u 半画面",
	"             enter 開く (変更の行は概要、状態の行は一覧、ほかの人の PR と PR 予定と自分の PR はレビューを始める)  a 登録  x 登録を外す (データは消えません)",
	"             p 行のリポジトリの PR 予定の場所 (空にすると既定。name.git の形の bare は絶対パス)",
	"             P PR 予定の場所の既定 (worktree を置くフォルダ。リポジトリの中の相対パス。bare の .git・.bare の形は決めなくても直下を見る)",
	"             g GitHub から読み直す (ほかの人の PR と自分の PR の取り込み。60 秒に 1 回)",
	"             / 絞り込み (入力中も ↑/↓ で動く)  ctrl+r store を読み直す (GitHub には問い合わせない)  q 終わる",
	"             W Web の承認の鍵 (yugao web で使う passkey の登録と削除)",
	" 入ったリポジトリの一覧で esc を押すと、この画面に戻ります。",
	" ほかの人の PR のレビューは第 3 段階 (#26) で入れます。ブラウザで開くキーはありません。",
}

// viewKeys are the view's keys; while typing the filter, the ones that work there.
func (c *CrossModel) viewKeys() string {
	switch {
	case c.filtering:
		return "文字 絞り込む  ↑/↓ 動く  enter 絞り込みを決める  esc 絞り込みを消す"
	case !c.regOK || len(c.reg.Repos) == 0:
		return "a 登録  ? ヘルプ  q 終わる"
	case c.page == pageRepos:
		return tReposKeys.In(c.lang)
	case c.page == pageRepo:
		return tRepoKeys.In(c.lang)
	}
	return tAllKeys.In(c.lang)
}

// room is how many lines of body fit with keys.
func (c *CrossModel) room(keys string) int {
	base := max(c.height, 6) - 2 - 2 - len(c.keyLines(keys))
	return max(base-len(c.fitHereLines(keys)), 1)
}

// fitHereLines are the notice lines that fit above the body: a small screen keeps a
// line of body and drops the notice lines past it, so the screen grows no taller.
func (c *CrossModel) fitHereLines(keys string) []string {
	lines := c.hereLines(max(c.width, 20))
	n := max(max(c.height, 6)-2-2-len(c.keyLines(keys))-1, 0)
	if len(lines) > n {
		lines = lines[:n]
	}
	return lines
}

func (c *CrossModel) keyLines(keys string) []string {
	return wrap(keys, " ", max(c.width, 20))
}

// frame is the screen: header, a rule, body, a rule, the status line and the keys.
func (c *CrossModel) frame(header string, body []string, keys string) string {
	w, h := max(c.width, 20), max(c.height, 6)
	out := append([]string{stHeader.Render(cut(header, w))}, c.fitHereLines(keys)...)
	out = append(out, rule("", w))
	var bottom []string
	bottom = append(bottom, rule("", w))
	switch {
	case c.opening != "":
		bottom = append(bottom, stWarn.Render(cut(" "+c.opening, w)))
	case c.confirm != nil:
		bottom = append(bottom, stWarn.Render(cut(" "+c.confirm.text, w)))
	case c.status != "" && c.isErr:
		bottom = append(bottom, stErr.Render(cut(" "+c.status, w)))
	case c.status != "":
		bottom = append(bottom, cut(" "+c.status, w))
	default:
		bottom = append(bottom, "")
	}
	bottom = append(bottom, c.keyLines(keys)...)
	room := max(h-len(out)-len(bottom), 0)
	if len(body) > room {
		body = body[:room]
	}
	for _, l := range body {
		out = append(out, cut(l, w))
	}
	for i := len(body); i < room; i++ {
		out = append(out, "")
	}
	return strings.Join(append(out, bottom...), "\n")
}

// View draws the view, or the screen gone into.
func (c *CrossModel) View() tea.View {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inner != nil {
		return c.inner.View()
	}
	v := tea.NewView(c.render())
	v.AltScreen = true
	return v
}
