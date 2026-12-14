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

// Additional attacks on CLI team subheadings: mixed known/unknown owners, empty/invalid
// slugs, duplicate teams, exact 50-subheading boundary, single-repo mode, and English output.

func TestAttackStatusTeamSubheadingsMixedPartialAndDuplicates(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)

	// 1. Mixed known + unknown owners: known PR only appears under ViewerTeams (never
	// outsider team), while unknown PR shows all requested Teams and triggers the note.
	r := readmodel.StatusReviews{
		State:            readmodel.ReviewsOK,
		ReadAt:           at,
		External:         true,
		ViewerTeamsKnown: false,
		PRs: []readmodel.ReviewPR{
			{OtherPR: readmodel.OtherPR{
				Repo: "api", Number: 10, Title: "Mixed known", Author: "alice", Ask: "team",
				Teams:       []termsafe.Text{"acme/outsider", "acme/c", "acme/a", "acme/b"},
				ViewerTeams: []termsafe.Text{"acme/c", "acme/a", "acme/a", "acme/b"},
				TeamsKnown:  true,
			}},
			{OtherPR: readmodel.OtherPR{
				Repo: "web", Number: 20, Title: "Unknown owner", Author: "bob", Ask: "team",
				Teams:      []termsafe.Text{"beta/sec", "?"},
				TeamsKnown: false,
			}},
		},
	}
	var b bytes.Buffer
	writeReviews(&b, i18n.Ja, r, true)
	out := b.String()
	if !strings.Contains(out, "入っているチームを確かめられないので、依頼されたチームをすべて出しています") {
		t.Errorf("missing unknown-owner note:\n%s", out)
	}
	if strings.Contains(out, "acme/outsider") {
		t.Errorf("known owner's outsider team leaked:\n%s", out)
	}
	if strings.Contains(out, "\n  ?\n") {
		t.Errorf("invalid slug '?' became subheading:\n%s", out)
	}
	// Alphabetical subheadings with sorted +slug extras and no duplicate self +slug.
	for _, want := range []string{
		"\n  acme/a\n    api  #10  Mixed known    @alice  +b +c\n",
		"\n  acme/b\n    api  #10  Mixed known    @alice  +a +c\n",
		"\n  acme/c\n    api  #10  Mixed known    @alice  +a +b\n",
		"\n  beta/sec\n    web  #20  Unknown owner  @bob\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Count(out, "  acme/a\n") != 1 {
		t.Errorf("duplicate subheading acme/a:\n%s", out)
	}

	// 2. Unknown-owner PR only in "direct", while all "team" PRs are TeamsKnown=true:
	// "team" section must NOT display the all-requested-teams warning.
	b.Reset()
	rDirectUnknown := readmodel.StatusReviews{
		State:            readmodel.ReviewsOK,
		ReadAt:           at,
		ViewerTeamsKnown: false,
		PRs: []readmodel.ReviewPR{
			{OtherPR: readmodel.OtherPR{Repo: "web", Number: 1, Title: "Direct", Author: "bob", Ask: "direct", TeamsKnown: false}},
			{OtherPR: readmodel.OtherPR{Repo: "api", Number: 2, Title: "Team", Author: "alice", Ask: "team", ViewerTeams: []termsafe.Text{"acme/a"}, TeamsKnown: true}},
		},
	}
	writeReviews(&b, i18n.Ja, rDirectUnknown, false)
	out2 := b.String()
	if strings.Contains(out2, "すべて出しています") {
		t.Errorf("unexpected warning when all team PRs have known teams:\n%s", out2)
	}
	if strings.Contains(out2, "api") || !strings.Contains(out2, "\n  acme/a\n    #2  Team") {
		t.Errorf("folder=false formatting broken:\n%s", out2)
	}
}

func TestAttackStatusTeamSubheadingsExact50AndOnlyUnknownSlugs(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)

	// Exactly 50 subheadings: NO "どのチームか分かりません" heading.
	var prs50 []readmodel.ReviewPR
	for i := range 50 {
		prs50 = append(prs50, readmodel.ReviewPR{
			OtherPR: readmodel.OtherPR{
				Repo: "api", Number: i + 1, Title: "t", Author: "alice", Ask: "team",
				TeamsKnown: true, ViewerTeams: []termsafe.Text{termsafe.Text(fmt.Sprintf("acme/t%02d", i))},
			},
		})
	}
	var b bytes.Buffer
	writeReviews(&b, i18n.Ja, readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, PRs: prs50}, false)
	if strings.Contains(b.String(), "どのチームか分かりません") {
		t.Errorf("50 subheadings unexpectedly emitted unknown bucket:\n%s", b.String())
	}

	// 51 teams where PR #50 belongs to both t49 (kept) and t50 (overflowed):
	// PR #50 appears only under t49 WITHOUT "+t50".
	prs51 := append(prs50[:49], readmodel.ReviewPR{
		OtherPR: readmodel.OtherPR{
			Repo: "api", Number: 50, Title: "both", Author: "alice", Ask: "team",
			TeamsKnown: true, ViewerTeams: []termsafe.Text{"acme/t49", "acme/t50"},
		},
	}, readmodel.ReviewPR{
		OtherPR: readmodel.OtherPR{
			Repo: "api", Number: 51, Title: "overflow", Author: "alice", Ask: "team",
			TeamsKnown: true, ViewerTeams: []termsafe.Text{"acme/t50"},
		},
	})
	b.Reset()
	writeReviews(&b, i18n.En, readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, PRs: prs51}, false)
	out := b.String()
	if strings.Contains(out, "+t50") || strings.Contains(out, "acme/t50") {
		t.Errorf("51st team leaked into heading or +slug:\n%s", out)
	}
	if !strings.Contains(out, "  team unknown\n    #51  overflow") {
		t.Errorf("overflowed PR missing from English unknown bucket:\n%s", out)
	}

	// Unknown-owner PR whose only team is "?" falls into unknown team bucket cleanly.
	b.Reset()
	writeReviews(&b, i18n.Ja, readmodel.StatusReviews{
		State:  readmodel.ReviewsOK,
		ReadAt: at,
		PRs: []readmodel.ReviewPR{
			{OtherPR: readmodel.OtherPR{Repo: "api", Number: 99, Title: "bad slug", Author: "bob", Ask: "team", TeamsKnown: false, Teams: []termsafe.Text{"?"}}},
		},
	}, false)
	if !strings.Contains(b.String(), "  どのチームか分かりません\n    #99  bad slug") {
		t.Errorf("unrecognized slug did not fall into unknown bucket:\n%s", b.String())
	}
}
