package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/fakehttp"
)

// Additional attacks on ReviewSearch query assembly, hostile inputs, and org refusal shapes.

func TestAttackReviewSearchBadOwnerAndTokenMasking(t *testing.T) {
	const secret = "gho_supersecret12345"
	fake := fakegithub.New(t)
	fake.ServeOthers("me")
	c, err := New(secret, WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
	if err != nil {
		t.Fatal(err)
	}

	badOwners := []string{
		"",
		"-acme",
		"acme[bot]",
		`acme") { id }`,
		"acme org:evil",
		"acme\x1b[2J",
		"acme\u202e",
		"acme/repo",
		strings.Repeat("a", 40),
		secret + "\x1b[31m",
	}
	for _, bad := range badOwners {
		_, _, _, _, _, err := c.ReviewSearch(context.Background(), bad, "me", true)
		if err == nil {
			t.Errorf("bad owner %q passed", bad)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("token leaked in owner error: %q", err.Error())
		}
		if strings.ContainsAny(err.Error(), "\x1b\u202e\n\r") {
			t.Errorf("unsafe control char in owner error: %q", err.Error())
		}
	}

	// Bad viewer with token embedded also masks token and sends zero queries.
	_, _, _, _, _, err = c.ReviewSearch(context.Background(), "acme", secret+"\x1b[2J", true)
	if err == nil {
		t.Fatal("bad viewer with token passed")
	}
	if strings.Contains(err.Error(), secret) || strings.ContainsAny(err.Error(), "\x1b\u202e\n\r") {
		t.Errorf("unsafe viewer error: %q", err.Error())
	}

	if len(fake.Queries()) != 0 {
		t.Fatalf("expected 0 queries sent for bad inputs, got %d", len(fake.Queries()))
	}
}

func TestAttackReviewSearchWithoutOrgIgnoresViewerAndOmitsOrgVars(t *testing.T) {
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	o.InTeams("acme/frontend")
	o.Repo("acme", "api", fakegithub.OtherPR{Number: 1, Author: "bob", Teams: []string{"acme/frontend"}})
	c, err := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
	if err != nil {
		t.Fatal(err)
	}

	// When withOrg is false, even a bot or empty viewer is accepted without embedding in query.
	for _, viewer := range []string{"", "app[bot]", "bad\nviewer"} {
		_, anyTeam, _, org, _, err := c.ReviewSearch(context.Background(), "acme", viewer, false)
		if err != nil {
			t.Fatalf("withOrg=false viewer=%q: %v", viewer, err)
		}
		if org.Found || len(anyTeam.Pulls) != 1 {
			t.Fatalf("unexpected result: org=%+v any=%+v", org, anyTeam)
		}
	}
	for _, q := range fake.Queries() {
		if strings.Contains(q.Query, "org:") || strings.Contains(q.Query, "acme") {
			t.Errorf("query leaked org or owner literal: %s", q.Query)
		}
		if _, ok := q.Variables["owner"]; ok {
			t.Errorf("owner var sent when withOrg=false: %+v", q.Variables)
		}
		if _, ok := q.Variables["viewer"]; ok {
			t.Errorf("viewer var sent when withOrg=false: %+v", q.Variables)
		}
	}
}

func TestAttackReviewSearchOddOrgNodesAndRefusalPriority(t *testing.T) {
	ctx := context.Background()

	t.Run("null elements and empty combinedSlug in org.teams.nodes", func(t *testing.T) {
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"org":{"teams":{"nodes":[null,{},{"combinedSlug":""},{"combinedSlug":"acme/ok"}]}}}}`))
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		_, _, _, org, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		if err != nil || !org.Found || len(org.Teams) != 1 || org.Teams[0] != "acme/ok" {
			t.Fatalf("org = %+v, err = %v", org, err)
		}
	})

	t.Run("HTTP 403 GraphQL FORBIDDEN without rate limit headers sets Refused", func(t *testing.T) {
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":[{"type":"FORBIDDEN","message":"Resource not accessible"}]}`))
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		_, _, _, _, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		var ae *APIError
		if !errors.As(err, &ae) || !ae.Refused || ae.Status != http.StatusForbidden || ae.Type != "FORBIDDEN" {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("pathless error alongside path error refuses whole query", func(t *testing.T) {
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"org":null},"errors":[{"type":"NOT_FOUND","path":["org"],"message":"nope"},{"type":"INSUFFICIENT_SCOPES","message":"need read:org"}]}`))
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		_, _, _, _, _, err := c.ReviewSearch(ctx, "acme", "me", true)
		var ae *APIError
		if !errors.As(err, &ae) || !ae.Refused || ae.Type != "INSUFFICIENT_SCOPES" {
			t.Fatalf("err = %v", err)
		}
	})
}
