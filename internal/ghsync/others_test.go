package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The other people's open pull requests (openspec/changes/archive/2026-12-05-cross-repo-view design.md 6 章),
// read from the fake GitHub.

func othersImporter(t *testing.T) (*Importer, *fakegithub.Server, *fakegithub.Others) {
	t.Helper()
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))
	return imp, fake, o
}

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func ago(h int) time.Time { return t0.Add(-time.Duration(h) * time.Hour) }

func asks(read review.OthersRead) string {
	var b []string
	for _, p := range read.PRs {
		s := fmt.Sprintf("%s#%d:%s", p.Repo, p.Number, p.Ask)
		if p.TeamUnsure {
			s += "?"
		}
		b = append(b, s)
	}
	return strings.Join(b, " ")
}

func noMutation(t *testing.T, fake *fakegithub.Server) {
	t.Helper()
	for _, q := range fake.Queries() {
		if strings.Contains(q.Query, "mutation") {
			t.Errorf("a mutation was sent: %s", q.Operation)
		}
	}
}

func TestOthersSortsByHowTheViewerWasAsked(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.InTeams("acme/frontend")
	o.Repo("acme", "api",
		fakegithub.OtherPR{Number: 1, Title: "direct", Author: "alice", Users: []string{"me"}, UpdatedAt: ago(3)},
		fakegithub.OtherPR{Number: 2, Title: "mine", Author: "me", Users: []string{"bob"}, UpdatedAt: ago(1)},
		fakegithub.OtherPR{Number: 3, Title: "bot", Author: "renovate[bot]", AuthorType: "Bot", Draft: true, UpdatedAt: ago(48)},
		fakegithub.OtherPR{Number: 4, Title: "\x1b[2J● あなたの番", Author: "", UpdatedAt: ago(5)})
	o.Repo("acme", "web",
		fakegithub.OtherPR{Number: 18, Title: "team", Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(24)},
		fakegithub.OtherPR{Number: 19, Title: "other team", Author: "carol", Teams: []string{"acme/sre"}, UpdatedAt: ago(72)})
	read, rate, err := imp.OthersPRs(context.Background(), []string{"acme/api", "acme/web"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := asks(read); got != "acme/api#1:direct acme/web#18:team acme/api#4:none acme/api#3:none acme/web#19:none" {
		t.Errorf("asks = %s", got)
	}
	for _, p := range read.PRs {
		switch p.Number {
		case 4:
			if p.Author != "?" || strings.Contains(p.Title, "\x1b") {
				t.Errorf("#4 = %+v", p)
			}
		case 18:
			if len(p.Teams) != 1 || p.Teams[0] != "acme/frontend" {
				t.Errorf("#18 teams = %v", p.Teams)
			}
		case 3:
			if !p.Draft || p.Author != "renovate[bot]" {
				t.Errorf("#3 = %+v", p)
			}
		}
	}
	if !rate.Known || read.DirectErr != "" || read.TeamErr != "" {
		t.Errorf("rate = %+v, errs = %q %q", rate, read.DirectErr, read.TeamErr)
	}
	// The viewer's login is given with the reading (cross-organize design-read.md 3 章).
	if read.Viewer != "me" {
		t.Errorf("viewer = %q, want me", read.Viewer)
	}
	noMutation(t, fake)
}

// A request outside the newest 30, and one among more than 10 requests, still reach the
// viewer's group through the search.
func TestOthersFindsOldAndCrowdedRequests(t *testing.T) {
	imp, _, o := othersImporter(t)
	var prs []fakegithub.OtherPR
	for i := 1; i <= 31; i++ {
		prs = append(prs, fakegithub.OtherPR{Number: i, Author: "alice", UpdatedAt: ago(i)})
	}
	prs[30].Users = []string{"me"} // the oldest, the 31st
	crowd := fakegithub.OtherPR{Number: 99, Author: "bob", UpdatedAt: ago(0)}
	for i := range 11 {
		crowd.Users = append(crowd.Users, fmt.Sprintf("u%d", i))
	}
	crowd.Users = append(crowd.Users, "me")
	prs = append(prs, crowd)
	o.Repo("acme", "api", prs...)
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if read.PRs[0].Number != 99 || read.PRs[0].Ask != review.AskDirect || read.PRs[1].Number != 31 || read.PRs[1].Ask != review.AskDirect {
		t.Errorf("first = %+v, %+v", read.PRs[0], read.PRs[1])
	}
	if read.RepoMore["acme/api"] != 2 {
		t.Errorf("more = %v", read.RepoMore)
	}
}

// The search of the teams' requests failing for the permission: the team's pull request
// is among the others, marked, and why is said.
func TestOthersWithoutTheTeamSearch(t *testing.T) {
	imp, _, o := othersImporter(t)
	o.InTeams("acme/frontend")
	o.FailSearch("any", "INSUFFICIENT_SCOPES")
	o.Repo("acme", "web",
		fakegithub.OtherPR{Number: 18, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)},
		fakegithub.OtherPR{Number: 20, Author: "bob", UpdatedAt: ago(2)})
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/web"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := asks(read); got != "acme/web#18:none? acme/web#20:none" {
		t.Errorf("asks = %s", got)
	}
	if !strings.Contains(read.TeamErr, "read:org") {
		t.Errorf("team err = %q", read.TeamErr)
	}
}

// The search of the viewer's requests failing: the lists' requests of the viewer decide.
func TestOthersWithoutTheDirectSearch(t *testing.T) {
	imp, _, o := othersImporter(t)
	o.FailSearch("direct", "FORBIDDEN")
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "alice", Users: []string{"me"}, UpdatedAt: ago(1)})
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := asks(read); got != "acme/api#1:direct" || read.DirectErr == "" {
		t.Errorf("asks = %s, direct err = %q", got, read.DirectErr)
	}
}

// One repository of a batch of ten forbidden, one renamed: the others are read; 25
// repositories of one owner take three queries of the lists and one of the searches.
func TestOthersBatchesAndPartialFailures(t *testing.T) {
	imp, fake, o := othersImporter(t)
	var repos []string
	for i := range 25 {
		name := fmt.Sprintf("r%02d", i)
		o.Repo("acme", name, fakegithub.OtherPR{Number: i + 1, Author: "alice", UpdatedAt: ago(i)})
		repos = append(repos, "acme/"+name)
	}
	o.Edit("acme", "r03", func(r *fakegithub.OtherRepo) { r.Error = "FORBIDDEN" })
	o.Edit("acme", "r04", func(r *fakegithub.OtherRepo) { r.NameWithOwner = "evil/r04" })
	read, _, err := imp.OthersPRs(context.Background(), repos, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.PRs) != 23 || !strings.Contains(read.RepoErrs["acme/r03"], "PR を読めません") ||
		!strings.Contains(read.RepoErrs["acme/r04"], "登録と違います") {
		t.Errorf("prs = %d, errs = %v", len(read.PRs), read.RepoErrs)
	}
	lists, searches := 0, 0
	var searchQuery string
	for _, q := range fake.Queries() {
		switch q.Operation {
		case "OthersPRs":
			lists++
		case "OthersSearch":
			searches++
			searchQuery = q.Query
		}
	}
	if lists != 3 || searches != 1 {
		t.Errorf("queries: %d lists, %d searches", lists, searches)
	}
	if !strings.Contains(searchQuery, "org:") || !strings.Contains(searchQuery, "reviewRequests(first: 10)") {
		t.Errorf("OthersSearch missing org or reviewRequests: %s", searchQuery)
	}
}

func TestOthersRateLimit(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.Repo("acme", "api")
	fake.Fail("OthersPRs", 429, "slow down")
	_, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	var rl *review.RateLimitedError
	if !errors.As(err, &rl) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "gho_test") {
		t.Error("the token is in the error")
	}
}
