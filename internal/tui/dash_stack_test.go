package tui

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The stacks on the dashboard (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 2・10 章): the
// pictures of the design, drawn from the stores' layers and GitHub's lists.

const (
	stk368  = "chg_01J00000000000000000000368"
	stk366  = "chg_01J00000000000000000000366"
	stk364  = "chg_01J00000000000000000000364"
	stkWarn = "chg_01J00000000000000000000400"
	stkFix  = "chg_01J00000000000000000000401"
	stk88   = "chg_01J00000000000000000000088"
	stk372  = "chg_01J00000000000000000000372"
	stk371  = "chg_01J00000000000000000000371"
)

func stackOID(c string) string { return strings.Repeat(c, 40) }

// stackModel is the dashboard of the design's pictures: in tasknote your pull requests
// #368 on #366 on #364 (a GitHub stack, unless loose: then joined by their bases only),
// and octocat's #373 on #372 on #371 (#373 not taken in); #366 is to be stacked again when
// stale.
func stackModel(t *testing.T, w, h int, loose, stale bool) *CrossModel {
	t.Helper()
	return stackModelOf(t, w, h, loose, stale, false)
}

// stackLocalModel is stackModel with your change feat/due-warn on #368, before its pull
// request.
func stackLocalModel(t *testing.T, w, h int) *CrossModel {
	t.Helper()
	return stackModelOf(t, w, h, false, false, true)
}

func stackModelOf(t *testing.T, w, h int, loose, stale, local bool) *CrossModel {
	t.Helper()
	row := func(repo, id, head, base, title string, n int, ago time.Duration) readmodel.CrossRow {
		r := xrow(repo, id, "user")
		r.Head, r.Base, r.Title, r.Updated = termsafe.TextOf(head), termsafe.TextOf(base), termsafe.TextOf(title), reposNow.Add(-ago)
		if n > 0 {
			r.State, r.PRNumber, r.PRState = "published", n, review.PROpen
		}
		return r
	}
	p368 := row("tasknote", stk368, "feat/due-list", "feat/due-sort", "一覧に期限の列を出す", 368, 20*time.Minute)
	p368.ThreadStates.Waiting = 1
	p366 := row("tasknote", stk366, "feat/due-sort", "feat/due-type", "期限のないタスクを最後に並べる", 366, 4*time.Minute)
	p366.ThreadStates, p366.Proposals = readmodel.ThreadStateCounts{New: 2, Unreplied: 2}, 3
	p364 := row("tasknote", stk364, "feat/due-type", "main", "タスクに期限を足す", 364, 9*time.Minute)
	warn := row("tasknote", stkWarn, "feat/due-warn", "feat/due-list", "期限切れを赤で出す", 0, time.Minute)
	warn.Proposals, warn.Unread = 2, 1
	fix := row("tasknote", stkFix, "fix/empty-title", "main", "空の題を断る", 0, time.Hour)
	p88 := row("api-gw", stk88, "feat/limiter", "main", "ログインの失敗を数える", 88, 5*time.Minute)

	entry := func(r readmodel.CrossRow, pos int, decision string) readmodel.StackEntry {
		e := readmodel.StackEntry{Title: r.Title.String(), Mine: true, Decision: decision,
			Node: review.StackNode{ChangeID: r.ChangeID, Number: r.PRNumber, Head: r.Head.String(), Base: r.Base.String()}}
		if r.PRNumber > 0 {
			e.PRState, e.CI = review.PROpen, "SUCCESS"
			if !loose {
				e.Node.Stack = review.StackRef{Number: 900, Position: pos, Size: 3}
			}
		}
		return e
	}
	e368, e366, e364 := entry(p368, 3, ""), entry(p366, 2, "CHANGES_REQUESTED"), entry(p364, 1, "APPROVED")
	e366.Awaiting = 2
	e364.HeadOID, e366.HeadOID, e368.HeadOID = stackOID("a"), stackOID("b"), stackOID("c")
	e366.UnderOID, e368.UnderOID = stackOID("a"), stackOID("b")
	if stale {
		e366.UnderOID = stackOID("9") // #364 has commits #366 is not on
	}
	theirs := func(id string, n, pos int, head, base, title string) (readmodel.TheirsRow, readmodel.StackEntry) {
		return readmodel.TheirsRow{Number: n, ChangeID: id, Title: termsafe.TextOf(title), Updated: reposNow.Add(-30 * time.Minute)},
			readmodel.StackEntry{Title: title, PRState: review.PROpen, CI: "SUCCESS",
				Node: review.StackNode{ChangeID: id, Number: n, Head: head, Base: base, Stack: review.StackRef{Number: 901, Position: pos, Size: 3}}}
	}
	t372, e372 := theirs(stk372, 372, 2, "tag-parse", "tag-type", "タグの書き方を読み取る")
	t372.ThreadStates = readmodel.ThreadStateCounts{New: 1, Unreplied: 1}
	e372.Awaiting = 1
	t371, e371 := theirs(stk371, 371, 1, "tag-type", "main", "タスクにタグを持たせる")
	e371.Decision = "APPROVED"

	tasknote := okRepo("tasknote", p368, p366, p364, fix)
	tasknote.Theirs = map[int]string{372: stk372, 371: stk371}
	tasknote.TheirsOpen = []readmodel.TheirsRow{t372, t371}
	eWarn := entry(warn, 0, "")
	eWarn.UnderOID = stackOID("c")
	tasknote.StackEntries = []readmodel.StackEntry{e368, e366, e364, entry(fix, 0, ""), e372, e371}
	if local {
		tasknote.Rows = append(tasknote.Rows, warn)
		tasknote.StackEntries = append(tasknote.StackEntries, eWarn)
	}
	gw := okRepo("api-gw", p88)
	gw.StackEntries = []readmodel.StackEntry{entry(p88, 0, "")}
	c := reposModel(t, reposOpts(), w, h, regOf("tasknote", "api-gw"), map[string]readmodel.CrossRepo{"tasknote": tasknote, "api-gw": gw})
	other := func(repo string, n, pos int, head, base, title, author string, ago time.Duration) readmodel.OtherPR {
		p := readmodel.OtherPR{Key: repo, Repo: repo, Number: n, Title: termsafe.TextOf(title), Author: termsafe.TextOf(author),
			Ask: "direct", UpdatedAt: reposNow.Add(-ago), Head: termsafe.TextOf(head), Base: termsafe.TextOf(base)}
		if pos > 0 {
			p.Stack = review.StackRef{Number: 901, Position: pos, Size: 3}
		}
		return p
	}
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow.Add(-time.Minute), Viewer: "you", PRs: []readmodel.OtherPR{
		other("tasknote", 373, 3, "tag-filter", "tag-parse", "タグで絞り込む画面を足す", "octocat", 30*time.Minute),
		other("tasknote", 372, 2, "tag-parse", "tag-type", "タグの書き方を読み取る", "octocat", 30*time.Minute),
		other("tasknote", 371, 1, "tag-type", "main", "タスクにタグを持たせる", "octocat", time.Hour),
		other("tasknote", 42, 0, "ignore-case", "main", "絞り込みで大文字と小文字を区別しない", "octocat", time.Hour),
		other("api-gw", 90, 0, "count-login", "main", "ログインの失敗を数える", "alice", 2*time.Hour),
	}}})
	rpress(c, "d")
	return c
}

// stackGap is the room between two columns of a row: 3 spaces or more after a word.
var stackGap = regexp.MustCompile(`(\S) {3,}`)

// stackList are the lines of the list's panel (the preview hidden), their frame cut off,
// the spaces at their ends too, and the room between two columns made 3 spaces: the rows
// as the design draws them, whatever the screen's width.
func stackList(t *testing.T, c *CrossModel) []string {
	t.Helper()
	var out []string
	for l := range strings.SplitSeq(crossScreen(c), "\n") {
		i := strings.Index(l, gl().Round.Left)
		if i < 0 {
			continue
		}
		l = l[i+len(gl().Round.Left):]
		if j := strings.LastIndex(l, gl().Round.Right); j >= 0 {
			l = l[:j] // (the frame's, not a stack's line)
		}
		if l = strings.TrimRight(l, " "); l != "" {
			out = append(out, stackGap.ReplaceAllString(l, "$1   "))
		}
	}
	return out
}

// wantRows fails unless got has want's lines one after another.
func wantRows(t *testing.T, got []string, want ...string) {
	t.Helper()
	for i := range got {
		if i+len(want) <= len(got) && slices.Equal(got[i:i+len(want)], want) {
			return
		}
	}
	t.Errorf("the list has not these lines one after another:\n%s\nthe list:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
}

// Section 2 as the design draws it: the stack's rows together where its row of the most
// replies is, the upper layer first, solid lines, where each is, the trunk after the
// lowest; the other rows 2 cells in.
func TestDashStackMine(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 120, 30, false, false)
	rpress(c, "2", "p") // (the list alone: the lines as wide as the design's)
	s := crossScreen(c)
	t.Logf("\n%s", s)
	wantRows(t, stackList(t, c),
		"▌ ┌ #368   一覧に期限の列を出す   …1",
		"▌ │   3/3 · tasknote · you · 20 分前 · feat/due-list",
		"  ├ #366   期限のないタスクを最後に並べる   ●2 !2  ◆3",
		"  │   2/3 · tasknote · you · 4 分前 · feat/due-sort",
		"  └ #364   タスクに期限を足す",
		"           1/3 · tasknote · you · 9 分前 · feat/due-type → main",
		"    #88   ログインの失敗を数える",
		"           api-gw · you · 5 分前 · feat/limiter",
	)
	for _, want := range []string{"2 自分の PR 4", "4 件 ・ 並び: 返事待ちの多い順 (重なりはまとめて並べる)",
		"┆ 点線: base でつないだだけ  薄い行: ほかのセクションの段 (数えない)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	// The other order keeps the stack together, where its newest row is: #88 is newer than
	// #364 and #368, and still under them.
	rpress(c, "s")
	if got := dashOrder(c); !slices.Equal(got, []string{"change:368:一覧に期限の列を出す", "change:366:期限のないタスクを最後に並べる",
		"change:364:タスクに期限を足す", "change:88:ログインの失敗を数える"}) {
		t.Errorf("by update: %v", got)
	}
	// A list with no stack is as it was: no lines, no cells before the rows, no legend.
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, "repo:api-gw")
	rpress(c, "enter")
	s = crossScreen(c)
	if strings.Contains(s, "重なり") || strings.Contains(s, "点線") || !slices.Contains(stackList(t, c), "▌ #88   ログインの失敗を数える") {
		t.Errorf("a list with no stack changed:\n%s", s)
	}
}

// The preview's list of the layers and what to do next (design-tui.md 2.1).
func TestDashStackPreview(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 160, 30, false, false)
	rpress(c, "2", "j")
	s := crossScreen(c)
	t.Logf("\n%s", s)
	for _, want := range []string{"─ 重なり 2/3 ・ GitHub の stack ─", "  #368  一覧に期限の列を出す", "▌ #366  期限のないタスクを最後",
		"変更の依頼", "✓ 承認済み", "CI ✓", "次     返事をしていない指摘が 2 件 (この段)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	// The layers from the top down, then the trunk.
	i368, i366, i364, trunk := strings.Index(s, "  #368  一覧"), strings.Index(s, "▌ #366  "), strings.Index(s, "  #364  タスク"), strings.LastIndex(s, "        main")
	if !(0 < i368 && i368 < i366 && i366 < i364 && i364 < trunk) {
		t.Errorf("the layers' order: %d %d %d %d", i368, i366, i364, trunk)
	}
	// Section 3: the change before its pull request on top, joined by its base only.
	c = stackLocalModel(t, 160, 30)
	rpress(c, "3")
	s = crossScreen(c)
	t.Logf("\n%s", s)
	for _, want := range []string{"─ 重なり 4/4 ┆ 上の 1 枚はつないだだけ ─", "▌ 手元  期限切れを赤で出す", "PR の前",
		"次     PR を出す (下の 3 枚は GitHub にある)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	// English; and at 120 cells, in both languages, no line is wider than the screen.
	c.lang = i18n.En
	s = crossScreen(c)
	t.Logf("\n%s", s)
	for _, want := range []string{"stack 4/4 ┆ top 1 joined by base only", "open the PR (3 below are on GitHub)", "▌ local "} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		c = stackLocalModel(t, 120, 30)
		c.lang = l
		rpress(c, "3")
		s = crossScreen(c)
		t.Logf("\n%s", s)
		for i, line := range strings.Split(s, "\n") {
			if cellWidth(line) > 120 {
				t.Errorf("%v: line %d is %d wide", l, i, cellWidth(line))
			}
		}
	}
}

// Section 3: the layers that are your pull requests are faint rows of the stack, a dotted
// line down to the first of them, not counted, and enter on one opens its change.
func TestDashStackLocalFaintRows(t *testing.T) {
	t.Parallel()
	c := stackLocalModel(t, 120, 30)
	rpress(c, "3", "p")
	s := crossScreen(c)
	t.Logf("\n%s", s)
	list := stackList(t, c)
	var marks []string
	for _, l := range list {
		for _, row := range []string{"feat/due-warn", "feat/due-list", "feat/due-sort", "feat/due-type", "fix/empty-title"} {
			if strings.Contains(l, row) {
				marks = append(marks, string([]rune(l)[2])+" "+row) // (after the cursor's 2 cells)
			}
		}
	}
	if want := []string{"┌ feat/due-warn", "┆ feat/due-list", "│ feat/due-sort", "└ feat/due-type", "  fix/empty-title"}; !slices.Equal(marks, want) {
		t.Errorf("the lines: %q, want %q", marks, want)
	}
	for row, want := range map[string]string{"feat/due-list": "#368 一覧に期限の列を出す", "feat/due-sort": "2 自分の PR", "feat/due-warn": "◆2 ●1"} {
		if l := localLineOf(s, row); !strings.Contains(l, want) {
			t.Errorf("row %s: no %q: %q", row, want, l)
		}
	}
	for _, want := range []string{"3 ローカルの変更 2", "2 件 ・ 並び: 更新の新しい順 (重なりはまとめて並べる)", "薄い行: ほかのセクションの段 (数えない)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	// The faint rows are picked like the others: the preview says what the row is.
	rpress(c, "j", "p")
	rows := c.dashRows()
	if r := rows[c.dash.cursor(rows)]; r.Kind != readmodel.DashStackRef || r.Number != 368 {
		t.Fatalf("j went to %s #%d", r.Kind, r.Number)
	}
	if s := crossScreen(c); !strings.Contains(s, "ほかのセクションの段 (ここでは数えない)") || !strings.Contains(s, "enter この段を開く") ||
		!strings.Contains(s, "▌ #368  ") {
		t.Errorf("a faint row's preview:\n%s", s)
	}
	// enter opens the change, the row of section 2.
	c.opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		return Options{}, nil, errors.New("stub")
	}
	cmd := c.dashKey("enter")
	if cmd == nil {
		t.Fatalf("enter on a faint row did nothing (status %q)", c.status)
	}
	if msg, ok := enteredOf(cmd()); !ok || msg.req.name != "tasknote" || msg.req.change != stk368 {
		t.Errorf("enter = %#v", msg.req)
	}
}

// Section 1: another person's stack, one of its pull requests not taken in yet.
func TestDashStackTheirs(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 120, 30, false, false)
	rpress(c, "1", "p")
	s := crossScreen(c)
	t.Logf("\n%s", s)
	wantRows(t, stackList(t, c),
		"▌ ┌ #373   タグで絞り込む画面を足す",
		"▌ │   3/3 · tasknote · octocat · 30 分前",
		"  ├ #372   タグの書き方を読み取る   ●1 !1",
		"  │   2/3 · tasknote · octocat · 30 分前",
		"  └ #371   タスクにタグを持たせる",
		"           1/3 · tasknote · octocat · 1 時間前 · → main",
		"    #42   絞り込みで大文字と小文字を区別しない",
		"           tasknote · octocat · 1 時間前",
	)
	if !strings.Contains(s, "1 レビュー待ち 5") {
		t.Errorf("the count:\n%s", s)
	}
	// Seen from #372: the states are as you see them, and what is next is its reply.
	rpress(c, "p", "j")
	s = crossScreen(c)
	t.Logf("\n%s", s)
	for _, want := range []string{"─ 重なり 2/3 ・ GitHub の stack ─", "まだ見ていない", "レビュー中", "#372 に返事が 1 件"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	// #371 is approved on GitHub, by whoever: that is not said as yours.
	if strings.Contains(s, "承認済み") {
		t.Errorf("GitHub's decision of another person's layer is shown as a state:\n%s", s)
	}
}

// Section 2 with a layer before its pull request on top: a faint row there too, which the
// cursor does not start on, with its own keys, and kept by author:@me as its row is yours.
func TestDashStackMineFaintRow(t *testing.T) {
	t.Parallel()
	c := stackLocalModel(t, 120, 30)
	rpress(c, "2", "p")
	s := crossScreen(c)
	t.Logf("\n%s", s)
	list := stackList(t, c)
	if len(list) < 3 || !strings.Contains(list[1], "┌ 手元") || !strings.Contains(list[1], "期限切れを赤で出す") ||
		!strings.Contains(list[1], "3 ローカルの変更") || !strings.HasPrefix(list[2], "▌ ┆ #368") {
		t.Errorf("the faint row and the cursor under it:\n%s", strings.Join(list, "\n"))
	}
	if !strings.Contains(s, "2 自分の PR 4") || !strings.Contains(s, "4 件 ・") {
		t.Errorf("the faint row is counted:\n%s", s)
	}
	keys := func() string {
		ls := strings.Split(strings.TrimRight(crossScreen(c), "\n "), "\n")
		return ls[len(ls)-1]
	}
	onRow := keys()
	rpress(c, "k")
	rows := c.dashRows()
	if r := rows[c.dash.cursor(rows)]; r.Kind != readmodel.DashStackRef {
		t.Fatalf("k went to %s", r.Kind)
	}
	if got := keys(); got == onRow || !strings.Contains(got, "enter") || strings.Contains(got, "@") {
		t.Errorf("a faint row's keys: %q (a row's: %q)", got, onRow)
	}
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, "author:@me")
	rpress(c, "enter")
	if list := stackList(t, c); !slices.ContainsFunc(list, func(l string) bool { return strings.Contains(l, "┌ 手元") }) {
		t.Errorf("author:@me dropped your layer's faint row:\n%s", strings.Join(list, "\n"))
	}
}

// The second line gives way to the mark of what is to be done, however long the trunk's
// name; a trunk that moved is not said as a lower layer that changed; and the preview's
// numbers are as wide as the longest.
func TestDashStackLongNames(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 120, 30, false, false)
	st := &readmodel.Stack{Trunk: termsafe.TextOf("release/" + strings.Repeat("long-", 20) + "trunk"), Size: 2, Position: 1, Layers: []readmodel.StackLayer{
		{Position: 2, Number: 123456, Title: termsafe.TextOf("upper"), Section: readmodel.StackSectionMine, State: readmodel.StackOpen},
		{Position: 1, Number: 123455, ChangeID: stk364, Title: termsafe.TextOf("lower"), Section: readmodel.StackSectionMine, State: readmodel.StackOpen,
			Here: true, Stale: review.StaleTrunkMoved},
	}}
	r := readmodel.DashRow{Kind: readmodel.DashChange, Section: readmodel.DashMine, Number: 123455, Head: termsafe.TextOf("feat/lower"), Stack: st}
	for _, w := range []int{70, 40} {
		plain, warned := c.stackMeta(r, "tasknote", "you", "9 分前", "", w)
		if warned != "⚠ 土台が進んだ" {
			t.Errorf("w %d: the mark = %q", w, warned)
		}
		if got := cellWidth(plain) + 3 + cellWidth(warned); got > w || !strings.HasPrefix(plain, "1/2 · tasknote") {
			t.Errorf("w %d: %q and the mark take %d cells", w, plain, got)
		}
	}
	st.Next = readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 1}
	s := strings.Join(c.stackLines(r, 70), "\n")
	t.Logf("\n%s", s)
	for _, want := range []string{"#123456 upper", "#123455 lower", "まだ取り込んでいない", "土台が進んだ ・ b で積み直す"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
}

// 80 cells (design-tui.md 10 章): the lines stay, the second line drops the author and
// the branch, and what is to be stacked again is kept in sight.
func TestDashStackNarrow(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 80, 24, false, true)
	rpress(c, "2", "j")
	s := crossScreen(c)
	t.Logf("\n%s", s)
	wantRows(t, stackList(t, c),
		"  ┌ #368   一覧に期限の列を出す   …1",
		"  │   3/3 · tasknote · 20 分前",
		"▌ ├ #366   期限のないタスクを最後に並べる   ●2 !2  ◆3",
		"▌ │   2/3 · tasknote · 4 分前 · ⚠ 下が変わった",
		"  └ #364   タスクに期限を足す",
		"           1/3 · tasknote · 9 分前 · → main",
		"    #88   ログインの失敗を数える",
		"           api-gw · you · 5 分前 · feat/limiter", // (a row in no stack is as it was)
	)
	for i, line := range strings.Split(s, "\n") {
		if cellWidth(line) > 80 {
			t.Errorf("line %d is %d wide", i, cellWidth(line))
		}
	}
	// Narrower still: the same; the mark stays.
	c60 := stackModel(t, 60, 24, false, true)
	rpress(c60, "2")
	t.Logf("\n%s", crossScreen(c60))
	wantRows(t, stackList(t, c60),
		"  │   2/3 · tasknote · 4 分前 · ⚠ 下が変わった",
		"  └ #364   タスクに期限を足す",
		"           1/3 · tasknote · 9 分前 · → main",
	)
	// The preview says what to do about it: seen from the layer above, and from the layer.
	c = stackModel(t, 120, 30, false, true)
	rpress(c, "2")
	if s := crossScreen(c); !strings.Contains(s, "次     下の #366 に積み直しが要る") || !strings.Contains(s, "変更の依頼 ⚠") {
		t.Errorf("the preview of the layer over one to be stacked again:\n%s", s)
	}
	rpress(c, "j")
	if s := crossScreen(c); !strings.Contains(s, "次     下の #364 が変わった ・ b で積み直") {
		t.Errorf("the preview of a layer to be stacked again:\n%s", s)
	}
}

// With no colour the two joints are told by their shape, in both sets of glyphs, in both
// languages, on rows of 2 lines and of one, and no line is wider than the screen.
func TestDashStackShapes(t *testing.T) {
	defer useASCIIGlyphs(false)
	marksOf := func(c *CrossModel) string {
		var b strings.Builder
		lines := []string{gl().Square.TopLeft, gl().Tee, gl().Square.BottomLeft, gl().Sep, gl().Loose}
		for _, l := range stackList(t, c) {
			// (after the cursor's 2 cells)
			if r := []rune(l); len(r) > 3 && (r[0] == ' ' || string(r[0]) == gl().Bar) && r[1] == ' ' && r[3] == ' ' &&
				slices.Contains(lines, string(r[2])) {
				b.WriteRune(r[2])
			}
		}
		return b.String()
	}
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, h := range []int{30, 16} { // rows of 2 lines, and of one
				for _, w := range []int{120, 80} {
					solid, dotted := stackModel(t, w, h, false, false), stackModel(t, w, h, true, false)
					for _, c := range []*CrossModel{solid, dotted} {
						c.lang = l
						rpress(c, "2")
						for i, line := range strings.Split(crossScreen(c), "\n") {
							if cellWidth(line) > w {
								t.Errorf("w=%d h=%d %v ascii=%v: line %d is %d wide", w, h, l, ascii, i, cellWidth(line))
							}
						}
					}
					if l == i18n.Ja && w == 120 {
						t.Logf("ascii=%v h=%d\n%s\n%s", ascii, h, crossScreen(solid), crossScreen(dotted))
					}
					a, b := marksOf(solid), marksOf(dotted)
					if a == b || a == "" || b == "" {
						t.Errorf("w=%d h=%d %v ascii=%v: the joints look alike: %q and %q\n%s\n%s", w, h, l, ascii, a, b,
							crossScreen(solid), crossScreen(dotted))
					}
					if !strings.Contains(b, gl().Loose) || strings.Contains(a, gl().Loose) {
						t.Errorf("w=%d h=%d ascii=%v: dotted %q, solid %q", w, h, ascii, b, a)
					}
				}
			}
		}
	}
}

// A condition that leaves some of a stack's layers: they stay together, each says where it
// is in the whole stack, and a layer alone has no line.
func TestDashStackFiltered(t *testing.T) {
	t.Parallel()
	c := stackModel(t, 120, 30, false, false)
	rpress(c, "2", "p", "/")
	c.dash.input = ""
	typeDash(c, "に期限")
	rpress(c, "enter")
	t.Logf("\n%s", crossScreen(c))
	wantRows(t, stackList(t, c),
		"▌ ┌ #368   一覧に期限の列を出す   …1",
		"▌ │   3/3 · tasknote · you · 20 分前 · feat/due-list",
		"  └ #364   タスクに期限を足す",
		"           1/3 · tasknote · you · 9 分前 · feat/due-type → main",
	)
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, "最後に")
	rpress(c, "enter")
	s := crossScreen(c)
	t.Logf("\n%s", s)
	wantRows(t, stackList(t, c),
		"▌ #366   期限のないタスクを最後に並べる   ●2 !2  ◆3",
		"▌   2/3 · tasknote · you · 4 分前 · feat/due-sort",
	)
	if strings.Contains(s, "点線") || !strings.Contains(s, "2 自分の PR 1") {
		t.Errorf("one layer left:\n%s", s)
	}
	// Section 3: the faint rows the condition passes stay with the layer left; alone they
	// are not shown.
	c = stackLocalModel(t, 120, 30)
	rpress(c, "3", "/")
	c.dash.input = ""
	typeDash(c, "due-")
	rpress(c, "enter")
	if got := dashOrder(c); !slices.Equal(got, []string{"change:0:期限切れを赤で出す", "stack_ref:368:一覧に期限の列を出す",
		"stack_ref:366:期限のないタスクを最後に並べる", "stack_ref:364:タスクに期限を足す"}) {
		t.Errorf("due-: %v", got)
	}
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, "due-list")
	rpress(c, "enter")
	if got := dashOrder(c); len(got) != 0 {
		t.Errorf("faint rows alone are shown: %v", got)
	}
}

// What GitHub gave (a title, a branch) is drawn safe and cut to the row.
func TestDashStackEscapes(t *testing.T) {
	t.Parallel()
	c := stackLocalModel(t, 120, 30)
	cr := c.repos["tasknote"]
	for i := range cr.StackEntries {
		if cr.StackEntries[i].Node.Number == 368 {
			cr.StackEntries[i].Title = "evil\x1b]0;pwn\x07" + strings.Repeat("長", 400)
		}
		if cr.StackEntries[i].Node.Number == 364 {
			cr.StackEntries[i].Node.Base = "main\x1b[2J"
		}
	}
	for _, sec := range []string{"2", "3"} {
		rpress(c, sec, "j")
		raw := c.View().Content
		if strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "\x1b[2J") {
			t.Errorf("section %s: an escape reached the screen", sec)
		}
		for i, line := range strings.Split(crossScreen(c), "\n") {
			if cellWidth(line) > 120 {
				t.Errorf("section %s: line %d is %d wide", sec, i, cellWidth(line))
			}
		}
	}
}
