package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The reviews' marks on the dashboard (openspec/changes/archive/2026-12-23-approval-marks design.md 1〜4 章).

const (
	mark42 = "chg_mark4200000000000000000042"
	mark90 = "chg_mark9000000000000000000090"
	mark17 = "chg_mark1700000000000000000017"
	mark8  = "chg_mark0800000000000000000008"
	mark5  = "chg_mark0500000000000000000005"
	markMe = "chg_markme00000000000000000001"
)

// marksRepos are the repositories of design-screens.md: an approval, a request of changes
// with drafts to accept, an old comment, drafts of the user's with no proposal, one only
// imported (#5), and one of the user's own changes.
func marksRepos() map[string]readmodel.CrossRepo {
	th := func(n int, id, title string, ago time.Duration) readmodel.TheirsRow {
		return readmodel.TheirsRow{Number: n, ChangeID: id, Title: termsafe.TextOf(title), Turn: "user", Updated: reposNow.Add(-ago)}
	}
	mk := func(ev string, waiting, ready int, agent bool) readmodel.ReviewMark {
		return readmodel.ReviewMark{Event: ev, Waiting: waiting, Accepted: ready, Agent: agent, Mark: readmodel.MarkUser, Listed: true}
	}
	own := xrow("tasknote", markMe, "user")
	own.Title, own.Mark, own.Updated = "並び順を覚える", readmodel.MarkUser, reposNow.Add(-9*time.Hour)
	note := okRepo("tasknote", own)
	note.TheirsOpen = []readmodel.TheirsRow{th(42, mark42, "絞り込みで大文字と小文字を区別しない", time.Hour),
		th(17, mark17, "README の手順を直す", 5*time.Hour), th(5, mark5, "読むだけ", 8*time.Hour)}
	old, ok42 := mk(review.EventComment, 1, 0, true), mk(review.EventApprove, 0, 2, false)
	old.Old, ok42.Head = true, "filter-ignore-case"
	old.ProposedAt, old.DraftsAt = reposNow.Add(-3*time.Hour), reposNow.Add(-26*time.Hour)
	note.Reviews = map[string]readmodel.ReviewMark{mark42: ok42, mark17: old, mark5: mk("", 0, 0, false)}
	gw := okRepo("api-gw")
	gw.TheirsOpen = []readmodel.TheirsRow{th(90, mark90, "ログインの失敗を数える", 2*time.Hour)}
	gw.TheirsOpen[0].ThreadStates.Unreplied = 1
	// (#90 and #17 have their times: openspec/changes/archive/2026-12-25-approval-times design.md 4.2.)
	m90 := mk(review.EventRequestChanges, 3, 1, true)
	m90.ProposedAt, m90.DraftsAt = reposNow.Add(-5*time.Minute), reposNow.Add(-2*time.Minute)
	gw.Reviews = map[string]readmodel.ReviewMark{mark90: m90}
	bill := okRepo("billing")
	bill.TheirsOpen = []readmodel.TheirsRow{th(8, mark8, "請求書の日付をそろえる", 6*time.Hour)}
	bill.Reviews = map[string]readmodel.ReviewMark{mark8: mk("", 0, 4, false)}
	return map[string]readmodel.CrossRepo{"tasknote": note, "api-gw": gw, "billing": bill}
}

// marksModel is the dashboard on repos, GitHub's search having #42, #90 and #17 (asked of
// the user) and one not imported (#77).
func marksModel(t *testing.T, w, h int, repos map[string]readmodel.CrossRepo) *CrossModel {
	t.Helper()
	c := startModel(t, reposOpts(), w, h, regOf("tasknote", "api-gw", "billing"), repos)
	pr := func(repo string, n int, title, who string, ago time.Duration) readmodel.OtherPR {
		return readmodel.OtherPR{Key: repo, Repo: repo, Number: n, Title: termsafe.TextOf(title), Author: termsafe.TextOf(who),
			Ask: "direct", UpdatedAt: reposNow.Add(-ago)}
	}
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow.Add(-time.Minute), Viewer: "me", PRs: []readmodel.OtherPR{
		pr("tasknote", 42, "絞り込みで大文字と小文字を区別しない", "octocat", time.Hour), pr("api-gw", 90, "ログインの失敗を数える", "alice", 2*time.Hour),
		pr("tasknote", 17, "README の手順を直す", "bob", 5*time.Hour), pr("billing", 77, "まだ取り込んでいない", "carol", 7*time.Hour)}}})
	return c
}

func shownPRs(c *CrossModel) []int {
	var out []int
	for _, r := range c.dashRows() {
		out = append(out, r.Number)
	}
	return out
}

func wantPRs(t *testing.T, what string, c *CrossModel, want ...int) {
	t.Helper()
	if got := shownPRs(c); len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		t.Errorf("%s: rows %v, want %v (status %q)", what, got, want, c.status)
	}
}

func hasLines(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, x := range want {
		if !strings.Contains(s, x) {
			t.Errorf("no %q:\n%s", x, s)
		}
	}
}

// Section 4 has the reviews with something prepared, two lines each, and not the one only
// imported; its line below says what the marks are; S opens the confirmation there.
func TestDashReviewsSection4(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120, 150} {
		c := marksModel(t, w, 24, marksRepos())
		rpress(c, "4")
		wantPRs(t, "section 4", c, 42, 90, 17, 8, 0)
		s := crossScreen(c)
		hasLines(t, s, "4 承認待ち 5", "5 件 ・ 1 つの PR が 1 行 ・ ", "▌   @octocat の PR ・ 案: 承認 ・ 受け入れ待ち 0 ・ 済み 2",
			"    @alice の PR ・ 案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1", "    @bob の PR ・ 案: コメント ",
			" ・ 受け入れ待ち 1 ・ ", "⚠ 案が古い", "    案なし ・ 受け入れ待ち 0 ・ 済み 4", " api-gw #90  ログインの失敗を数える ", "・ PR はまだ",
			" 案: agent が置いた種類の案。送る種類は、送るものの画面で確かめます", "enter 送るものを開く  ? すべて")
		if strings.Contains(s, "読むだけ") || strings.Contains(s, "●新しい返事") || strings.Contains(s, "頼んだことの結果") {
			t.Errorf("%d: the one only imported, or the threads' legend:\n%s", w, s)
		}
		for _, l := range strings.Split(s, "\n") {
			if cellWidth(l) > w {
				t.Errorf("%d: a line of %d: %q", w, cellWidth(l), l)
			}
		}
		for _, r := range c.dashRows() {
			if r.Kind == readmodel.DashTheirs && (r.Theirs == nil || r.Updated.IsZero()) {
				t.Errorf("row %+v", r)
			}
		}
		if a := c.dashRows()[1].Author; a != "alice" {
			t.Errorf("author %q", a)
		}
	}
}

// The preview of section 4's review has its branch, which / finds too; section 1's rows are
// without it. ctrl+d moves half of the rows that show, as in section 1.
func TestDashReviewsBranchAndPage(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 24, marksRepos())
	if s := crossScreen(c); strings.Contains(s, "filter-ignore-case") {
		t.Errorf("section 1:\n%s", s)
	}
	page := c.dashPage()
	rpress(c, "4")
	hasLines(t, crossScreen(c), "ブランチ filter-ignore-case")
	if got := c.dashPage(); got != page {
		t.Errorf("a page of %d rows, %d in section 1", got, page)
	}
	slash(c, "ignore-case")
	wantPRs(t, "by the branch", c, 42)
}

// The line below stays the threads' when no row has marks; a screen too low draws one line
// a row and the threads' legend; English.
func TestDashReviewsLowAndEnglish(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 13, marksRepos())
	rpress(c, "4")
	if s := crossScreen(c); strings.Contains(s, "受け入れ待ち") || !strings.Contains(s, "#90") || !strings.Contains(s, "●新しい !自分の番") {
		t.Errorf("low:\n%s", s)
	}
	rpress(c, "1")
	if s := crossScreen(c); strings.Contains(s, "案:") {
		t.Errorf("low, section 1:\n%s", s)
	}
	c = marksModel(t, 120, 30, map[string]readmodel.CrossRepo{"tasknote": okRepo("tasknote", marksRepos()["tasknote"].Rows...)})
	rpress(c, "4")
	if s := crossScreen(c); !strings.Contains(s, "並び順を覚える") || !strings.Contains(s, "●新しい !自分の番") {
		t.Errorf("no marks:\n%s", s)
	}
	c = marksModel(t, 120, 30, marksRepos())
	c.lang = i18n.En
	rpress(c, "4")
	hasLines(t, crossScreen(c), "proposed: comment", "1 to accept", "2 ready", "⚠ outdated proposal", "no proposal",
		"proposed: the kind an agent put; check the kind to send on S")
}

// With no room the ready count goes first, then the waiting; the kind and the old mark stay.
func TestDashReviewMarksLineNarrow(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	m := &readmodel.ReviewMark{Event: review.EventComment, Old: true, Waiting: 1}
	for w, want := range map[int]string{
		60: "    案: コメント ・ 受け入れ待ち 1 ・ 済み 0 ・ ⚠ 案が古い",
		50: "    案: コメント ・ 受け入れ待ち 1 ・ ⚠ 案が古い",
		47: "    案: コメント ・ ⚠ 案が古い",
		20: "    案: コメント ・…",
	} {
		got := strings.TrimRight(ansi.Strip(c.reviewMarksLine(m, "", "", "    ", w, reposNow)), " ")
		if got != want || cellWidth(got) > w {
			t.Errorf("%d: %q, want %q", w, got, want)
		}
	}
	// The kinds and the counts have their colors.
	for ev, st := range map[string]lipgloss.Style{review.EventApprove: stAdd, review.EventRequestChanges: stDel, review.EventComment: stHunk} {
		kind := strings.TrimPrefix(readmodel.ProposedText(i18n.Ja, ev), "案: ")
		if s := c.reviewMarksLine(&readmodel.ReviewMark{Event: ev, Waiting: 2}, "", "", "", 80, reposNow); !strings.Contains(s, st.Render(kind)) ||
			!strings.Contains(s, stThread.Render("受け入れ待ち 2")) {
			t.Errorf("%s: %q", ev, s)
		}
	}
	if s := c.reviewMarksLine(&readmodel.ReviewMark{}, "", "", "", 80, reposNow); !strings.Contains(s, stDim.Render("案なし")) || strings.Contains(s, stThread.Render("受け入れ待ち 0")) {
		t.Errorf("none: %q", s)
	}
}

// A sending held or failed is there with nothing prepared, and says so; one whose turn is
// the agent's is not.
func TestDashReviewsStates(t *testing.T) {
	t.Parallel()
	for mark, want := range map[string]string{readmodel.MarkHeld: "⏸ 保留", readmodel.MarkFailed: "✗ 失敗した"} {
		repos := marksRepos()
		repos["billing"].Reviews[mark8] = readmodel.ReviewMark{Mark: mark, Listed: true}
		c := marksModel(t, 150, 30, repos)
		rpress(c, "4")
		hasLines(t, crossScreen(c), " billing #8  請求書の日付をそろえる ", "    "+want+" ・ 案なし ・ ")
	}
	repos := marksRepos()
	m := repos["billing"].Reviews[mark8]
	m.Listed, m.Mark = false, readmodel.MarkAgent
	repos["billing"].Reviews[mark8] = m
	c := marksModel(t, 150, 30, repos)
	rpress(c, "4")
	wantPRs(t, "the agent's turn", c, 42, 90, 17, 0)
}

// Section 1's second line begins with the kind proposed and the old mark, and is as before
// with no proposal.
func TestDashReviewsSection1(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	hasLines(t, crossScreen(c), "案: 承認 · tasknote · octocat · 1 時間前", "案: 変更の依頼 · api-gw · alice · 2 時間前",
		"案: コメント · ⚠ 案が古い · tasknote · bob · 5 時間前", "  billing · 6 時間前", "  billing · carol · 7 時間前")
	if s := crossScreen(c); strings.Contains(s, "案なし") || strings.Contains(s, "受け入れ待ち") {
		t.Errorf("counts or 案なし in section 1:\n%s", s)
	}
}

// proposal: and is:reviewed narrow sections 1 and 4; F takes them off; f keeps them.
func TestDashReviewsFilter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sec, in string
		want    []int
	}{
		{"4", "proposal:approve", []int{42}},
		{"4", "proposal:COMMENT", []int{17}},
		{"4", "proposal:changes,approve", []int{42, 90}},
		{"4", "proposal:changes proposal:approve", []int{42, 90}},
		{"4", "proposal:none", []int{8}},
		{"4", "is:reviewed", []int{42, 90, 17}},
		{"4", "is:reviewed proposal:none", nil},
		{"4", "author:alice proposal:changes", []int{90}},
		{"1", "is:reviewed", []int{42, 90, 17}},
		{"1", "is:reviewed is:unreplied", []int{90}},
		{"1", "proposal:none", []int{8, 5}},
		{"1", "proposal:approve,none repo:tasknote", []int{42, 5}},
	} {
		c := marksModel(t, 120, 30, marksRepos())
		rpress(c, tc.sec)
		n := len(c.dashRows())
		slash(c, tc.in)
		wantPRs(t, tc.sec+" "+tc.in, c, tc.want...)
		rpress(c, "f", "enter")
		wantPRs(t, tc.sec+" "+tc.in+" after f", c, tc.want...)
		rpress(c, "F")
		if len(c.dashRows()) != n {
			t.Errorf("%s: F left %v", tc.in, shownPRs(c))
		}
	}
	c := marksModel(t, 120, 30, marksRepos())
	slash(c, "proposal:Changes,approve is:reviewed")
	hasLines(t, crossScreen(c), "絞り込み is:reviewed proposal:changes,approve  2/6 件")

	// An agent's draft with no kind: is:reviewed proposal:none.
	repos := marksRepos()
	repos["billing"].Reviews[mark8] = readmodel.ReviewMark{Accepted: 1, Agent: true, Mark: readmodel.MarkUser, Listed: true}
	c = marksModel(t, 120, 30, repos)
	slash(c, "is:reviewed proposal:none")
	wantPRs(t, "drafts only", c, 8)
}

// The requests' rows and one's own are not reviews.
func TestDashReviewsFilterHidesRequests(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	slash(c, "proposal:none")
	wantPRs(t, "proposal:none", c)
}

// Elsewhere, and with a value not known, the words are refused and the filter stays.
func TestDashReviewsFilterRefused(t *testing.T) {
	t.Parallel()
	const only, bad = "1 レビュー待ちと 4 承認待ちで使えます", "approve・comment・changes・none"
	for _, tc := range []struct{ sec, in, why string }{
		{"2", "proposal:approve", only}, {"3", "proposal:none", only}, {"2", "is:reviewed", only}, {"3", "is:Reviewed", only},
		{"1", "proposal:approved", bad}, {"4", "proposal:", bad}, {"4", "proposal:approve,", bad}, {"1", "is:review", "下線の語は分かりません"},
	} {
		c := marksModel(t, 120, 30, marksRepos())
		rpress(c, tc.sec)
		slash(c, tc.in)
		if !c.dash.typing || len(c.dash.bad) != 1 || !strings.Contains(c.status, tc.why) || !c.dash.filters[c.dash.sec].empty() {
			t.Errorf("%s %q: typing %v bad %v status %q", tc.sec, tc.in, c.dash.typing, c.dash.bad, c.status)
		}
	}
}

// groupMarksModel is marksModel with a group of the reviews of #90 (waiting), #17 (changed)
// and #5 (waiting, nothing prepared), and #42 excluded from it.
func groupMarksModel(t *testing.T, w int) *CrossModel {
	t.Helper()
	repos := marksRepos()
	cr := repos["tasknote"]
	var items []readmodel.GroupItemIn
	states := []review.GroupItemState{review.GroupWaiting, review.GroupChanged, review.GroupExcluded}
	for i, id := range []string{mark5, mark17, mark42} {
		items = append(items, readmodel.GroupItemIn{N: i + 1, ChangeID: id, Kind: readmodel.ScreenReview, State: states[i]})
	}
	g, ok := readmodel.ListedGroupOf(readmodel.ApprovalGroupIn{ID: togetherID, CreatedBy: "agent:cli", CreatedAt: reposNow, States: states}, items)
	if !ok {
		t.Fatal("not listed")
	}
	cr.Groups = []readmodel.ListedGroup{g}
	repos["tasknote"] = cr
	c := marksModel(t, w, 40, repos)
	rpress(c, "4")
	return c
}

// A review asked for together with others is one row as the rest, and is there with nothing
// prepared; the row says how many pull requests go with it.
func TestDashReviewsAskedTogether(t *testing.T) {
	t.Parallel()
	c := groupMarksModel(t, 120)
	wantPRs(t, "rows", c, 42, 90, 17, 8, 5, 0)
	hasLines(t, crossScreen(c), "まとめて 2 つの PR")
	for _, r := range c.dashRows() {
		if want := map[int]int{17: 2, 5: 2}[r.Number]; r.Together != want {
			t.Errorf("#%d: %d together, want %d", r.Number, r.Together, want)
		}
	}
	slash(c, "proposal:comment")
	wantPRs(t, "comment", c, 17)
	slash(c, "proposal:approve")
	wantPRs(t, "approve", c, 42)
}

// S and enter on a review's row of section 4, and S on the row of GitHub's search of the
// same pull request in section 1, open its change with what to send.
func TestDashReviewsSend(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sec, key string
		number   int
		change   string
	}{{"4", "S", 17, mark17}, {"4", "enter", 90, mark90}, {"1", "S", 42, mark42}} {
		c := groupMarksModel(t, 120)
		c.opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
			return Options{}, nil, errors.New("stub")
		}
		rpress(c, tc.sec)
		i := slices.IndexFunc(c.dashRows(), func(r readmodel.DashRow) bool { return r.Number == tc.number })
		if i < 0 {
			t.Fatalf("no #%d in %s", tc.number, tc.sec)
		}
		r := c.dashRows()[i]
		if under, _, _ := c.dashSendRow(r, ""); !c.dashCanSend(r) || under.Kind != readmodel.DashTheirs || under.Theirs == nil {
			t.Errorf("%s #%d opens %+v", tc.sec, tc.number, under)
		}
		c.dash.live = false
		c.dash.sel[c.dash.sec] = r.ID()
		cmd := c.dashKey(tc.key)
		if cmd == nil {
			t.Fatalf("%s %s did nothing: %q", tc.sec, tc.key, c.status)
		}
		if msg, ok := enteredOf(cmd()); !ok || msg.req.change != tc.change || c.enterThen == nil || !c.enterHome {
			t.Errorf("%s %s = %#v (then %v, home %v)", tc.sec, tc.key, msg.req, c.enterThen != nil, c.enterHome)
		}
	}
}

// Marks not read, or not all, are said under section 4's line, and on section 1 only while
// it is narrowed by them.
func TestDashReviewsNotes(t *testing.T) {
	t.Parallel()
	repos := marksRepos()
	b, g := repos["billing"], repos["api-gw"]
	b.Reviews, b.ReviewsFailed, g.ReviewsMore = nil, true, true
	repos["billing"], repos["api-gw"] = b, g
	const failed, more = "billing  レビューの承認待ちを読めませんでした", "api-gw  レビューの承認待ちは一部だけ出しています"
	c := marksModel(t, 120, 30, repos)
	if s := crossScreen(c); strings.Contains(s, "レビューの承認待ち") {
		t.Errorf("section 1 not narrowed:\n%s", s)
	}
	slash(c, "is:reviewed")
	hasLines(t, crossScreen(c), failed, more)
	rpress(c, "4")
	hasLines(t, crossScreen(c), failed, more, "#90")
	slash(c, "repo:api-gw")
	if s := crossScreen(c); strings.Contains(s, failed) || !strings.Contains(s, "レビューの承認待ちは一部だけ") {
		t.Errorf("narrowed to api-gw:\n%s", s)
	}
	slash(c, "repo:billing") // no row left: still said
	hasLines(t, crossScreen(c), "レビューの承認待ちを読めませんでした")
}

// A place given from outside opens section 1's row, not section 4's of the same change.
func TestDashReviewsStartInSection1(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	for sec, rows := range c.dashAll() {
		for _, r := range rows {
			if startMatches(r, StartAt{Number: 8}) && sec != readmodel.DashReview {
				t.Errorf("section %d's %s", sec, r.ID())
			}
		}
	}
}
