package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/fakehttp"
)

func TestReviewSearchWithAndWithoutOrg(t *testing.T) {
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	o.InTeams("acme/frontend", "acme/backend")
	o.Repo("acme", "api", fakegithub.OtherPR{
		Number: 12,
		Title:  "team PR",
		Author: "bob",
		Teams:  []string{"acme/frontend"},
	})
	c, err := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
	if err != nil {
		t.Fatal(err)
	}

	direct, anyTeam, mine, org, _, err := c.ReviewSearch(context.Background(), "acme", "me", true)
	if err != nil {
		t.Fatal(err)
	}
	if !org.Found || len(org.Teams) != 2 {
		t.Fatalf("org = %+v", org)
	}
	if len(direct.Pulls) != 0 || len(anyTeam.Pulls) != 1 || len(anyTeam.Pulls[0].Requests) != 1 || anyTeam.Pulls[0].Requests[0].Slug != "acme/frontend" {
		t.Fatalf("pulls = direct:%+v any:%+v", direct, anyTeam)
	}

	_ = mine
	if _, _, _, orgNo, _, err := c.ReviewSearch(context.Background(), "acme", "me", false); err != nil || orgNo.Found {
		t.Fatalf("without org = %+v, %v", orgNo, err)
	}

	qs := fake.Queries()
	if len(qs) != 2 {
		t.Fatalf("queries = %d", len(qs))
	}
	qWith, qWithout := qs[0], qs[1]
	if !strings.Contains(qWith.Query, "$owner: String!") || !strings.Contains(qWith.Query, "$viewer: String!") ||
		!strings.Contains(qWith.Query, "org: organization(login: $owner)") ||
		!strings.Contains(qWith.Query, "any: search(type: ISSUE, first: 100, query: $any) { issueCount nodes { ...prRequests } }") ||
		!strings.Contains(qWith.Query, "direct: search(type: ISSUE, first: 100, query: $direct) { issueCount nodes { ...pr } }") ||
		qWith.Variables["owner"] != "acme" || qWith.Variables["viewer"] != "me" {
		t.Errorf("withOrg query = %s\nvars = %+v", qWith.Query, qWith.Variables)
	}
	if strings.Contains(qWithout.Query, "org:") || strings.Contains(qWithout.Query, "$owner") || strings.Contains(qWithout.Query, "$viewer") {
		t.Errorf("withoutOrg query still has org: %s", qWithout.Query)
	}
	if _, has := qWithout.Variables["owner"]; has {
		t.Errorf("withoutOrg variables has owner: %+v", qWithout.Variables)
	}
}

func TestReviewSearchOrgErrorShapes(t *testing.T) {
	ctx := context.Background()
	t.Run("path NOT_FOUND", func(t *testing.T) {
		fake := fakegithub.New(t)
		o := fake.ServeOthers("me")
		o.Personal("alice")
		c, _ := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
		_, _, _, org, _, err := c.ReviewSearch(ctx, "alice", "me", true)
		if err != nil || org.Found || org.ErrType != "NOT_FOUND" {
			t.Fatalf("org = %+v, err = %v", org, err)
		}
	})
	t.Run("path INSUFFICIENT_SCOPES", func(t *testing.T) {
		fake := fakegithub.New(t)
		o := fake.ServeOthers("me")
		o.FailOrg("acme", fakegithub.OrgErrPath, "INSUFFICIENT_SCOPES", 0)
		c, _ := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
		_, _, _, org, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		if err != nil || org.Found || org.ErrType != "INSUFFICIENT_SCOPES" {
			t.Fatalf("org = %+v, err = %v", org, err)
		}
	})
	t.Run("org.teams null with path org/teams", func(t *testing.T) {
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"org":{"teams":null}},"errors":[{"type":"FORBIDDEN","path":["org","teams"],"message":"forbidden"}]}`))
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		_, _, _, org, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		if err != nil || org.Found || org.ErrType != "FORBIDDEN" {
			t.Fatalf("org = %+v, err = %v", org, err)
		}
	})
	t.Run("no path whole error", func(t *testing.T) {
		fake := fakegithub.New(t)
		o := fake.ServeOthers("me")
		o.FailOrg("acme", fakegithub.OrgErrNoPath, "FORBIDDEN", 0)
		c, _ := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
		_, _, _, _, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		var ae *APIError
		if !errors.As(err, &ae) || !ae.Refused || ae.Type != "FORBIDDEN" || ae.Status != http.StatusOK {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("null data whole error", func(t *testing.T) {
		fake := fakegithub.New(t)
		o := fake.ServeOthers("me")
		o.FailOrg("acme", fakegithub.OrgErrNullData, "INSUFFICIENT_SCOPES", 0)
		c, _ := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
		_, _, _, _, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		var ae *APIError
		if !errors.As(err, &ae) || !ae.Refused || ae.Type != "INSUFFICIENT_SCOPES" || ae.Status != http.StatusOK {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("HTTP 500", func(t *testing.T) {
		fake := fakegithub.New(t)
		o := fake.ServeOthers("me")
		o.FailOrg("acme", fakegithub.OrgErrHTTP, "", http.StatusInternalServerError)
		c, _ := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
		_, _, _, _, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		var ae *APIError
		if !errors.As(err, &ae) || !ae.Temporary() || ae.Status != http.StatusInternalServerError {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestAttackReviewSearchBadViewerAndBounds(t *testing.T) {
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	c, _ := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
	for _, bad := range []string{"", "me[bot]", `a") { id }`, "a\nb", "-alice"} {
		if _, _, _, _, _, err := c.ReviewSearch(context.Background(), "acme", bad, true); err == nil {
			t.Errorf("bad viewer %q passed", bad)
		}
	}
	if len(fake.Queries()) != 0 {
		t.Fatalf("queries sent for bad viewers: %d", len(fake.Queries()))
	}

	// Org teams and any requests are bounded to SearchFirst / OthersRequests.
	var many []string
	for i := range 120 {
		many = append(many, fmt.Sprintf("acme/t%d", i))
	}
	o.OrgTeams("acme", many...)
	var reqs []string
	for i := range 15 {
		reqs = append(reqs, fmt.Sprintf("acme/r%d", i))
	}
	o.InTeams("acme/r0")
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: reqs})
	_, anyTeam, _, org, _, err := c.ReviewSearch(context.Background(), "acme", "me", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(org.Teams) != SearchFirst {
		t.Errorf("org teams = %d, want %d", len(org.Teams), SearchFirst)
	}
	if len(anyTeam.Pulls) != 1 || len(anyTeam.Pulls[0].Requests) != OthersRequests {
		t.Errorf("any requests = %+v", anyTeam.Pulls)
	}
}
