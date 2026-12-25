package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The times on the second line of section 4's reviews (openspec/changes/archive/2026-12-25-approval-times
// design.md 4.2): how long ago the kind was proposed right after it, how long ago a draft
// was last changed after the counts, as the screen's other times are said.

// timesMark is the review of the design's first row: changes requested 5 minutes before
// reposNow, 3 drafts to accept and 1 ready, the last changed 2 minutes before.
func timesMark() *readmodel.ReviewMark {
	return &readmodel.ReviewMark{Event: review.EventRequestChanges, Waiting: 3, Accepted: 1,
		ProposedAt: reposNow.Add(-5 * time.Minute), DraftsAt: reposNow.Add(-2 * time.Minute)}
}

func TestDashReviewTimesLine(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	line := func(m *readmodel.ReviewMark, now time.Time) string {
		return strings.TrimRight(ansi.Strip(c.reviewMarksLine(m, "    ", 120, now)), " ")
	}
	m := timesMark()
	if got, want := line(m, reposNow), "    案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 2 分前"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	// The times are dim; the kind and the count keep their colors.
	s := c.reviewMarksLine(m, "", 120, reposNow)
	for what, part := range map[string]string{"proposed": stDim.Render(" (5 分前)"), "drafts": stDim.Render("下書き 2 分前"),
		"kind": stDel.Render("変更の依頼"), "waiting": stThread.Render("受け入れ待ち 3")} {
		if !strings.Contains(s, part) {
			t.Errorf("%s: no %q in %q", what, part, s)
		}
	}
	// The clock goes on (no reading of the store between): the words follow it.
	for d, want := range map[time.Duration]string{
		30 * time.Second: "    案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 2 分前",
		time.Hour:        "    案: 変更の依頼 (1 時間前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 1 時間前",
		30 * time.Hour:   "    案: 変更の依頼 (昨日) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 昨日",
		72 * time.Hour:   "    案: 変更の依頼 (3 日前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 3 日前",
	} {
		if got := line(m, reposNow.Add(d)); got != want {
			t.Errorf("after %s: %q, want %q", d, got, want)
		}
	}
	for name, tc := range map[string]struct {
		m    readmodel.ReviewMark
		want string
	}{
		"no proposal": {readmodel.ReviewMark{Accepted: 2, DraftsAt: reposNow.Add(-26 * time.Hour)},
			"    案なし ・ 受け入れ待ち 0 ・ 済み 2 ・ 下書き 昨日"},
		// (ReviewMarkOf leaves the time out with no kind; the line does not trust it to.)
		"no kind, a time": {readmodel.ReviewMark{ProposedAt: reposNow.Add(-time.Minute)}, "    案なし ・ 受け入れ待ち 0 ・ 済み 0"},
		"old, no draft": {readmodel.ReviewMark{Event: review.EventApprove, Old: true, ProposedAt: reposNow.Add(-3 * time.Hour)},
			"    案: 承認 (3 時間前) ・ 受け入れ待ち 0 ・ 済み 0 ・ ⚠ 案が古い"},
		"old, a draft": {readmodel.ReviewMark{Event: review.EventComment, Old: true, Waiting: 1, ProposedAt: reposNow.Add(-3 * time.Hour),
			DraftsAt: reposNow.Add(-10 * time.Second)},
			"    案: コメント (3 時間前) ・ 受け入れ待ち 1 ・ 済み 0 ・ 下書き たった今 ・ ⚠ 案が古い"},
		"no time": {readmodel.ReviewMark{Event: review.EventComment, Waiting: 1}, "    案: コメント ・ 受け入れ待ち 1 ・ 済み 0"},
	} {
		if got := line(&tc.m, reposNow); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	c.lang = i18n.En
	if got, want := line(m, reposNow), "    proposed: request changes (5m ago) · 3 to accept · 1 ready · drafts 2m ago"; got != want {
		t.Errorf("en: %q, want %q", got, want)
	}
}

// With no room the drafts' time goes first, then the proposal's, then the counts as before;
// the kind and the old proposal's mark stay.
func TestDashReviewTimesNarrow(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	m := timesMark()
	m.Old = true
	want := []string{
		"    案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 2 分前 ・ ⚠ 案が古い",
		"    案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 ・ ⚠ 案が古い",
		"    案: 変更の依頼 ・ 受け入れ待ち 3 ・ 済み 1 ・ ⚠ 案が古い",
		"    案: 変更の依頼 ・ 受け入れ待ち 3 ・ ⚠ 案が古い",
		"    案: 変更の依頼 ・ ⚠ 案が古い",
	}
	// Every width from one that holds it all down to the kind and the mark alone: the
	// lines in the order they come, each as wide as it may be and no wider.
	var got []string
	for w := cellWidth(want[0]) + 2; w >= cellWidth(want[len(want)-1]); w-- {
		s := strings.TrimRight(ansi.Strip(c.reviewMarksLine(m, "    ", w, reposNow)), " ")
		if cellWidth(s) > w {
			t.Errorf("%d: %d cells: %q", w, cellWidth(s), s)
		}
		if len(got) == 0 || got[len(got)-1] != s {
			got = append(got, s)
		}
		// The widest that fits is the one shown.
		for _, cand := range want {
			if cellWidth(cand) <= w {
				if s != cand {
					t.Errorf("%d: %q, want %q", w, s, cand)
				}
				break
			}
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the order:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Narrower than that, it is cut.
	if s := ansi.Strip(c.reviewMarksLine(m, "    ", 20, reposNow)); cellWidth(s) > 20 || !strings.HasPrefix(s, "    案: 変更の依頼") {
		t.Errorf("20: %q", s)
	}
}

// The screen of section 4, and the items of a group, have the times; a screen too low for
// the second line has none.
func TestDashReviewTimesScreen(t *testing.T) {
	t.Parallel()
	const (
		full90  = "    案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 ・ 下書き 2 分前 "
		short90 = "    案: 変更の依頼 (5 分前) ・ 受け入れ待ち 3 ・ 済み 1 "
		full17  = "    案: コメント (3 時間前) ・ 受け入れ待ち 1 ・ 済み 0 ・ 下書き 昨日 ・ ⚠ 案が古い "
		short17 = "    案: コメント (3 時間前) ・ 受け入れ待ち 1 ・ 済み 0 ・ ⚠ 案が古い "
	)
	// (At 120 the list is beside the preview, narrower than at 80.)
	for w, want := range map[int][]string{150: {full90, full17}, 120: {short90, short17}, 80: {full90, short17}} {
		c := marksModel(t, w, 24, marksRepos())
		rpress(c, "4")
		s := crossScreen(c)
		hasLines(t, s, append(want, "▌   案: 承認 ・ 受け入れ待ち 0 ・ 済み 2 ", "    案なし ・ 受け入れ待ち 0 ・ 済み 4 ")...)
		if t.Failed() {
			t.Fatalf("%d:\n%s", w, s)
		}
	}
	// Too low for the second line: no time of the marks.
	c := marksModel(t, 120, 13, marksRepos())
	rpress(c, "4")
	if s := crossScreen(c); strings.Contains(s, "5 分前") || strings.Contains(s, "下書き 2 分前") || !strings.Contains(s, "#90") {
		t.Errorf("low:\n%s", s)
	}
	// Section 1's kind has no time.
	c = marksModel(t, 150, 24, marksRepos())
	rpress(c, "1")
	if s := crossScreen(c); !strings.Contains(s, "案: 変更の依頼") || strings.Contains(s, "(5 分前)") || strings.Contains(s, "下書き 2 分前") {
		t.Errorf("section 1:\n%s", s)
	}
	// A group's item, 5 cells in.
	g := groupMarksModel(t, 120)
	body := func(w int) string {
		return ansi.Strip(strings.Join(g.dashApprovalBody(g.dashRows(), -1, w, 40, true, nil, reposNow), "\n"))
	}
	hasLines(t, body(100), "\n     案: コメント (3 時間前) ・ 受け入れ待ち 1 ・ 済み 0 ・ 下書き 昨日 ・ ⚠ 案が古い",
		"\n     案なし ・ 受け入れ待ち 0 ・ 済み 0")
	hasLines(t, body(60), "\n     案: コメント ・ 受け入れ待ち 1 ・ 済み 0 ・ ⚠ 案が古い")
}
