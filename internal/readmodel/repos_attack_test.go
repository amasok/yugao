package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Everything GitHub-sourced in an owner reading is terminal-safe in the JSON, whatever the
// reading holds.
func TestAttackOwnerReposHostileTexts(t *testing.T) {
	evil := "a\x1b[31m\x07‮⁦b\U000e0041\x00\r\n\u009cc"
	r := review.OwnerRepos{Owner: evil, Total: -4, Read: -1, More: -9, Hidden: 2, Repos: []review.OwnerRepo{
		{GitHub: evil, Visibility: evil, DefaultBranch: evil, DiskKiB: -1 << 62},
		{GitHub: "x/\x1b]0;t\x07y", Archived: true, Fork: true, DefaultBranch: strings.Repeat("\x1b", 500)},
	}}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got := OwnerReposOf(r, at, true)
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range string(b) {
		if r == 0x1b || r == 0x07 || r == 0x9c || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || (r >= 0xe0000 && r <= 0xe007f) {
			t.Fatalf("%U in %s", r, b)
		}
	}
	if got.Repos[0].DiskKiB != 0 {
		t.Errorf("disk %d", got.Repos[0].DiskKiB)
	}
}

// An empty reading is [] and not null, archived hidden or not.
func TestAttackOwnerReposEmpty(t *testing.T) {
	got := OwnerReposOf(review.OwnerRepos{Owner: "acme", Repos: []review.OwnerRepo{{GitHub: "acme/x", Archived: true}}}, time.Time{}, false)
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"repos":[]`) || got.HiddenArchived != 1 {
		t.Errorf("%s", b)
	}
}
