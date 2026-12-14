package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Edges of the reviews' text (openspec/changes/archive/2026-12-08-status-reviews design.md 5・7 章) through
// writeStatus, which writes through termsafe.Writer.

func okReviews(prs ...readmodel.ReviewPR) readmodel.StatusReviews {
	return readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local), External: true, PRs: prs}
}

func statusText(t *testing.T, st readmodel.Status) string {
	t.Helper()
	cmd := StatusCommand(nil)
	var b bytes.Buffer
	cmd.SetOut(&b)
	writeStatus(cmd, st)
	return b.String()
}

// Controls, direction marks and tag characters in another person's text, a reason or a
// note do not reach the terminal.
func TestAttackWriteStatusReviewsHostileText(t *testing.T) {
	evil := "x\x1b]0;pwn\x07\x1b[2J‮⁦\U000E0041\r"
	r := okReviews(readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "r" + evil, Number: 1, Title: termsafe.Text("t" + evil), Author: termsafe.Text("a" + evil), Ask: "direct", Teams: []termsafe.Text{termsafe.Text("o/" + evil)}}})
	r.Notes = []readmodel.RepoNote{{Repo: "n" + evil, Text: termsafe.Text("w" + evil)}}
	r.DirectNote, r.TeamNote = termsafe.Text("d"+evil), termsafe.Text("tn"+evil)
	nr := readmodel.ReviewsNotRead(readmodel.ReviewsFailed, "why"+evil, 0)
	for name, rv := range map[string]readmodel.StatusReviews{"ok": r, "notread": nr} {
		for _, mode := range []string{readmodel.StatusRepo, readmodel.StatusFolder} {
			got := statusText(t, readmodel.Status{Mode: mode, Reviews: &rv})
			for _, c := range got {
				if c == 0x1b || c == 0x07 || c == '\r' || c == 0x202e || c == 0x2066 || (c >= 0xE0000 && c <= 0xE007F) {
					t.Errorf("%s/%s: %U in %q", name, mode, c, got)
					break
				}
			}
		}
	}
}

// Line breaks and tabs in another person's title, login, repository, team, note or the
// reason do not make a line of their own: each PR is one row, and no fake row appears.
func TestAttackWriteReviewsNoFakeLines(t *testing.T) {
	fake := "x\n  #999  偽の PR  @mallory\r\n\t"
	r := okReviews(readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "o/r" + fake, Number: 1, Title: termsafe.Text("t" + fake), Author: termsafe.Text("a" + fake), Ask: "team", Teams: []termsafe.Text{termsafe.Text("o/t" + fake)}}})
	r.Notes = []readmodel.RepoNote{{Repo: "o/n" + fake, Text: termsafe.Text("w" + fake)}}
	nr := readmodel.ReviewsNotRead(readmodel.ReviewsFailed, "why"+fake, 0)
	for name, rv := range map[string]readmodel.StatusReviews{"ok": r, "notread": nr} {
		for _, mode := range []string{readmodel.StatusRepo, readmodel.StatusFolder} {
			got := statusText(t, readmodel.Status{Mode: mode, Reviews: &rv})
			for _, line := range strings.Split(got, "\n") {
				if strings.HasPrefix(strings.TrimLeft(line, " "), "#999") || strings.Contains(line, "\t") {
					t.Errorf("%s/%s: a fake line %q in\n%s", name, mode, line, got)
				}
			}
		}
	}
}

// A PR whose ask is not one of the three is not lost silently into a wrong section; and
// the counts line up: every row is written once.
func TestAttackWriteReviewsEveryRowOnce(t *testing.T) {
	var prs []readmodel.ReviewPR
	for i, ask := range []string{"direct", "team", "none", "none"} {
		prs = append(prs, readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "r", Number: 100 + i, Title: "t", Author: "a", Ask: ask}})
	}
	got := statusText(t, readmodel.Status{Mode: readmodel.StatusRepo, Reviews: new(okReviews(prs...))})
	for i := range prs {
		if c := strings.Count(got, "#10"+string(rune('0'+i))); c != 1 {
			t.Errorf("#%d written %d times:\n%s", 100+i, c, got)
		}
	}
}

// Wide and CJK repository names, and numbers of different widths, keep the columns apart
// (two spaces at least) in the folder.
func TestAttackWriteReviewsColumns(t *testing.T) {
	r := okReviews(
		readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "とても長いリポジトリ", Number: 123456, Title: "A", Author: "a", Ask: "none"}},
		readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "x", Number: 1, Title: "B", Author: "b", Ask: "none"}})
	got := statusText(t, readmodel.Status{Mode: readmodel.StatusFolder, Reviews: &r})
	if !strings.Contains(got, "  とても長いリポジトリ  #123456  A  @a\n") || !strings.Contains(got, "  x           ") {
		t.Errorf("columns:\n%s", got)
	}
}

// wait with a retry of zero or a long wait does not say "0 秒後"; unavailable never
// mentions a retry.
func TestAttackWriteReviewsRetryText(t *testing.T) {
	w := readmodel.ReviewsNotRead(readmodel.ReviewsWait, "読んだばかりです", 0)
	if got := statusText(t, readmodel.Status{Reviews: &w}); strings.Contains(got, "0 秒後") {
		t.Errorf("zero: %q", got)
	}
	u := readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, "x", 5*time.Second)
	if got := statusText(t, readmodel.Status{Reviews: &u}); strings.Contains(got, "秒後") {
		t.Errorf("unavailable: %q", got)
	}
}

// Without reviews (nil) the text is the old one: nothing after the totals.
func TestAttackWriteStatusNoReviewsKey(t *testing.T) {
	got := statusText(t, readmodel.Status{Mode: readmodel.StatusRepo})
	if strings.Contains(got, "レビュー") {
		t.Errorf("got %q", got)
	}
}
