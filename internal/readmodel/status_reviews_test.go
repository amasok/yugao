package readmodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 4・7 章): the rows'
// order, counts and bounds, and what is made safe again.

func TestStatusWithoutReviewsHasNoKey(t *testing.T) {
	b, _ := json.Marshal(StatusOf(StatusRepo, nil, time.Now(), ""))
	if strings.Contains(string(b), `"reviews"`) {
		t.Fatalf("%s", b)
	}
}

func TestReviewsOfRowsAndCounts(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.FixedZone("JST", 9*3600))
	o := Others{ReadAt: at, TeamNote: "チーム", DirectMore: 3, PRs: []OtherPR{
		{Repo: "api", Number: 52, Ask: "direct"},
		{Repo: "web", Number: 31, Ask: "team", Teams: []string{"acme/frontend"}},
		{Repo: "infra", Number: 7, Ask: "none", TeamUnsure: true},
		{Repo: "infra", Number: 8, Ask: "bogus"},
	}, Notes: []RepoNote{{Repo: "docs", Text: "PR を読めません"}}}
	repos := []CrossRepo{{Name: "api", Theirs: map[int]string{52: "c-\x1b[31m8f2a" + strings.Repeat("x", 100)},
		TheirsAwaiting: map[int]int{52: 1 << 20}}}
	r := ReviewsOf(o, repos)
	if r.State != ReviewsOK || !r.External || !r.ReadAt.Equal(at) || r.ReadAt.Location() != time.UTC {
		t.Fatalf("%+v", r)
	}
	if r.Counts != (ReviewCounts{Direct: 1, Team: 1, None: 2}) || len(r.PRs) != 4 || r.More != 0 {
		t.Fatalf("counts %+v rows %d", r.Counts, len(r.PRs))
	}
	p := r.PRs[0]
	if strings.ContainsRune(p.ReviewingChange, 0x1b) || len([]rune(p.ReviewingChange)) > 64 || p.Answered != MaxReviewAnswered {
		t.Fatalf("row %+v", p)
	}
	if r.PRs[3].Ask != "none" || r.TeamNote != "チーム" || r.DirectMore != 3 || len(r.Notes) != 1 {
		t.Fatalf("%+v", r)
	}
	b, _ := json.Marshal(r)
	for _, k := range []string{`"reviewing_change":"c-`, `"answered":10000`, `"state":"ok"`, `"retry_after_sec":0`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("no %s in %s", k, b)
		}
	}
	// A row with no change has neither key.
	if strings.Contains(string(mustJSON(r.PRs[1])), "reviewing_change") {
		t.Errorf("%s", mustJSON(r.PRs[1]))
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func TestReviewsOfBounds(t *testing.T) {
	var o Others
	for i := range 600 {
		o.PRs = append(o.PRs, OtherPR{Repo: "api", Number: i + 1, Ask: "none", Title: "t‮" + strings.Repeat("x", 1000)})
	}
	r := ReviewsOf(o, nil)
	if len(r.PRs) != MaxReviewPRs || r.More != 400 {
		t.Fatalf("rows %d more %d", len(r.PRs), r.More)
	}
	if strings.ContainsRune(r.PRs[0].Title, '‮') || len([]rune(r.PRs[0].Title)) > 256 {
		t.Fatalf("title %q", r.PRs[0].Title)
	}

	// Rows of four-byte titles and many teams: cut by the JSON's size, from "none".
	var big Others
	teams := make([]string, 50)
	for i := range teams {
		teams[i] = fmt.Sprintf("acme/%s%d", strings.Repeat("😀", 250), i)
	}
	for i := range 200 {
		ask := "direct"
		if i >= 100 {
			ask = "none"
		}
		big.PRs = append(big.PRs, OtherPR{Repo: "api", Number: i + 1, Ask: ask, Title: strings.Repeat("😀", 300), Teams: teams})
	}
	r = ReviewsOf(big, nil)
	b, _ := json.Marshal(r)
	if len(b) > MaxReviewsJSON || r.More == 0 || len(r.PRs)+r.More != 200 || r.Counts.Direct != 100 && len(r.PRs) >= 100 {
		t.Fatalf("size %d rows %d more %d counts %+v", len(b), len(r.PRs), r.More, r.Counts)
	}
	if len(r.PRs[0].Teams) != MaxReviewTeams {
		t.Fatalf("teams %d", len(r.PRs[0].Teams))
	}
}

func TestReviewsNotRead(t *testing.T) {
	r := ReviewsNotRead(ReviewsWait, "読んだばかりです", 0)
	if r.RetryAfterSec != 1 || r.PRs == nil || r.Notes == nil || !r.ReadAt.IsZero() {
		t.Fatalf("%+v", r)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(string(b), "read_at") || !strings.Contains(string(b), `"prs":[]`) {
		t.Fatalf("%s", b)
	}
	if ReviewsNotRead(ReviewsFailed, "x", time.Minute).RetryAfterSec != 0 {
		t.Fatal("retry_after_sec of failed")
	}
}

func TestReviewsOfViewerTeamsAndControlChars(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	var many []string
	for i := range 15 {
		many = append(many, fmt.Sprintf("acme/t%d\x1b[2J\u202e", i))
	}
	// Known owner + unknown owner: reviews.viewer_teams_known must be false, and the
	// unknown row must not emit viewer_teams.
	o := Others{
		ReadAt:     at,
		TeamsKnown: true,
		PRs: []OtherPR{
			{Repo: "api", Number: 1, Ask: "team", TeamsKnown: true, ViewerTeams: many},
			{Repo: "web", Number: 2, Ask: "team", TeamsKnown: false, ViewerTeams: []string{"beta/secret"}},
		},
	}
	r := ReviewsOf(o, nil)
	if r.ViewerTeamsKnown {
		t.Errorf("ViewerTeamsKnown = true with an unknown PR")
	}
	if len(r.PRs[0].ViewerTeams) != MaxReviewTeams {
		t.Fatalf("viewer_teams len = %d", len(r.PRs[0].ViewerTeams))
	}
	for _, vt := range r.PRs[0].ViewerTeams {
		if strings.ContainsRune(vt, 0x1b) || strings.ContainsRune(vt, '\u202e') {
			t.Errorf("control in viewer_teams: %q", vt)
		}
	}
	if r.PRs[1].ViewerTeams != nil {
		t.Errorf("unknown PR kept viewer_teams: %v", r.PRs[1].ViewerTeams)
	}
	b := mustJSON(r.PRs[1])
	if strings.Contains(string(b), "viewer_teams") {
		t.Errorf("unknown PR JSON has viewer_teams: %s", b)
	}

	// When all owners and PRs are known, viewer_teams_known is true.
	o.PRs = o.PRs[:1]
	r2 := ReviewsOf(o, nil)
	if !r2.ViewerTeamsKnown {
		t.Errorf("ViewerTeamsKnown = false for all known PRs")
	}
	// Filtered preserves ViewerTeamsKnown and ViewerTeams.
	rf, _ := ReviewsFiltered(o, nil, FilterCross(CrossFilter{Repo: "api"}, ""))
	if !rf.ViewerTeamsKnown || len(rf.PRs) != 1 || len(rf.PRs[0].ViewerTeams) != MaxReviewTeams {
		t.Errorf("filtered = %+v", rf)
	}
}
