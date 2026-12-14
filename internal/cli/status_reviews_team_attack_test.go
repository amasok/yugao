package cli

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on team subheadings in `yugao status --reviews` (design-read.md 6・7 章).

func TestAttackStatusTeamSubheadingsBoundsAndHostileNames(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)

	// 1. Over 50 team subheadings: only the first 50 appear, the rest fall into unknown.
	var prs []readmodel.ReviewPR
	for i := range 55 {
		prs = append(prs, readmodel.ReviewPR{
			OtherPR: readmodel.OtherPR{
				Repo:        "api",
				Number:      i + 1,
				Title:       "t",
				Author:      "alice",
				Ask:         "team",
				TeamsKnown:  true,
				ViewerTeams: []termsafe.Text{termsafe.Text(fmt.Sprintf("acme/t%02d", i))},
			},
		})
	}
	var b bytes.Buffer
	writeReviews(&b, i18n.Ja, readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, ViewerTeamsKnown: true, PRs: prs}, false)
	out := b.String()
	if strings.Contains(out, "  acme/t50\n") || strings.Contains(out, "  acme/t54\n") {
		t.Errorf("beyond 50 subheadings shown:\n%s", out)
	}
	if !strings.Contains(out, "  acme/t49\n") || !strings.Contains(out, "  どのチームか分かりません\n") {
		t.Errorf("missing 50th or unknown bucket:\n%s", out)
	}

	// 2. Hostile team strings ("?", spaces, controls, newlines, missing slash) never become
	// subheadings and never emit control characters.
	b.Reset()
	hostile := readmodel.ReviewsOf(readmodel.Others{
		ReadAt: at,
		PRs: []readmodel.OtherPR{
			{
				Repo:   "api",
				Number: 9,
				Title:  "evil\x1b[2J\u202e\n#1 forged",
				Author: "mallory\x07",
				Ask:    "team",
				Teams: []termsafe.Text{
					"?",
					"acme/bad\x1b[31m",
					"acme/rtl\u202e",
					"acme/line\nforged",
					"acme/has space",
					"noslash",
					"acme/good",
				},
			},
		},
	}, nil)
	writeReviews(&b, i18n.Ja, hostile, false)
	out = b.String()
	for _, r := range out {
		if r == 0x1b || r == 0x07 || r == 0x202e || (r < 0x20 && r != '\n') {
			t.Fatalf("control %U in:\n%q", r, out)
		}
	}
	if strings.Contains(out, "\n  ?\n") || strings.Contains(out, "\n  noslash\n") || strings.Contains(out, "\nforged\n") || strings.Contains(out, "+has") {
		t.Errorf("hostile team became subheading or note:\n%s", out)
	}
	if !strings.Contains(out, "\n  acme/good\n") {
		t.Errorf("valid team missing:\n%s", out)
	}
}
