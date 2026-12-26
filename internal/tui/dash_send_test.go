package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Section 4 is a row a pull request with how much it has to send, and every row of a change
// opens the one screen that sends it (openspec/changes/archive/2026-12-26-send-all design-entry.md 3 章).

const (
	sendsMine  = "chg_sends000000000000000000042"
	sendsNoPR  = "chg_sends000000000000000000000"
	sendsHeld  = "chg_sends000000000000000000008"
	sendsMerge = "chg_sends000000000000000000009"
)

func counts(rows, unseen int, kinds ...readmodel.SendKindCount) readmodel.SendCounts {
	return readmodel.SendCounts{SendCount: readmodel.SendCount{Rows: rows, Unseen: unseen}, Kinds: kinds}
}

// sendsRepos are the design's example: one's own with seven to send, another person's, one
// with no pull request, one with one held back, and one there is only to merge.
func sendsRepos() map[string]readmodel.CrossRepo {
	row := func(repo, id string, n int, title string, ago time.Duration) readmodel.CrossRow {
		r := xrow(repo, id, "user")
		r.State, r.PRNumber, r.Mark, r.Title, r.Updated = "published", n, readmodel.MarkUser, termsafe.TextOf(title), reposNow.Add(-ago)
		return r
	}
	noPR := row("api", sendsNoPR, 0, "検索を速くする", 3*time.Hour)
	noPR.State = "open"
	api := okRepo("api", row("api", sendsMine, 42, "アップロードを 503 でやり直す", time.Hour), noPR)
	api.ToSend = map[string]readmodel.SendCounts{
		sendsMine: counts(7, 2, readmodel.SendKindCount{Kind: readmodel.SendRowPush, N: 1}, readmodel.SendKindCount{Kind: readmodel.SendRowEdit, N: 1, Unseen: 1},
			readmodel.SendKindCount{Kind: readmodel.SendRowReply, N: 4, Unseen: 1}, readmodel.SendKindCount{Kind: readmodel.SendRowResolve, N: 1}),
		sendsNoPR: counts(4, 2)}
	web := okRepo("web")
	web.TheirsOpen = []readmodel.TheirsRow{{Number: 17, ChangeID: mark17, Title: "画面の色をそろえる", Turn: "user", Updated: reposNow.Add(-2 * time.Hour)}}
	web.Reviews = map[string]readmodel.ReviewMark{mark17: {Event: review.EventRequestChanges, Mark: readmodel.MarkUser, Listed: true}}
	web.ToSend = map[string]readmodel.SendCounts{mark17: counts(6, 1)}
	bill := okRepo("billing", row("billing", sendsHeld, 8, "請求書の日付をそろえる", 4*time.Hour), row("billing", sendsMerge, 9, "消費税の丸めを直す", 5*time.Hour))
	held, merge := counts(2, 0), counts(0, 0)
	held.Held, merge.Merge = 1, true
	bill.ToSend = map[string]readmodel.SendCounts{sendsHeld: held, sendsMerge: merge}
	return map[string]readmodel.CrossRepo{"api": api, "web": web, "billing": bill}
}

func sendsModel(t *testing.T, w, h int) *CrossModel {
	t.Helper()
	c := startModel(t, reposOpts(), w, h, regOf("api", "web", "billing"), sendsRepos())
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Repo: "web", Key: "web", Number: 17, Title: "画面の色をそろえる", Author: "mona", UpdatedAt: reposNow.Add(-2 * time.Hour)}}}})
	rpress(c, "4")
	return c
}

func TestDashSendRows(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120} {
		c := sendsModel(t, w, 30)
		s := crossScreen(c)
		hasLines(t, s, "4 承認待ち 5", "5 件 ・ 1 つの PR が 1 行 ・ ",
			"api #42  アップロードを 503 でやり直す", "▌   送るもの 7 ・ 見ていない 2 ",
			"web #17  画面の色をそろえる", "    送るもの 6 ・ 見ていない 1 ・ @mona の PR ・ 案: 変更の依頼",
			"api  検索を速くする", "    送るもの 4 ・ 見ていない 2 ・ PR はまだ",
			"billing #8  請求書の日付をそろえる", "    送るもの 2 ・ 全部見た ・ ⏸ 保留 1",
			"merge できる PR: billing #9", "enter → M", "enter 送るものを開く  ? すべて")
		if strings.Contains(s, "agent に頼んだことの結果") {
			t.Errorf("%d: nothing was asked for:\n%s", w, s)
		}
		// What there is only to merge comes last, on one line.
		rows := c.dashRows()
		if last := rows[len(rows)-1]; last.ChangeID != sendsMerge || len(c.dashApprovalLines(last, w, reposNow, true)) != 1 {
			t.Errorf("%d: the last is #%d", w, last.Number)
		}
	}
	// Low: a line a row, how much at its right.
	c := sendsModel(t, 80, 13)
	hasLines(t, crossScreen(c), "送るもの 7 ・ 見ていない 2")
	for _, r := range c.dashRows() {
		if n := len(c.dashApprovalLines(r, 80, reposNow, false)); n != 1 {
			t.Errorf("low: #%d takes %d lines", r.Number, n)
		}
	}
	// The preview says how much of what.
	c = sendsModel(t, 140, 30)
	c.dash.sel[c.dash.sec] = approvalID(t, c, sendsMine)
	crossScreen(c)
	r := c.dashRows()[slices.IndexFunc(c.dashRows(), func(r readmodel.DashRow) bool { return r.ChangeID == sendsMine })]
	hasLines(t, ansi.Strip(strings.Join(c.dashSendsPreview(r, 50), "\n")), "push", "題と本文  1  見ていない", "返信      4  見ていない 1", "解決      1")
}

// That others were asked for together with it is said of every row: of one only to merge, and
// on a low screen, where the numbers give way to it.
func TestDashSendTogetherMark(t *testing.T) {
	t.Parallel()
	c := sendsModel(t, 120, 30)
	for _, r := range c.dashRows() {
		r.Together = 2
		for _, tall := range []bool{true, false} {
			for _, w := range []int{40, 60, 80, 120} {
				s := ansi.Strip(strings.Join(c.dashApprovalLines(r, w, reposNow, tall), "\n"))
				if !strings.Contains(s, "まとめて 2") {
					t.Errorf("#%d at %d, tall %v: no mark:\n%s", r.Number, w, tall, s)
				}
			}
		}
		if s := ansi.Strip(strings.Join(c.dashSendsPreview(r, 50), "\n")); !strings.Contains(s, "まとめて 2 つの PR") {
			t.Errorf("#%d: the preview has no mark:\n%s", r.Number, s)
		}
	}
}

// No line of section 4 is wider than the terminal, in both languages.
func TestDashSendWidths(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{40, 60, 80, 120} {
			for _, h := range []int{13, 30} {
				c := sendsModel(t, w, h)
				c.lang = l
				for i, line := range strings.Split(crossScreen(c), "\n") {
					if n := cellWidth(line); n > w {
						t.Errorf("%v %dx%d: line %d is %d wide: %q", l, w, h, i, n, line)
					}
				}
			}
		}
	}
}

// S on a change's row of any section, and enter on section 4's, open what it has to send;
// esc comes back to the very row of the section.
func TestDashSendFromEverySection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sec readmodel.DashSection
		key string
	}{{readmodel.DashMine, "S"}, {readmodel.DashApprovals, "S"}, {readmodel.DashApprovals, "enter"}} {
		c, _ := moveModel(t)
		c.dashTo(tc.sec)
		i := slices.IndexFunc(c.dashRows(), func(r readmodel.DashRow) bool { return r.ChangeID == readChange })
		if i < 0 {
			t.Fatalf("%v: no row: %v", tc.sec, dashOrder(c))
		}
		id := c.dashRows()[i].ID()
		c.dash.sel[tc.sec] = id
		pressCross(c, tc.key)
		if c.inner == nil || !onTop[*sendView](c.inner) {
			t.Fatalf("%v %s opened nothing:\n%s", tc.sec, tc.key, crossScreen(c))
		}
		pressCross(c, "esc")
		if c.inner != nil || c.page != pageDash || c.dash.sec != tc.sec || dashCurID(c) != id {
			t.Errorf("%v %s: esc is on section %v's %q (inside %v)", tc.sec, tc.key, c.dash.sec, dashCurID(c), c.inner != nil)
		}
	}
}

// S on a pull request not imported says how to have it; on one merged or closed nothing.
func TestDashSendNothingThere(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	i := slices.IndexFunc(c.dashRows(), func(r readmodel.DashRow) bool { return r.Number == 77 })
	c.dash.sel[c.dash.sec] = c.dashRows()[i].ID()
	if cmd := c.dashKey("S"); cmd != nil || c.status != tDashSendNotIn.In(i18n.Ja) || c.inner != nil {
		t.Errorf("not imported: %q", c.status)
	}
	r := c.dashRows()[i]
	r.Kind, r.ChangeID, r.Closed = readmodel.DashChange, sendsMine, true
	c.status = ""
	if cmd := c.dashSend(r); cmd != nil || c.status != "" || c.dashCanSend(r) {
		t.Errorf("closed: %q", c.status)
	}
}
