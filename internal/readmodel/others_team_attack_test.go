package readmodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// Additional attacks on OtherPROf, ReviewsOf, and ReviewsFiltered for viewer_teams,
// mixed known/unknown owners, empty vs nil slices, and JSON bounds.

func TestAttackOtherPROfAndReviewsOfViewerTeamsSafety(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	// OtherPROf drops ViewerTeams when TeamsKnown is false, and sanitizes control chars when true.
	hidden := OtherPROf("api", review.OtherPR{
		Repo:        "acme/api",
		Number:      1,
		Title:       "t",
		Author:      "bob",
		Ask:         review.AskTeam,
		TeamsKnown:  false,
		ViewerTeams: []string{"acme/secret"},
		UpdatedAt:   at,
	})
	if hidden.ViewerTeams != nil || hidden.TeamsKnown {
		t.Fatalf("OtherPROf leaked ViewerTeams when unknown: %+v", hidden)
	}

	safe := OtherPROf("api", review.OtherPR{
		Repo:        "acme/api",
		Number:      2,
		Title:       "t",
		Author:      "bob",
		Ask:         review.AskTeam,
		TeamsKnown:  true,
		ViewerTeams: []string{"acme/ok\x1b[2J\u202e" + strings.Repeat("x", 300)},
		UpdatedAt:   at,
	})
	if len(safe.ViewerTeams) != 1 || strings.ContainsAny(string(safe.ViewerTeams[0]), "\x1b\u202e") || len([]rune(safe.ViewerTeams[0])) > 256 {
		t.Fatalf("OtherPROf did not sanitize/clip ViewerTeams: %q", safe.ViewerTeams)
	}

	// Empty non-nil ViewerTeams with TeamsKnown=true must omit viewer_teams from JSON (omitempty).
	r := ReviewsOf(Others{
		ReadAt:     at,
		TeamsKnown: true,
		PRs: []OtherPR{
			{Repo: "api", Number: 3, Ask: "team", TeamsKnown: true, ViewerTeams: []termsafe.Text{}},
		},
	}, nil)
	b, _ := json.Marshal(r.PRs[0])
	if strings.Contains(string(b), "viewer_teams") {
		t.Errorf("empty ViewerTeams emitted key in JSON: %s", b)
	}
}

func TestAttackReviewsFilteredMixedOwnersAndJSONSizeCut(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	// Mixed owners: filtering to the known repo keeps ViewerTeamsKnown aligned with Others.TeamsKnown (false).
	mixed := Others{
		ReadAt:     at,
		TeamsKnown: false,
		PRs: []OtherPR{
			{Repo: "api", Number: 1, Author: "alice", Ask: "team", TeamsKnown: true, ViewerTeams: []termsafe.Text{"acme/a"}},
			{Repo: "web", Number: 2, Author: "bob", Ask: "team", TeamsKnown: false, Teams: []termsafe.Text{"beta/b"}, ViewerTeams: []termsafe.Text{"beta/secret"}},
		},
	}
	rf, before := ReviewsFiltered(mixed, nil, FilterCross(CrossFilter{Repo: "api"}, ""))
	if rf.ViewerTeamsKnown || len(rf.PRs) != 1 || before.Team != 2 {
		t.Fatalf("rf=%+v before=%+v", rf, before)
	}

	// JSON size cap with large ViewerTeams stops cleanly within MaxReviewsJSON.
	var bigOthers Others
	bigOthers.ReadAt = at
	bigOthers.TeamsKnown = true
	longTeams := make([]termsafe.Text, 12)
	for i := range longTeams {
		longTeams[i] = termsafe.Text(fmt.Sprintf("acme/%s%d", strings.Repeat("z", 240), i))
	}
	for i := range 150 {
		bigOthers.PRs = append(bigOthers.PRs, OtherPR{
			Repo:        "api",
			Number:      i + 1,
			Title:       termsafe.Text(strings.Repeat("あ", 200)),
			Author:      "alice",
			Ask:         "team",
			TeamsKnown:  true,
			ViewerTeams: longTeams,
			UpdatedAt:   at,
		})
	}
	out := ReviewsOf(bigOthers, nil)
	b, _ := json.Marshal(out)
	if len(b) > MaxReviewsJSON {
		t.Errorf("JSON size %d exceeds MaxReviewsJSON %d", len(b), MaxReviewsJSON)
	}
	if out.More == 0 || len(out.PRs)+out.More != 150 || out.Counts.Team != len(out.PRs) {
		t.Errorf("cut counts mismatch: len=%d more=%d counts=%+v", len(out.PRs), out.More, out.Counts)
	}
}
