package cli

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// oneLine: each of "\n", "\r", "\t" and "\r\n" becomes one space; nothing else changes.
func TestAttackOneLine(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"plain 日本語", "plain 日本語"},
		{"a\nb", "a b"},
		{"a\rb", "a b"},
		{"a\tb", "a b"},
		{"a\r\nb", "a b"},
		{"a\n\rb", "a  b"},
		{"a\n\nb", "a  b"},
		{"\n", " "},
		{"\r\n\r\n", "  "},
		{"a b", "a b"}, // termsafe's job, not oneLine's
	} {
		if got := oneLine(c.in); got != c.want {
			t.Errorf("oneLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// Each PR is exactly one line in both modes, however its fields are broken up, and the
// rows keep their count: the section lines, one per PR, "なし" for an empty section.
func TestAttackWriteReviewsRowsAreSingleLines(t *testing.T) {
	var prs []readmodel.ReviewPR
	for i, ask := range []string{"direct", "team", "none"} {
		for _, sep := range []string{"\n", "\r", "\t", "\r\n", "\n\n\n"} {
			prs = append(prs, readmodel.ReviewPR{OtherPR: readmodel.OtherPR{
				Repo: "o" + sep + "r", Number: i + 1, Title: termsafe.Text("t" + sep + "t"), Author: termsafe.Text("a" + sep + "a"),
				Ask: ask, Teams: []termsafe.Text{termsafe.Text("x" + sep + "y")},
			}})
		}
	}
	r := okReviews(prs...)
	r.Notes = []readmodel.RepoNote{{Repo: "q\nr", Text: "s\r\nt\tu"}}
	for _, mode := range []string{readmodel.StatusRepo, readmodel.StatusFolder} {
		got := statusText(t, readmodel.Status{Mode: mode, Reviews: &r})
		rows := 0
		for _, line := range strings.Split(got, "\n") {
			if strings.Contains(line, "@a") {
				rows++
			}
		}
		if rows != len(prs) {
			t.Errorf("%s: %d rows with a login, want %d\n%s", mode, rows, len(prs), got)
		}
		if strings.ContainsAny(got, "\r\t") {
			t.Errorf("%s: a CR or tab in\n%q", mode, got)
		}
	}
}

// The titles' column is as wide as the widest title of one line, and a title with a line
// break does not widen it by the text after the break.
func TestAttackWriteReviewsPadsByOneLineTitle(t *testing.T) {
	r := okReviews(
		readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "o/r", Number: 1, Title: "ab", Author: "u1", Ask: "direct"}},
		readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "o/r", Number: 2, Title: "abcd\nefgh", Author: "u2", Ask: "direct"}},
	)
	got := statusText(t, readmodel.Status{Mode: readmodel.StatusRepo, Reviews: &r})
	var l1, l2 string
	for _, line := range strings.Split(got, "\n") {
		switch {
		case strings.Contains(line, "@u1"):
			l1 = line
		case strings.Contains(line, "@u2"):
			l2 = line
		}
	}
	if l1 == "" || l2 == "" {
		t.Fatalf("rows missing in\n%s", got)
	}
	if strings.Index(l1, "@u1") != strings.Index(l2, "@u2") {
		t.Errorf("the logins do not line up:\n%s\n%s", l1, l2)
	}
}
