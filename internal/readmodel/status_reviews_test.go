package readmodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/termsafe"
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
		{Repo: "web", Number: 31, Ask: "team", Teams: []termsafe.Text{"acme/frontend"}},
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
		o.PRs = append(o.PRs, OtherPR{Repo: "api", Number: i + 1, Ask: "none", Title: termsafe.Text("t‮" + strings.Repeat("x", 1000))})
	}
	r := ReviewsOf(o, nil)
	if len(r.PRs) != MaxReviewPRs || r.More != 400 {
		t.Fatalf("rows %d more %d", len(r.PRs), r.More)
	}
	if strings.ContainsRune(string(r.PRs[0].Title), '‮') || len([]rune(r.PRs[0].Title)) > 256 {
		t.Fatalf("title %q", r.PRs[0].Title)
	}

	// Rows of four-byte titles and many teams: cut by the JSON's size, from "none".
	var big Others
	teams := make([]termsafe.Text, 50)
	for i := range teams {
		teams[i] = termsafe.Text(fmt.Sprintf("acme/%s%d", strings.Repeat("😀", 250), i))
	}
	for i := range 200 {
		ask := "direct"
		if i >= 100 {
			ask = "none"
		}
		big.PRs = append(big.PRs, OtherPR{Repo: "api", Number: i + 1, Ask: ask, Title: termsafe.Text(strings.Repeat("😀", 300)), Teams: teams})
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
	var many []termsafe.Text
	for i := range 15 {
		many = append(many, termsafe.Text(fmt.Sprintf("acme/t%d\x1b[2J\u202e", i)))
	}
	// Known owner + unknown owner: reviews.viewer_teams_known must be false, and the
	// unknown row must not emit viewer_teams.
	o := Others{
		ReadAt:     at,
		TeamsKnown: true,
		PRs: []OtherPR{
			{Repo: "api", Number: 1, Ask: "team", TeamsKnown: true, ViewerTeams: many},
			{Repo: "web", Number: 2, Ask: "team", TeamsKnown: false, ViewerTeams: []termsafe.Text{"beta/secret"}},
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
		if strings.ContainsRune(string(vt), 0x1b) || strings.ContainsRune(string(vt), '\u202e') {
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

func TestUnlinkedMineAndPlannedOverlap(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	others := Others{
		ReadAt:      now,
		MinePartial: true,
		MineNote:    "一部の自分の PR を読めませんでした (timeout)",
		MineFork:    map[string]int{"api": 2},
		Mine: []MinePR{
			{Repo: "api", Number: 10, Title: "linked in clone", Head: "f10", Base: "main", UpdatedAt: now},
			{Repo: "api", Number: 11, Title: "unlinked\x1b[2J\u202e", Head: "f11", Base: "main", Draft: true, UpdatedAt: now},
			{Repo: "nodata", Number: 12, Title: "no store yet", Head: "f12", Base: "main", UpdatedAt: now},
			{Repo: "older", Number: 13, Title: "old store", Head: "f13", Base: "main", UpdatedAt: now},
			{Repo: "full", Number: 14, Title: "full linked", Head: "f14", Base: "main", UpdatedAt: now},
		},
	}
	repos := []CrossRepo{
		{Name: "api", Status: CrossOK, GitHub: "acme/api"},
		{Name: "api-clone", Status: CrossOK, GitHub: "acme/api", Linked: map[int]bool{10: true}},
		{Name: "nodata", Status: CrossNoData},
		{Name: "older", Status: CrossOlder},
		{Name: "full", Status: CrossOK, LinkedFull: true},
	}
	mine, notes := UnlinkedMine(others, repos)
	if len(mine) != 2 || mine[0].Number != 11 || mine[1].Number != 12 {
		t.Fatalf("mine = %+v", mine)
	}
	if strings.ContainsAny(string(mine[0].Title), "\x1b\u202e") {
		t.Errorf("control/bidi in title: %q", mine[0].Title)
	}
	if len(notes) != 5 {
		t.Fatalf("notes = %+v", notes)
	}

	// Planned overlap: f11 moves out of planned into mine[0].Worktree.
	pl := StatusPlannedOf([]PlannedRepo{
		{Name: "api", Rows: []PlannedRow{
			{Branch: "f11", Worktree: ".worktrees/f11"},
			{Branch: "other", Worktree: ".worktrees/other"},
		}},
	})
	mine, pl = ApplyMinePlanned(mine, pl)
	if mine[0].Worktree != ".worktrees/f11" || mine[1].Worktree != "" {
		t.Errorf("worktrees = %q, %q", mine[0].Worktree, mine[1].Worktree)
	}
	if len(pl.Rows) != 1 || pl.Rows[0].Branch != "other" {
		t.Errorf("planned after overlap = %+v", pl.Rows)
	}
}

func TestReviewsOfMineBoundsAndFilter(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	var many []MinePR
	for i := range 120 {
		many = append(many, MinePR{Repo: "api", Number: i + 1, Title: "t", Head: termsafe.Text(fmt.Sprintf("b%d", i)), Base: "main", UpdatedAt: now})
	}
	repos := []CrossRepo{{Name: "api", Status: CrossOK}}
	r := ReviewsOf(Others{ReadAt: now, Mine: many}, repos)
	if len(r.Mine) != MaxReviewMine || r.Counts.Mine != MaxReviewMine || r.More != 20 {
		t.Fatalf("mine = %d, count = %d, more = %d", len(r.Mine), r.Counts.Mine, r.More)
	}

	// Total rows of mine + prs is bounded by MaxReviewPRs (200), and More counts both
	// truncated mine and truncated prs.
	var prs []OtherPR
	for i := range 150 {
		prs = append(prs, OtherPR{Repo: "api", Number: 1000 + i, Author: "alice", Ask: "none"})
	}
	rTotal := ReviewsOf(Others{ReadAt: now, Mine: many, PRs: prs}, repos)
	if len(rTotal.Mine) != MaxReviewMine || len(rTotal.PRs) != MaxReviewPRs-MaxReviewMine || rTotal.More != 20+50 {
		t.Fatalf("total bound: mine=%d prs=%d more=%d", len(rTotal.Mine), len(rTotal.PRs), rTotal.More)
	}

	// Hitting MaxReviewsJSON inside mine counts remaining mine and truncated prs in More.
	mbTitle := termsafe.Text(strings.Repeat("あ", 256))
	var hugeMine []MinePR
	for i := range 90 {
		hugeMine = append(hugeMine, MinePR{Repo: "api", Number: i + 1, Title: mbTitle, Head: mbTitle, Base: mbTitle, UpdatedAt: now})
	}
	var hugePRs []OtherPR
	for i := range 10 {
		hugePRs = append(hugePRs, OtherPR{Repo: "api", Number: 2000 + i, Title: mbTitle, Author: "alice", Ask: "none",
			Teams: []termsafe.Text{mbTitle, mbTitle, mbTitle, mbTitle}})
	}
	rJSON := ReviewsOf(Others{ReadAt: now, Mine: hugeMine, PRs: hugePRs}, repos)
	if len(rJSON.Mine) == 0 || len(rJSON.Mine) >= len(hugeMine) || len(rJSON.PRs) != 0 {
		t.Fatalf("json bound: mine=%d prs=%d", len(rJSON.Mine), len(rJSON.PRs))
	}
	if wantMore := (len(hugeMine) - len(rJSON.Mine)) + len(hugePRs); rJSON.More != wantMore {
		t.Fatalf("json bound more = %d, want %d", rJSON.More, wantMore)
	}

	// ApplyMinePlanned without src drops More when rows are removed.
	_, plNoSrc := ApplyMinePlanned(many[:1], StatusPlanned{
		State: PlannedOK,
		Rows:  []PlannedRow{{Repo: "api", Branch: "b0", Worktree: ".worktrees/b0"}, {Repo: "api", Branch: "other", Worktree: ".worktrees/other"}},
		More:  3,
	})
	if len(plNoSrc.Rows) != 1 || plNoSrc.More != 0 {
		t.Fatalf("plNoSrc = %+v", plNoSrc)
	}

	// Filtering by another author drops mine and mine_notes while keeping before.Mine.
	rf, before := ReviewsFiltered(Others{ReadAt: now, Mine: many[:3], MineFork: map[string]int{"api": 1},
		PRs: []OtherPR{{Repo: "api", Number: 500, Author: "alice", Ask: "direct"}}}, repos, FilterCross(CrossFilter{Author: "alice"}, ""))
	if before.Mine != 3 || before.Direct != 1 || len(rf.Mine) != 0 || len(rf.MineNotes) != 0 || rf.Counts.Mine != 0 || rf.Counts.Direct != 1 {
		t.Fatalf("alice filter: before=%+v rf=%+v", before, rf)
	}

	// Filtering by @me keeps mine and mine_notes and drops other PRs.
	rme, bme := ReviewsFiltered(Others{ReadAt: now, Mine: many[:3], MineFork: map[string]int{"api": 1},
		PRs: []OtherPR{{Repo: "api", Number: 500, Author: "alice", Ask: "direct"}}}, repos, FilterCross(CrossFilter{Author: AuthorMe}, ""))
	if bme.Mine != 3 || len(rme.Mine) != 3 || len(rme.MineNotes) != 1 || rme.Counts.Mine != 3 || len(rme.PRs) != 0 {
		t.Fatalf("@me filter: before=%+v rme=%+v", bme, rme)
	}
}
