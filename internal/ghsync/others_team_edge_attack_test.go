package ghsync

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Additional attacks on ghsync.Importer.OthersPRs organization team handling, retries,
// mixed cases, hostile owners, and concurrency.

func TestAttackOthersOldDirectAndTeamPRGetsViewerTeamsFromAnySearch(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.InTeams("acme/backend", "acme/frontend")
	var prs []fakegithub.OtherPR
	for i := 1; i <= 34; i++ {
		prs = append(prs, fakegithub.OtherPR{Number: i, Title: fmt.Sprintf("p%d", i), Author: "alice", UpdatedAt: ago(i)})
	}
	// PR #34 is beyond the 30-item repository list and asks both the viewer directly and teams.
	prs[33].Users = []string{"me"}
	prs[33].Teams = []string{"acme/ops", "acme/frontend", "acme/backend"}
	o.Repo("acme", "api", prs...)

	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !read.TeamsKnown || len(read.PRs) != 31 {
		t.Fatalf("TeamsKnown=%v len=%d", read.TeamsKnown, len(read.PRs))
	}
	p := read.PRs[0]
	if p.Number != 34 || p.Ask != review.AskDirect {
		t.Fatalf("first = %+v", p)
	}
	if !p.TeamsKnown || !reflect.DeepEqual(p.ViewerTeams, []string{"acme/frontend", "acme/backend"}) {
		t.Errorf("PR #34 ViewerTeams = %v (Teams=%v, Known=%v)", p.ViewerTeams, p.Teams, p.TeamsKnown)
	}
	noMutation(t, fake)
}

func TestAttackOthersNoInfiniteRetryWhenRetryAlsoForbidden(t *testing.T) {
	// Both with-org and retry without-org return whole FORBIDDEN.
	imp, asked := rawImporter(t, map[string]string{
		"OthersPRs":    `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":1,"nodes":[{"number":1,"title":"t","updatedAt":"2026-12-01T00:00:00Z","author":{"login":"bob"},"reviewRequests":{"nodes":[{"requestedReviewer":{"__typename":"Team","combinedSlug":"acme/frontend"}}]}}]}},` + rateJSON + `}}`,
		"OthersSearch": `{"data":null,"errors":[{"type":"FORBIDDEN","message":"always forbidden"}]}`,
	})
	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !read.OrgRefused || read.TeamsKnown || read.TeamErr == "" {
		t.Errorf("read = %+v", read)
	}
	searches := 0
	for _, q := range asked() {
		if strings.HasPrefix(q, "OthersSearch|") {
			searches++
		}
	}
	if searches != 2 {
		t.Fatalf("OthersSearch called %d times, want exactly 2 (initial + 1 retry)", searches)
	}
}

func TestAttackOthersPartialSuccessBeforeWholeOrgRefusal(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.InTeams("acme/frontend", "beta/core", "gamma/ops")
	o.FailOrg("beta", fakegithub.OrgErrNullData, "FORBIDDEN", 0)
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)})
	o.Repo("beta", "lib", fakegithub.OtherPR{Number: 2, Author: "carol", Teams: []string{"beta/core"}, UpdatedAt: ago(2)})
	o.Repo("gamma", "web", fakegithub.OtherPR{Number: 3, Author: "dave", Teams: []string{"gamma/ops"}, UpdatedAt: ago(3)})

	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api", "beta/lib", "gamma/web"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !read.OrgRefused || read.TeamsKnown {
		t.Fatalf("OrgRefused=%v TeamsKnown=%v", read.OrgRefused, read.TeamsKnown)
	}
	// acme: 1 (with org, ok); beta: 2 (with org refused + 1 retry without org); gamma: 1 (without org).
	if n := countOp(fake.Queries(), "OthersSearch"); n != 4 {
		t.Fatalf("OthersSearch = %d, want 4", n)
	}
	byRepo := map[string]review.OtherPR{}
	for _, p := range read.PRs {
		byRepo[p.Repo] = p
	}
	if p := byRepo["acme/api"]; !p.TeamsKnown || !reflect.DeepEqual(p.ViewerTeams, []string{"acme/frontend"}) {
		t.Errorf("acme/api = %+v", p)
	}
	if p := byRepo["beta/lib"]; p.TeamsKnown || p.ViewerTeams != nil {
		t.Errorf("beta/lib = %+v", p)
	}
	if p := byRepo["gamma/web"]; p.TeamsKnown || p.ViewerTeams != nil {
		t.Errorf("gamma/web = %+v", p)
	}
	noMutation(t, fake)
}

func TestAttackOthersCaseMixedOwnersDuplicateTeamsAndHostileOwner(t *testing.T) {
	imp, fake, o := othersImporter(t)
	o.InTeams("acme/frontend")
	o.Repo("Acme", "Api", fakegithub.OtherPR{
		Number:    1,
		Author:    "bob",
		Teams:     []string{"Acme/Frontend", "acme/frontend", "acme/other"},
		UpdatedAt: ago(1),
	})
	o.Repo("acme", "Web", fakegithub.OtherPR{
		Number:    2,
		Author:    "carol",
		Teams:     []string{"acme/frontend"},
		UpdatedAt: ago(2),
	})

	read, _, err := imp.OthersPRs(context.Background(), []string{"Acme/Api", "acme/Web", "bad\x1b[2J/repo"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if unsafeText(read.DirectErr) || unsafeText(read.TeamErr) {
		t.Errorf("unsafe search errors: direct=%q team=%q", read.DirectErr, read.TeamErr)
	}
	// "Acme" and "acme" must collapse to a single owner search; "bad..." fails cleanly in ReviewSearch.
	if n := countOp(fake.Queries(), "OthersSearch"); n != 1 {
		t.Errorf("OthersSearch = %d, want 1 (bad owner rejected before query, Acme/acme deduped)", n)
	}
	for _, p := range read.PRs {
		if len(p.ViewerTeams) != 1 || !strings.EqualFold(p.ViewerTeams[0], "acme/frontend") {
			t.Errorf("deduped ViewerTeams failed for %+v", p)
		}
	}
	noMutation(t, fake)
}

func TestAttackOthersTeamCap100InOrg(t *testing.T) {
	imp, _, o := othersImporter(t)
	var slugs []string
	for i := range 105 {
		slug := fmt.Sprintf("acme/t%03d", i)
		slugs = append(slugs, slug)
		o.InTeams(slug)
	}
	o.OrgTeams("acme", slugs...)
	// PR asks the 101st team (index 100), which must have been truncated at SearchFirst (100).
	o.Repo("acme", "api", fakegithub.OtherPR{
		Number:    1,
		Author:    "bob",
		Teams:     []string{"acme/t000", "acme/t104"},
		UpdatedAt: ago(1),
	})

	read, _, err := imp.OthersPRs(context.Background(), []string{"acme/api"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.PRs) != 1 || !reflect.DeepEqual(read.PRs[0].ViewerTeams, []string{"acme/t000"}) {
		t.Errorf("PR = %+v", read.PRs)
	}
}

func TestAttackOthersTeamConcurrentMixedOrgAndRetry(t *testing.T) {
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	o.InTeams("acme/frontend")
	o.FailOrg("beta", fakegithub.OrgErrNullData, "INSUFFICIENT_SCOPES", 0)
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}, UpdatedAt: ago(1)})
	o.Repo("beta", "lib", fakegithub.OtherPR{Number: 2, Author: "carol", Teams: []string{"beta/core"}, UpdatedAt: ago(2)})
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := range 16 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			withOrg := idx%2 == 0
			repos := []string{"acme/api"}
			if idx%3 == 0 {
				repos = []string{"acme/api", "beta/lib"}
			}
			_, _, err := imp.OthersPRs(context.Background(), repos, withOrg)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}
