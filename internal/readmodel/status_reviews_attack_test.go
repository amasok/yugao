package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/termsafe"
)

// The rows of the status's reviews (ReviewsOf) attacked, moved from wire (#137): what
// GitHub and the store (writable from a sandbox) give is cleaned and bounded.

// hostileText is whether s has what a terminal may not be given.
func hostileText(s string) bool {
	for _, r := range s {
		switch {
		case unicode.IsControl(r), r >= 0xE0000 && r <= 0xE007F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0x200E, r == 0x200F:
			return true
		}
	}
	return false
}

// A hostile reviewing change and answered count (the store is writable from a sandbox).
func TestAttackStatusReviewsHostileReviewingChange(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("c", 500)
	repos := []CrossRepo{{Name: "repo",
		Theirs:         map[int]string{7: "\x1b[31mid‮" + long, 8: "", 9: "ok"},
		TheirsAwaiting: map[int]int{7: 1 << 40, 9: -5}}}
	o := Others{ReadAt: time.Now(), PRs: []OtherPR{
		{Repo: "repo", Number: 7, Title: termsafe.Text("\x1b[31ma" + strings.Repeat("t", 1000)), Author: termsafe.Text("x‮" + long), Ask: "direct"},
		{Repo: "repo", Number: 8, Title: "b", Author: "y", Ask: "weird"},
		{Repo: "repo", Number: 9, Title: "c", Author: "z", Ask: "none"}}}
	r := ReviewsOf(o, repos)
	b, _ := json.Marshal(r)
	if hostileText(string(b)) {
		t.Errorf("hostile text in %s", b)
	}
	if got := r.PRs[0]; len([]rune(got.ReviewingChange)) > 64 || got.Answered != MaxReviewAnswered {
		t.Errorf("row 0 = %+v", got)
	}
	if len([]rune(r.PRs[0].Title)) > 256 || len([]rune(r.PRs[0].Author)) > 64 {
		t.Errorf("row 0 not clipped: %d, %d", len([]rune(r.PRs[0].Title)), len([]rune(r.PRs[0].Author)))
	}
	if r.PRs[1].ReviewingChange != "" || r.PRs[1].Ask != "none" {
		t.Errorf("row 1 = %+v", r.PRs[1])
	}
	if r.PRs[2].Answered != 0 {
		t.Errorf("row 2 = %+v", r.PRs[2])
	}
}

// 600 pull requests of 4-byte letters: 200 rows and More, in 192 KiB.
func TestAttackStatusReviewsManyAndBigRows(t *testing.T) {
	t.Parallel()
	big := strings.Repeat("𠮷", 1000)
	var prs []OtherPR
	for i := 0; i < 600; i++ {
		var teams []termsafe.Text
		for j := 0; j < 50; j++ {
			teams = append(teams, termsafe.Text(big))
		}
		prs = append(prs, OtherPR{Repo: "repo", Number: i + 1, Title: termsafe.Text(big), Author: termsafe.Text(big), Ask: "team", Teams: teams})
	}
	r := ReviewsOf(Others{ReadAt: time.Now(), PRs: prs}, nil)
	b, _ := json.Marshal(r)
	if len(b) > MaxReviewsJSON {
		t.Errorf("%d bytes", len(b))
	}
	if len(r.PRs) > MaxReviewPRs || len(r.PRs)+r.More != 600 {
		t.Errorf("rows %d more %d", len(r.PRs), r.More)
	}
	var plain []OtherPR
	for i := 0; i < 600; i++ {
		plain = append(plain, OtherPR{Repo: "repo", Number: i + 1, Title: "t", Author: "a", Ask: "none"})
	}
	r = ReviewsOf(Others{PRs: plain}, nil)
	if len(r.PRs) != 200 || r.More != 400 || r.Counts.None != 200 {
		t.Errorf("rows %d more %d counts %+v", len(r.PRs), r.More, r.Counts)
	}
}
