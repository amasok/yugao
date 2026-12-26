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

// Every width and odd times of the second line of section 4's reviews
// (openspec/changes/archive/2026-12-25-approval-times design.md 4.2), in both languages.
func TestDashReviewTimesEveryWidth(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 30, marksRepos())
	far := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	past := time.Date(1, 1, 2, 0, 0, 0, 0, time.UTC)
	marks := map[string]readmodel.ReviewMark{
		"full": {Event: review.EventRequestChanges, Old: true, Waiting: 1000000, Accepted: 1000000,
			ProposedAt: reposNow.Add(-72 * time.Hour), DraftsAt: reposNow.Add(-90 * time.Minute)},
		"ahead":       {Event: review.EventApprove, Waiting: 1, ProposedAt: far, DraftsAt: reposNow.Add(time.Second)},
		"long ago":    {Event: review.EventComment, Accepted: 1, ProposedAt: past, DraftsAt: past},
		"no proposal": {Waiting: 1, ProposedAt: far, DraftsAt: far},
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		c.lang = l
		for name, m := range marks {
			for w := 1; w <= 150; w++ {
				s := c.reviewMarksLine(&m, "", "", "     ", w, reposNow)
				// (A wide glyph cut at the edge can leave a cell unused.)
				if got := cellWidth(s); got > w || strings.Contains(s, "\n") {
					t.Fatalf("%s %v %d: %d cells: %q", name, l, w, got, ansi.Strip(s))
				}
				p := ansi.Strip(s)
				// The old proposal's mark stays where the kind and it alone fit.
				if name == "full" && w >= 70 && !strings.Contains(p, readmodel.TextProposalOld.In(l)) {
					t.Fatalf("%v %d: no mark of an old proposal: %q", l, w, p)
				}
			}
		}
		// A time ahead of the screen's clock (another machine's) reads as just now, not
		// as a negative time; no proposal takes none.
		m := marks["ahead"]
		if p := ansi.Strip(c.reviewMarksLine(&m, "", "", "", 150, reposNow)); strings.Contains(p, "-") ||
			strings.Count(p, tAgoNow.In(l)) != 2 {
			t.Errorf("%v ahead: %q", l, p)
		}
		m = marks["no proposal"]
		if p := ansi.Strip(c.reviewMarksLine(&m, "", "", "", 150, reposNow)); strings.Contains(p, "(") {
			t.Errorf("%v no proposal: %q", l, p)
		}
	}
}

// The whole screen, in English too, is no wider than the terminal at any width.
func TestDashReviewTimesScreenWidths(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for w := 40; w <= 160; w += 7 {
			c := marksModel(t, w, 24, marksRepos())
			c.lang = l
			rpress(c, "4")
			for _, line := range strings.Split(crossScreen(c), "\n") {
				if got := cellWidth(line); got > w {
					t.Fatalf("%v %d: %d cells: %q", l, w, got, line)
				}
			}
		}
	}
}
