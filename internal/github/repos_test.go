package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func ownerClient(t *testing.T) (*Client, *fakegithub.Server, *fakegithub.OwnerRepos) {
	t.Helper()
	fake := fakegithub.New(t)
	owners := fake.ServeOwnerRepos()
	c, err := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return c, fake, owners
}

// 250 repositories are three pages, the cursor of each sent back.
func TestOwnerReposPages(t *testing.T) {
	c, fake, owners := ownerClient(t)
	owners.Many("acme", 250)
	before := 0
	got, err := c.OwnerRepos(context.Background(), "acme", func(context.Context) error { before++; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 250 || got.Pages != 3 || got.More || got.Total != 250 || got.Login != "acme" || got.Type != "Organization" {
		t.Fatalf("got %d repos, %d pages, more %v, total %d, %s %s", len(got.Repos), got.Pages, got.More, got.Total, got.Login, got.Type)
	}
	if got.Spent != 3 || before != 3 {
		t.Errorf("spent %d, before called %d times", got.Spent, before)
	}
	qs := fake.Queries()
	if len(qs) != 3 || qs[0].Variables["after"] != nil || qs[1].Variables["after"] != "c100" || qs[2].Variables["after"] != "c200" {
		t.Fatalf("queries %+v", qs)
	}
	if !strings.Contains(qs[0].Query, "ownerAffiliations: [OWNER]") || !strings.Contains(qs[0].Query, "rateLimit") {
		t.Errorf("query %s", qs[0].Query)
	}
}

// 1,200 repositories stop at ten pages (1,000), with more left.
func TestOwnerReposTenPages(t *testing.T) {
	c, fake, owners := ownerClient(t)
	owners.Many("acme", 1200)
	got, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 1000 || got.Pages != 10 || !got.More || got.Total != 1200 {
		t.Fatalf("got %d repos, %d pages, more %v, total %d", len(got.Repos), got.Pages, got.More, got.Total)
	}
	if n := len(fake.Queries()); n != 10 {
		t.Errorf("%d queries", n)
	}
}

// Fewer than 100 points left: the next page is not read.
func TestOwnerReposStopsWhenLow(t *testing.T) {
	c, fake, owners := ownerClient(t)
	owners.Many("acme", 250)
	owners.Remaining(50, 1)
	got, err := c.OwnerRepos(context.Background(), "acme", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 100 || !got.Low || !got.More || got.Rate.Remaining >= OwnerReposLow {
		t.Fatalf("got %d repos, low %v, more %v, rate %+v", len(got.Repos), got.Low, got.More, got.Rate)
	}
	if n := len(fake.Queries()); n != 1 {
		t.Errorf("%d queries", n)
	}
}

func TestOwnerReposRefusals(t *testing.T) {
	c, fake, owners := ownerClient(t)
	owners.SSO("acme")
	if _, err := c.OwnerRepos(context.Background(), "acme", nil); !errors.Is(err, ErrSSO) {
		t.Errorf("sso: %v", err)
	}
	if _, err := c.OwnerRepos(context.Background(), "nobody", nil); !errors.Is(err, ErrOwnerNotFound) {
		t.Errorf("not found: %v", err)
	}
	if _, _, err := c.OneRepo(context.Background(), "acme", "api"); !errors.Is(err, ErrSSO) {
		t.Errorf("one sso: %v", err)
	}
	if _, _, err := c.OneRepo(context.Background(), "nobody", "api"); !errors.Is(err, ErrOwnerNotFound) {
		t.Errorf("one not found: %v", err)
	}
	n := len(fake.Queries())
	for _, bad := range []string{"", "-acme", "acme/x", "a b", "dependabot[bot]", strings.Repeat("a", 40)} {
		if _, err := c.OwnerRepos(context.Background(), bad, nil); !errors.Is(err, ErrNotOwner) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	for _, bad := range []string{"", ".", "..", "a/b", "x y", strings.Repeat("a", 101)} {
		if _, _, err := c.OneRepo(context.Background(), "acme", bad); !errors.Is(err, ErrNotOwner) {
			t.Errorf("name %q: %v", bad, err)
		}
	}
	if len(fake.Queries()) != n {
		t.Errorf("GitHub was asked of a bad owner or name")
	}
}

func TestOneRepo(t *testing.T) {
	c, _, owners := ownerClient(t)
	owners.Owner("acme", "Organization", fakegithub.Repo{NameWithOwner: "acme/API", Private: true, Visibility: "PRIVATE",
		Archived: true, Fork: true, DiskUsage: 1234, DefaultBranch: "trunk"})
	r, rate, err := c.OneRepo(context.Background(), "acme", "api")
	if err != nil {
		t.Fatal(err)
	}
	if r.NameWithOwner != "acme/API" || !r.Private || r.Visibility != "PRIVATE" || !r.Archived || !r.Fork || r.DiskUsage != 1234 ||
		r.DefaultBranch != "trunk" || !rate.Known {
		t.Fatalf("got %+v %+v", r, rate)
	}
}

// A disk usage that is not an integer is -1, a page with an odd cursor is the last read.
func TestOwnerReposOddAnswers(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":{"repositoryOwner":{"__typename":"User","login":"me","repositories":{"totalCount":300,
"pageInfo":{"hasNextPage":true,"endCursor":"bad cursor\n"},"nodes":[{"nameWithOwner":"me/a","diskUsage":1.5},null,{"nameWithOwner":"me/b","diskUsage":-3}]}},
"rateLimit":{"remaining":4000,"limit":5000,"cost":1,"resetAt":"2030-01-01T00:00:00Z"}}}`)
	})
	got, err := c.OwnerRepos(context.Background(), "me", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 2 || got.Repos[0].DiskUsage != -1 || got.Repos[1].DiskUsage != -1 || !got.More || got.Pages != 1 {
		t.Fatalf("got %+v", got)
	}
}

// The token is not sent where a redirect points.
func TestOwnerReposRedirectNeverLeaks(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	t.Cleanup(other.Close)
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/graphql", http.StatusTemporaryRedirect)
	})
	if _, err := c.OwnerRepos(context.Background(), "acme", nil); err == nil {
		t.Fatal("no error")
	} else if strings.Contains(err.Error(), secret) {
		t.Errorf("token in error: %v", err)
	}
	if hits.Load() != 0 {
		t.Errorf("the other host was reached")
	}
}
