package ghsync

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// The runs of white space are folded before the title is cut to its limit, so that a
// title with many line breaks is not cut short by them; and what is left has none (#52).
func TestAttackTitleFoldBeforeClip(t *testing.T) {
	const gap = "\n\n\r\n\t   \u0085"
	in := "start" + strings.Repeat(gap, 200) + "end" // far over the limit as it is, short folded
	const want = "start end"
	tr, err := theirsOf(github.PRDetail{BaseRefOID: strings.Repeat("a", 40), Title: in}, "me")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Title != want {
		t.Errorf("theirsOf = %+q", tr.Title)
	}
	pr, ok := otherOf("acme/api", github.OtherPull{Number: 1, Title: in})
	if !ok || pr.Title != want {
		t.Errorf("otherOf = %+q %v", pr.Title, ok)
	}
	// Over the limit after folding: cut by characters, valid, on one line.
	long := strings.Repeat("語\n", 400)
	tr, _ = theirsOf(github.PRDetail{BaseRefOID: strings.Repeat("a", 40), Title: long}, "me")
	pr, _ = otherOf("acme/api", github.OtherPull{Number: 1, Title: long})
	for name, s := range map[string]string{"theirs": tr.Title, "other": pr.Title} {
		if n := utf8.RuneCountInString(s); n > review.MaxPRTitle || n < review.MaxPRTitle-1 || !utf8.ValidString(s) || strings.ContainsAny(s, "\n\r\t") {
			t.Errorf("%s = %d runes %+q", name, n, s)
		}
	}
	// A title of only white space is empty; invalid UTF-8 is replaced, not kept.
	tr, _ = theirsOf(github.PRDetail{BaseRefOID: strings.Repeat("a", 40), Title: " \n\t "}, "me")
	if tr.Title != "" {
		t.Errorf("blank title = %+q", tr.Title)
	}
	tr, _ = theirsOf(github.PRDetail{BaseRefOID: strings.Repeat("a", 40), Title: "a\xff\nb"}, "me")
	if tr.Title != "a� b" {
		t.Errorf("invalid title = %+q", tr.Title)
	}
	pr, _ = otherOf("acme/api", github.OtherPull{Number: 1, Title: "a‮\n\nb\x1b[2J"})
	if strings.ContainsAny(pr.Title, "\n\x1b") || pr.Title != "a b[2J" {
		t.Errorf("other = %+q", pr.Title)
	}
}
