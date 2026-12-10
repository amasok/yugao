package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The cross-repo view's rows, keys and drawing (design.md 8.1, 8.3).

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
)

// crossItem is a row the cursor can be on.
type crossItem struct {
	kind itemKind
	repo string // the registered name ("" for a heading)
	row  *readmodel.CrossRow
	cr   *readmodel.CrossRepo // itemStatus, itemMore: nil while it is being read
	pr   *readmodel.OtherPR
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
		return "p\x00" + it.repo + "\x00" + it.plan.Worktree
	case itemMine:
		return fmt.Sprintf("n\x00%s\x00%d", it.repo, it.mine.Number)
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

// match reports whether the filter (lower case) is in any of s.
func match(f string, s ...string) bool {
	if f == "" {
		return true
	}
	return strings.Contains(strings.ToLower(strings.Join(s, " ")), f)
}

// changeRows are the changes of the repositories read, those m passes (nil: all), in the
// view's order.
func (c *CrossModel) changeRows(m *readmodel.CrossMatch) []readmodel.CrossRow {
	var rows []readmodel.CrossRow
	for _, r := range c.reg.Repos {
		cr, ok := c.repos[r.RepoKey()]
		if !ok || cr.Status != readmodel.CrossOK {
			continue
		}
		for _, row := range cr.Rows {
			if row.Key == "" {
				row.Key = r.RepoKey()
			}
			if m == nil || m.Change(row) {
				rows = append(rows, row)
			}
		}
	}
	readmodel.SortCrossRows(rows)
	return rows
}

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

	secs := c.sections(w)
	if len(secs) == 0 && c.crossFilter().Active() {
		add(tFilterNone.In(c.lang), nil)
	}
	c.putSections(secs, nil, add)
	return items, lines
}

// filterLine is the line of the filters on (design.md 2.1), "" with none; while typing,
// the text is on the line being typed.
func (c *CrossModel) filterLine() string {
	var parts []string
	if c.fRepo != "" {
		name, gh := c.repoLabel(c.fRepo, ""), ""
		for _, r := range c.reg.Repos {
			if r.RepoKey() == c.fRepo {
				gh = termsafe.Visible(r.GitHub)
			}
		}
		if gh != "" {
			parts = append(parts, tFilterRepoGH.F(c.lang, name, gh))
		} else {
			parts = append(parts, tFilterRepo.F(c.lang, name))
		}
	}
	switch c.fAuthor {
	case "":
	case readmodel.AuthorMe:
		parts = append(parts, tFilterAuthorMe.In(c.lang))
	default:
		parts = append(parts, tFilterAuthor.F(c.lang, termsafe.Visible(c.fAuthor)))
	}
	if c.filter != "" && !c.filtering {
		parts = append(parts, tFilterText.F(c.lang, c.filter))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + tFilterLine.F(c.lang, strings.Join(parts, tFilterSep.In(c.lang)))
}

// filterBy is r (repo) and u: the filter on is taken off, on any row; else the cursor's
// row gives its value (design.md 2.1).
func (c *CrossModel) filterBy(items []crossItem, repo bool) {
	cur := &c.fAuthor
	if repo {
		cur = &c.fRepo
	}
	if *cur != "" {
		*cur = ""
		c.refilter()
		return
	}
	if c.cursor < 0 || c.cursor >= len(items) || items[c.cursor].kind == itemSection {
		c.setStatus(tFilterOnRow.In(c.lang))
		return
	}
	it := items[c.cursor]
	switch {
	case repo:
		if it.repo == "" {
			c.setStatus(tFilterOnRow.In(c.lang))
			return
		}
		c.fRepo = it.repo
	case it.kind == itemOther:
		if it.pr.Author == "" || it.pr.Author == "?" {
			c.status, c.isErr = tAuthorUnknown.In(c.lang), true
			return
		}
		c.fAuthor = it.pr.Author
	case it.kind == itemChange, it.kind == itemPlanned, it.kind == itemMine:
		c.fAuthor = readmodel.AuthorMe
	default:
		c.setStatus(tAuthorNone.In(c.lang))
		return
	}
	c.refilter()
}

// refilter puts the cursor on the first row after the filters changed (design.md 1.3).
func (c *CrossModel) refilter() {
	c.cursor, c.selKey = 0, ""
	c.clamp()
}

// repoLabels returns the cached display name per registration key, recomputing when
// c.reg.Repos changes.
func (c *CrossModel) repoLabels() map[string]string {
	if c.labels != nil && slices.Equal(c.labelsFor, c.reg.Repos) {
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
	t := n.Text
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
	branch := r.Head + " → " + r.Base
	cw := 30
	if w >= 120 {
		cw = 50
	}
	bw := max(w-2-(nw+1)-15-(cw+1)-14, 12)
	line := "  " + fit(labelOf(labels, rk, r.Repo), nw) + " " + fit(markWord(r.Mark), 15) + fit(branch, bw) + " " +
		fit(counts, cw) + " " + when + extra
	return cut(line, w)
}

// otherLine is another person's pull request: "  api    #52  Add rate limiter    @alice    3 時間前".
func (c *CrossModel) otherLine(p readmodel.OtherPR, now time.Time, nw, w int, includeTeams bool, extraTeams []string, labels map[string]string) string {
	author := termsafe.Visible(oneLine(p.Author))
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
	}
	if includeTeams && len(p.Teams) > 0 {
		safe := make([]string, 0, len(p.Teams))
		for _, t := range p.Teams {
			if s := termsafe.Visible(oneLine(t)); s != "" {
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
	tw := max(w-2-(nw+1)-7-1-17-25-10, 12)
	line := "  " + fit(labelOf(labels, rk, p.Repo), nw) + " " + fit("#"+itoa(p.Number), 7) + fit(termsafe.Visible(oneLine(p.Title)), tw) + " " +
		fit(author, 16) + " " + fit(strings.Join(tags, " "), 24) + " " + ago(now, p.UpdatedAt)
	return cut(line, w)
}

// header is the view's heading: the registration count and config path, plus summary counts.
func (c *CrossModel) header(w int) string {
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
	case c.help:
		help := slices.Insert(slices.Clone(crossHelp), 2, tCrossHelpFold.In(c.lang), tCrossHelpFilter.In(c.lang))
		return c.frame("yugao ─ キー (横断の画面)", help, "何かキーを押すと戻る")
	case c.mig != nil:
		return c.renderMig()
	case c.planAsk != nil:
		return c.renderPlanAsk()
	case c.mineAsk != nil:
		return c.renderMineAsk()
	case c.place != nil:
		return c.renderPlace()
	case c.pick != nil:
		return c.renderPick()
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
	"             p PR 予定の場所 (worktree を置くフォルダ。登録したリポジトリの中の相対パス。設定したときだけ PR 予定の段を出す)",
	"             g GitHub から読み直す (ほかの人の PR と自分の PR の取り込み。60 秒に 1 回)",
	"             / 絞り込み (入力中も ↑/↓ で動く)  ctrl+r store を読み直す (GitHub には問い合わせない)  q 終わる",
	"             W Web の承認の鍵 (yugao web で使う passkey の登録と削除)",
	" 入ったリポジトリの一覧で esc を押すと、この画面に戻ります。",
	" ほかの人の PR のレビューは第 3 段階 (#26) で入れます。ブラウザで開くキーはありません。",
}

// pageMove is the row the cursor goes to on a paging key (#107): the row about a screen
// (ctrl+f/ctrl+b) or half of one (ctrl+d/ctrl+u) of lines away, counting the lines that
// are not rows (headings, notes) as render shows them, and stopping at the first and last
// rows.
func (c *CrossModel) pageMove(key string) int {
	items, lines := c.layout(max(c.width, 20))
	if len(items) == 0 {
		return 0
	}
	step := pageStep(c.room(c.viewKeys()), key)
	sel := -1
	for i, l := range lines {
		if l.item == c.cursor {
			sel = i
			break
		}
	}
	if sel < 0 {
		return c.cursor
	}
	target := max(min(sel+step, len(lines)-1), 0)
	if step > 0 {
		// The last row at or above the target; past the last row, the last row.
		for i := target; i > sel; i-- {
			if lines[i].item >= 0 {
				return lines[i].item
			}
		}
		for i := target + 1; i < len(lines); i++ {
			if lines[i].item >= 0 {
				return lines[i].item
			}
		}
		return c.cursor
	}
	for i := target; i < sel; i++ {
		if lines[i].item >= 0 {
			return lines[i].item
		}
	}
	for i := target - 1; i >= 0; i-- {
		if lines[i].item >= 0 {
			return lines[i].item
		}
	}
	return c.cursor
}

// viewKeys are the view's keys; while typing the filter, the ones that work there.
func (c *CrossModel) viewKeys() string {
	switch {
	case c.filtering:
		return "文字 絞り込む  ↑/↓ 動く  enter 絞り込みを決める  esc 絞り込みを消す"
	case !c.regOK || len(c.reg.Repos) == 0:
		return "a 登録  ? ヘルプ  q 終わる"
	}
	return tCrossKeys.In(c.lang)
}

// room is how many lines of body fit with keys.
func (c *CrossModel) room(keys string) int {
	return max(max(c.height, 6)-2-2-len(c.keyLines(keys)), 1)
}

func (c *CrossModel) keyLines(keys string) []string {
	return wrap(keys, " ", max(c.width, 20))
}

// frame is the screen: header, a rule, body, a rule, the status line and the keys.
func (c *CrossModel) frame(header string, body []string, keys string) string {
	w, h := max(c.width, 20), max(c.height, 6)
	out := []string{stHeader.Render(cut(header, w)), rule("", w)}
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

// clamp keeps the cursor on the row it was on; on the first row that is not a heading till
// the user moves it, and when no row was chosen (design.md 1.3).
func (c *CrossModel) clamp() {
	items, _ := c.layout(max(c.width, 20))
	if !c.picked || c.selKey == "" {
		c.cursor = firstRow(items)
	} else {
		for i, it := range items {
			if it.key() == c.selKey {
				c.cursor = i
				return
			}
		}
		c.cursor = max(min(c.cursor, len(items)-1), 0)
	}
	if c.cursor < len(items) {
		c.selKey = items[c.cursor].key()
	}
}

// key handles a key of the view.
func (c *CrossModel) key(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if c.opening != "" {
		// Nothing while going in; while migrating not even quitting (design.md 8.5).
		if s == "ctrl+c" && !c.migrating {
			return tea.Quit
		}
		return nil
	}
	if s == "ctrl+c" {
		return tea.Quit
	}
	if c.wk != nil {
		cmd, closed := c.wk.key(s)
		if closed {
			c.wk = nil
		}
		return cmd
	}
	if c.confirm != nil {
		cf := c.confirm
		c.confirm = nil
		if s == "y" || s == "Y" {
			return cf.yes()
		}
		if f := cf.keys[s]; f != nil {
			return f()
		}
		c.setStatus("やめました")
		return nil
	}
	if c.help {
		c.help = false
		return nil
	}
	if c.mig != nil {
		return c.migKey(s)
	}
	if c.planAsk != nil {
		return c.planAskKey(s)
	}
	if c.mineAsk != nil {
		return c.mineAskKey(s)
	}
	if c.place != nil {
		return c.placeKey(k)
	}
	if c.pick != nil {
		return c.pickKey(k)
	}
	if c.filtering {
		return c.filterKey(k)
	}
	c.status = ""
	items, _ := c.layout(max(c.width, 20))
	onHeading := c.cursor >= 0 && c.cursor < len(items) && items[c.cursor].kind == itemSection
	switch {
	case s == "z", s == "Z", s == "enter" && onHeading:
		// The sections fold and the rows move: fold puts the cursor (design.md 1.3).
		c.picked = true
		c.fold(items, s == "Z")
		return nil
	case s == "x" && onHeading:
		c.setStatus(tXOnHeading.In(c.lang))
		return nil
	case s == "r", s == "u":
		// The rows change: refilter puts the cursor (design.md 1.3).
		c.filterBy(items, s == "r")
		return nil
	case s == "esc":
		// Every filter goes; the folded sections stay (design.md 2.1).
		if c.crossFilter().Active() {
			c.filter, c.fRepo, c.fAuthor = "", "", ""
			c.refilter()
		}
		return nil
	}
	switch s {
	case "j", "down", "k", "up", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "home", "G", "end":
		c.picked = true
	}
	defer func() {
		c.cursor = max(min(c.cursor, len(items)-1), 0)
		if c.cursor < len(items) {
			c.selKey = items[c.cursor].key()
		}
	}()
	switch s {
	case "q":
		return tea.Quit
	case "?":
		c.help = true
	case "j", "down":
		c.cursor = min(c.cursor+1, len(items)-1)
	case "k", "up":
		c.cursor = max(c.cursor-1, 0)
	case "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u":
		c.cursor = c.pageMove(s)
	case "home":
		c.cursor = firstRow(items)
	case "G", "end":
		c.cursor = lastRow(items)
	case "/":
		c.filtering = true
	case "ctrl+r":
		c.setStatus("読み直しています")
		return tea.Batch(c.loadReg())
	case "g":
		return tea.Batch(c.readOthers(true), c.syncOwn(true))
	case "W":
		w, cmd, why := openWebKeys(c.ctx, c.opt.WebKeys, c.opt.Now)
		if w == nil {
			c.status, c.isErr = why, true
			return nil
		}
		c.wk = w
		return cmd
	case "a":
		if c.reg.Refused != "" {
			c.status, c.isErr = c.reg.Refused, true
			return nil
		}
		return c.openPick()
	case "x":
		if c.cursor >= len(items) {
			return nil
		}
		if c.reg.Refused != "" {
			c.status, c.isErr = c.reg.Refused, true
			return nil
		}
		return c.askUnregister(items[c.cursor].repo)
	case "p":
		return c.askPlace()
	case "enter":
		if c.cursor >= len(items) {
			return nil
		}
		return c.enterItem(items[c.cursor])
	}
	return nil
}

// filterKey edits the filter: typed text, backspace, enter keeps it, esc clears it. ↑/↓
// still move the cursor while typing (#106).
func (c *CrossModel) filterKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "up", "down":
		c.picked = true
		items, _ := c.layout(max(c.width, 20))
		if k.String() == "down" {
			c.cursor = min(c.cursor+1, len(items)-1)
		} else {
			c.cursor = max(c.cursor-1, 0)
		}
		c.cursor = max(c.cursor, 0)
		if c.cursor < len(items) {
			c.selKey = items[c.cursor].key()
		}
		return nil
	case "enter":
		c.filtering = false
	case "esc":
		c.filtering, c.filter = false, ""
	case "backspace":
		if r := []rune(c.filter); len(r) > 0 {
			c.filter = string(r[:len(r)-1])
		}
	default:
		if k.Text != "" && len([]rune(c.filter)) < 100 {
			c.filter += termsafe.Visible(termsafe.String(k.Text))
		}
	}
	c.cursor = 0
	c.selKey = ""
	c.clamp()
	return nil
}

// askUnregister asks before taking key out of the registration (its store is not
// touched).
func (c *CrossModel) askUnregister(key string) tea.Cmd {
	n := c.repoLabel(key, "")
	cross, gen := c.opt.Cross, c.gen
	c.confirm = &confirmState{text: n + " の登録を外しますか (データは消えません) y/n", yes: func() tea.Cmd {
		ctx := c.ctx
		return func() tea.Msg {
			err := cross.Unregister(ctx, me, key)
			return crossWriteMsg{gen: gen, status: n + " の登録を外しました", err: err}
		}
	}}
	return nil
}

// enterItem is enter on a row (design.md 8.3).
func (c *CrossModel) enterItem(it crossItem) tea.Cmd {
	name := c.repoLabel(it.repo, "")
	if cr, ok := c.repos[it.repo]; ok && cr.Bare {
		switch it.kind {
		case itemStatus, itemMore, itemChange, itemPlanned, itemMine:
			c.setStatus(tCrossBareEnter.In(c.lang))
			return nil
		}
	}
	switch it.kind {
	case itemOther:
		// Another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md
		// 3.1): its open change is opened; else it is started once the user says y.
		p := *it.pr
		if id := c.theirsOf(it.repo, p.Number); id != "" {
			return c.enter(enterReq{name: it.repo, change: id})
		}
		label := theirsLabel(p.Number, p.Author, p.Title)
		repo := it.repo
		// The pull request was read of the registration's owner/name: the repository gone
		// into must be recorded as that one.
		expect := ""
		for _, r := range c.reg.Repos {
			if r.RepoKey() == repo {
				expect = r.GitHub
			}
		}
		if expect == "" {
			c.status, c.isErr = name+" の GitHub のリポジトリが分かりません", true
			return nil
		}
		c.confirm = &confirmState{text: label + " のレビューを始めます。head を取ってきます (チェックアウトしません)  y 始める  esc やめる",
			yes: func() tea.Cmd {
				return c.enter(enterReq{name: repo, pr: p.Number, label: label, expect: expect})
			}}
		return nil
	case itemChange:
		return c.enter(enterReq{name: it.repo, change: it.row.ChangeID})
	case itemMore:
		return c.enter(enterReq{name: it.repo})
	case itemPlanned:
		return c.askPlanned(it)
	case itemMine:
		return c.askMine(it)
	}
	cr := it.cr
	if cr == nil {
		c.setStatus(name + " を読んでいます")
		return nil
	}
	switch cr.Status {
	case readmodel.CrossOK:
		return c.enter(enterReq{name: it.repo})
	case readmodel.CrossMissing:
		c.setStatus(tCrossMissingEnter.F(c.lang, name))
	case readmodel.CrossNoData:
		c.setStatus(name + " にはまだ yugao のレビューがありません (エージェントが yugao review start で始めます)")
	case readmodel.CrossNewer:
		c.status, c.isErr = name+" は新しい yugao のデータです。新しい yugao で開いてください", true
	case readmodel.CrossOlder:
		return c.migPeek(it.repo)
	default:
		c.status, c.isErr = name+": "+cr.Reason, true
	}
	return nil
}

// theirsOf is the open change of pull request number of the registered repository key,
// as its store was last read ("" when none).
func (c *CrossModel) theirsOf(key string, number int) string {
	if r, ok := c.repos[key]; ok {
		return r.Theirs[number]
	}
	return ""
}

// theirsAwaiting is how many threads of the viewer's someone answered on pull request
// number of the registered repository key, as its store was last read.
func (c *CrossModel) theirsAwaiting(key string, number int) int {
	if r, ok := c.repos[key]; ok {
		return r.TheirsAwaiting[number]
	}
	return 0
}

// migPeek reads the store again (only to read) before the migration's confirmation
// (design.md 8.5).
func (c *CrossModel) migPeek(key string) tea.Cmd {
	if c.peeking[key] {
		c.setStatus(c.repoLabel(key, "") + " を読んでいます")
		return nil
	}
	c.peeking[key] = true
	gen, ctx, cross := c.gen, c.bg, c.opt.Cross
	return func() tea.Msg { return migPeekMsg{gen: gen, name: key, repo: cross.Peek(ctx, key)} }
}
