package ghsync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Tests of viewer's organization teams and retry behavior (openspec/changes/archive/2026-12-10-cross-organize/
// design-read.md 4・7 章).

func TestOthersViewerTeamsAndOldSearchPR(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.InTeams("acme/backend", "acme/frontend")
	var prs []fakegithub.OtherPR
	for i := 1; i <= 34; i++ {
		prs = append(prs, fakegithub.OtherPR{Number: i, Title: fmt.Sprintf("p%d", i), Author: "alice", UpdatedAt: ago(i)})
	}
	// 34th PR (outside the repository list's newest 30) asks two viewer teams and an outsider team.
	prs[33].Teams = []string{"acme/sre", "acme/frontend", "acme/backend"}
	o.Repo("acme", "api", prs...)

	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !read.TeamsKnown || read.OrgRefused {
		t.Fatalf("TeamsKnown=%v OrgRefused=%v", read.TeamsKnown, read.OrgRefused)
	}
	if len(read.PRs) != 31 || read.PRs[0].Number != 34 || read.PRs[0].Ask != review.AskTeam {
		t.Fatalf("first = %+v (len %d)", read.PRs[0], len(read.PRs))
	}
	wantVT := []string{"acme/frontend", "acme/backend"}
	if !read.PRs[0].TeamsKnown || !reflect.DeepEqual(read.PRs[0].ViewerTeams, wantVT) {
		t.Errorf("PR #34 = %+v, want ViewerTeams %v", read.PRs[0], wantVT)
	}
	if searches := countOp(fake.Queries(), "OthersSearch"); searches != 1 {
		t.Errorf("OthersSearch = %d, want 1", searches)
	}
	noMutation(t, fake)
}

func TestOthersOrgFiveFailureModes(t *testing.T) {
	cases := []struct {
		name         string
		setup        func(*fakegithub.Server, *fakegithub.Others)
		wantSearches int
		wantKnown    bool
		wantRefused  bool
		wantVTeams   []string
		wantTeamErr  bool
	}{
		{
			name: "personal NOT_FOUND path",
			setup: func(_ *fakegithub.Server, o *fakegithub.Others) {
				o.Personal("acme")
			},
			wantSearches: 1,
			wantKnown:    true,
			wantRefused:  false,
			wantVTeams:   nil,
		},
		{
			name: "INSUFFICIENT_SCOPES path",
			setup: func(_ *fakegithub.Server, o *fakegithub.Others) {
				o.InTeams("acme/frontend")
				o.FailOrg("acme", fakegithub.OrgErrPath, "INSUFFICIENT_SCOPES", 0)
			},
			wantSearches: 1,
			wantKnown:    false,
			wantRefused:  false,
			wantVTeams:   nil,
		},
		{
			name: "no path whole error retries once",
			setup: func(_ *fakegithub.Server, o *fakegithub.Others) {
				o.InTeams("acme/frontend")
				o.FailOrg("acme", fakegithub.OrgErrNoPath, "INSUFFICIENT_SCOPES", 0)
			},
			wantSearches: 2,
			wantKnown:    false,
			wantRefused:  true,
			wantVTeams:   nil,
		},
		{
			name: "null data whole error retries once",
			setup: func(_ *fakegithub.Server, o *fakegithub.Others) {
				o.InTeams("acme/frontend")
				o.FailOrg("acme", fakegithub.OrgErrNullData, "FORBIDDEN", 0)
			},
			wantSearches: 2,
			wantKnown:    false,
			wantRefused:  true,
			wantVTeams:   nil,
		},
		{
			name: "5xx does not retry",
			setup: func(_ *fakegithub.Server, o *fakegithub.Others) {
				o.InTeams("acme/frontend")
				o.FailOrg("acme", fakegithub.OrgErrHTTP, "", http.StatusInternalServerError)
			},
			wantSearches: 1,
			wantKnown:    false,
			wantRefused:  false,
			wantVTeams:   nil,
			wantTeamErr:  true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			imp, fake, o := othersImporter(t)
			o.Repo("acme", "api", fakegithub.OtherPR{
				Number:    10,
				Title:     "pr",
				Author:    "bob",
				Teams:     []string{"acme/frontend"},
				UpdatedAt: ago(1),
			})
			tc.setup(fake, o)
			read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
			if err != nil {
				t.Fatal(err)
			}
			if got := countOp(fake.Queries(), "OthersSearch"); got != tc.wantSearches {
				t.Errorf("OthersSearch calls = %d, want %d", got, tc.wantSearches)
			}
			if read.TeamsKnown != tc.wantKnown || read.OrgRefused != tc.wantRefused {
				t.Errorf("TeamsKnown=%v (want %v), OrgRefused=%v (want %v)", read.TeamsKnown, tc.wantKnown, read.OrgRefused, tc.wantRefused)
			}
			if (read.TeamErr != "") != tc.wantTeamErr {
				t.Errorf("TeamErr=%q, wantTeamErr=%v", read.TeamErr, tc.wantTeamErr)
			}
			if len(read.PRs) != 1 || read.PRs[0].TeamsKnown != tc.wantKnown || !reflect.DeepEqual(read.PRs[0].ViewerTeams, tc.wantVTeams) {
				t.Errorf("PR = %+v", read.PRs)
			}
			if tc.wantSearches == 2 {
				qs := searchQueries(fake.Queries())
				if !strings.Contains(qs[0].Query, "org:") || strings.Contains(qs[1].Query, "org:") {
					t.Errorf("retry queries mismatch:\n1: %s\n2: %s", qs[0].Query, qs[1].Query)
				}
			}
			noMutation(t, fake)
		})
	}
}

func TestOthersMixedOwnersAndMultiOwnerRetryOnce(t *testing.T) {
	t.Run("known org plus personal account", func(t *testing.T) {
		imp, _, o := othersImporter(t)
		o.InTeams("acme/frontend")
		o.Personal("alice")
		o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)})
		o.Repo("alice", "tool", fakegithub.OtherPR{Number: 2, Author: "bob", Users: []string{"me"}, UpdatedAt: ago(2)})

		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api", "alice/tool"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if !read.TeamsKnown {
			t.Fatalf("TeamsKnown = false for known org + personal owner")
		}
		for _, p := range read.PRs {
			if !p.TeamsKnown {
				t.Errorf("pr %+v has TeamsKnown=false", p)
			}
			if p.Repo == "acme/api" && !reflect.DeepEqual(p.ViewerTeams, []string{"acme/frontend"}) {
				t.Errorf("acme/api viewer teams = %v", p.ViewerTeams)
			}
		}
	})

	t.Run("known org plus path FORBIDDEN owner", func(t *testing.T) {
		imp, _, o := othersImporter(t)
		o.InTeams("acme/frontend", "beta/core")
		o.FailOrg("beta", fakegithub.OrgErrPath, "FORBIDDEN", 0)
		o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)})
		o.Repo("beta", "lib", fakegithub.OtherPR{Number: 2, Author: "carol", Teams: []string{"beta/core"}, UpdatedAt: ago(2)})

		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api", "beta/lib"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if read.TeamsKnown {
			t.Fatalf("TeamsKnown = true when beta was FORBIDDEN")
		}
		for _, p := range read.PRs {
			switch p.Repo {
			case "acme/api":
				if !p.TeamsKnown || !reflect.DeepEqual(p.ViewerTeams, []string{"acme/frontend"}) {
					t.Errorf("acme/api = %+v", p)
				}
			case "beta/lib":
				if p.TeamsKnown || p.ViewerTeams != nil {
					t.Errorf("beta/lib = %+v", p)
				}
			}
		}
	})

	t.Run("whole refusal retries once across multiple owners", func(t *testing.T) {
		imp, fake, o := othersImporter(t)
		o.InTeams("acme/frontend", "beta/core")
		o.FailOrg("", fakegithub.OrgErrNullData, "INSUFFICIENT_SCOPES", 0)
		o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)})
		o.Repo("beta", "lib", fakegithub.OtherPR{Number: 2, Author: "carol", Teams: []string{"beta/core"}, UpdatedAt: ago(2)})

		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api", "beta/lib"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if !read.OrgRefused || read.TeamsKnown {
			t.Fatalf("OrgRefused=%v TeamsKnown=%v", read.OrgRefused, read.TeamsKnown)
		}
		// acme: withOrg -> null data -> retry without org (2); beta: immediately without org (1). Total 3.
		if n := countOp(fake.Queries(), "OthersSearch"); n != 3 {
			t.Errorf("OthersSearch = %d, want 3 (one retry in the whole reading)", n)
		}
	})
}

func TestOthersEmptyOrgTeamsWithTeamAskIsUnknown(t *testing.T) {
	imp, _, o := othersImporter(t)
	o.InTeams("acme/frontend")
	// Simulate a fine-grained token: search finds the team PR, but org.teams returns empty.
	o.OrgTeams("acme")
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)})

	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if read.TeamsKnown || len(read.PRs) != 1 || read.PRs[0].TeamsKnown || read.PRs[0].ViewerTeams != nil {
		t.Fatalf("expected unknown teams when org.teams is empty alongside AskTeam: %+v", read)
	}

	// Contrast: org.teams is genuinely empty and the PR is AskNone (asked of someone else's team).
	imp2, _, o2 := othersImporter(t)
	o2.Repo("acme", "api", fakegithub.OtherPR{Number: 2, Author: "bob", Teams: []string{"acme/other"}, UpdatedAt: ago(1)})
	read2, _, err := imp2.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !read2.TeamsKnown || len(read2.PRs) != 1 || !read2.PRs[0].TeamsKnown {
		t.Fatalf("expected known empty teams for AskNone: %+v", read2)
	}
}

func TestOthersNoRetryOn401RateLimitOrTimeout(t *testing.T) {
	t.Run("401", func(t *testing.T) {
		imp, fake, o := othersImporter(t)
		o.Repo("acme", "api")
		// Prime viewer once, then fail OthersSearch with 401.
		if _, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true); err != nil {
			t.Fatal(err)
		}
		fake.Fail("OthersSearch", http.StatusUnauthorized, "bad credentials")
		read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if read.OrgRefused || read.TeamsKnown || read.TeamErr == "" {
			t.Errorf("read = %+v", read)
		}
		if n := countOp(fake.Queries(), "OthersSearch"); n != 2 {
			t.Errorf("OthersSearch = %d, want 2 (1 initial + 1 failed, no retry)", n)
		}
	})
	t.Run("429", func(t *testing.T) {
		imp, fake, o := othersImporter(t)
		o.Repo("acme", "api")
		fake.Fail("OthersSearch", http.StatusTooManyRequests, "rate limit")
		_, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
		var rl *review.RateLimitedError
		if !errors.As(err, &rl) {
			t.Fatalf("err = %v", err)
		}
		if n := countOp(fake.Queries(), "OthersSearch"); n != 1 {
			t.Errorf("OthersSearch = %d, want 1", n)
		}
	})
	t.Run("deadline", func(t *testing.T) {
		imp, fake, o := othersImporter(t)
		o.Repo("acme", "api")
		fake.Wrap(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if len(fake.Queries()) > 1 {
					// Never answered: the caller goes away (seen once its request is read).
					_, _ = io.Copy(io.Discard, r.Body)
					<-r.Context().Done()
					return
				}
				next.ServeHTTP(w, r)
			})
		})
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
		defer cancel()
		_, _, err := imp.OthersPRs(ctx, []string{"acme/api"}, true)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
	})
}

func countOp(qs []fakegithub.Query, op string) int {
	n := 0
	for _, q := range qs {
		if q.Operation == op {
			n++
		}
	}
	return n
}

func searchQueries(qs []fakegithub.Query) []fakegithub.Query {
	var out []fakegithub.Query
	for _, q := range qs {
		if q.Operation == "OthersSearch" {
			out = append(out, q)
		}
	}
	return out
}
