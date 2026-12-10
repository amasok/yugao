package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Entry tests for team subheadings and viewer_teams in `yugao status --reviews`
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 4・7 章).

func TestAttackStatusReviewsEntryTeamsAndSubheadings(t *testing.T) {
	x := newReviewsEntry(t)
	x.others.InTeams("octo/backend", "octo/frontend")
	x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
		r.PRs = []fakegithub.OtherPR{
			{
				Number:    12,
				Title:     "Dark\x1b[2J mode\u202e",
				Author:    "carol",
				Teams:     []string{"octo/frontend", "octo/backend"},
				UpdatedAt: time.Now(),
			},
		}
	})

	txt := x.run(t, x.folder, "--reviews")
	for _, r := range txt {
		if r == 0x1b || r == 0x07 || r == 0x202e || (r < 0x20 && r != '\n') {
			t.Fatalf("control %U in:\n%q", r, txt)
		}
	}
	for _, want := range []string{"\nチームに依頼\n", "\n  octo/backend\n", "+frontend", "\n  octo/frontend\n", "+backend"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in:\n%s", want, txt)
		}
	}

	// JSON has viewer_teams_known: true and viewer_teams on the PR.
	x2 := newReviewsEntry(t)
	x2.others.InTeams("octo/frontend")
	x2.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
		r.PRs = []fakegithub.OtherPR{{Number: 21, Title: "Team", Author: "bob", Teams: []string{"octo/frontend"}, UpdatedAt: time.Now()}}
	})
	js := x2.run(t, x2.folder, "--reviews", "--json")
	var st struct {
		Reviews struct {
			ViewerTeamsKnown bool `json:"viewer_teams_known"`
			PRs              []struct {
				ViewerTeams []string `json:"viewer_teams"`
			} `json:"prs"`
		} `json:"reviews"`
	}
	if err := json.Unmarshal([]byte(js), &st); err != nil {
		t.Fatalf("%v\n%s", err, js)
	}
	if !st.Reviews.ViewerTeamsKnown || len(st.Reviews.PRs) != 1 || len(st.Reviews.PRs[0].ViewerTeams) != 1 || st.Reviews.PRs[0].ViewerTeams[0] != "octo/frontend" {
		t.Errorf("reviews = %+v", st.Reviews)
	}
}
