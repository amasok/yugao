package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/fakehttp"
)

// Attacks on reading the viewer's own PRs in ReviewSearch and OpenPullsOf
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 1, 2.1, 6).

func TestAttackReviewSearchMineQueryAndVars(t *testing.T) {
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	o.Repo("acme", "api", fakegithub.OtherPR{
		Number: 12, Title: "My PR", Author: "me", Head: "feat/x", Base: "main", Draft: true,
	})
	c, err := New("gho_test", WithEndpoint(fake.URL+"/graphql"), WithHTTPClient(fake.Client()))
	if err != nil {
		t.Fatal(err)
	}

	_, _, mine, _, _, err := c.ReviewSearch(context.Background(), "acme", "me", true)
	if err != nil {
		t.Fatal(err)
	}
	if mine.Count != 1 || len(mine.Pulls) != 1 {
		t.Fatalf("mine = %+v", mine)
	}
	p := mine.Pulls[0]
	if p.Number != 12 || p.HeadRefName != "feat/x" || p.BaseRefName != "main" || p.IsCrossRepository || !p.IsDraft {
		t.Fatalf("mine pull = %+v", p)
	}
	qs := fake.Queries()
	if len(qs) != 1 {
		t.Fatalf("queries = %d, want 1", len(qs))
	}
	q := qs[0]
	if !strings.Contains(q.Query, "mine: search(type: ISSUE, first: 100, query: $mine)") {
		t.Errorf("query missing mine search alias: %s", q.Query)
	}
	if strings.Contains(q.Query, "acme") || strings.Contains(q.Query, "mutation") {
		t.Errorf("query leaked owner or mutation: %s", q.Query)
	}
	if got, _ := q.Variables["mine"].(string); got != "is:pr is:open author:@me user:acme sort:updated-desc" {
		t.Errorf("mine var = %q", got)
	}
}

func TestAttackReviewSearchMineOddResponses(t *testing.T) {
	ctx := context.Background()

	t.Run("mine error isolates from direct and any", func(t *testing.T) {
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"data":{
					"direct":{"issueCount":1,"nodes":[{"number":1,"title":"d","author":{"login":"alice"},"repository":{"nameWithOwner":"acme/api"}}]},
					"any":{"issueCount":1,"nodes":[{"number":2,"title":"a","author":{"login":"bob"},"repository":{"nameWithOwner":"acme/api"}}]},
					"mine":null
				},
				"errors":[{"type":"FORBIDDEN","path":["mine"],"message":"mine blocked"}]
			}`)
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		direct, anyTeam, mine, _, _, err := c.ReviewSearch(ctx, "acme", "me", false)
		if err != nil {
			t.Fatal(err)
		}
		if direct.Err != "" || len(direct.Pulls) != 1 {
			t.Errorf("direct affected: %+v", direct)
		}
		if anyTeam.Err != "" || len(anyTeam.Pulls) != 1 {
			t.Errorf("any affected: %+v", anyTeam)
		}
		if mine.Err == "" || !mine.Scopes || len(mine.Pulls) != 0 {
			t.Errorf("mine = %+v", mine)
		}
	})

	t.Run("mine odd nodes, non-PR issues, negative count, over SearchFirst", func(t *testing.T) {
		var nodes []map[string]any
		// Non-PR node (number 0 and no repository) + null node.
		nodes = append(nodes, nil, map[string]any{"number": 0, "title": "issue"})
		for i := 1; i <= SearchFirst+20; i++ {
			nodes = append(nodes, map[string]any{
				"number":            i,
				"title":             fmt.Sprintf("pr-%d", i),
				"headRefName":       fmt.Sprintf("b-%d", i),
				"baseRefName":       "main",
				"isCrossRepository": i%2 == 0,
				"author":            map[string]any{"login": "me"},
				"repository":        map[string]any{"nameWithOwner": "acme/api"},
			})
		}
		b, _ := json.Marshal(map[string]any{
			"data": map[string]any{
				"direct": map[string]any{"issueCount": 0, "nodes": []any{}},
				"any":    map[string]any{"issueCount": 0, "nodes": []any{}},
				"mine":   map[string]any{"issueCount": SearchFirst + 20, "nodes": nodes},
			},
		})
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(b)
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		_, _, mine, _, _, err := c.ReviewSearch(ctx, "acme", "me", false)
		if err != nil {
			t.Fatal(err)
		}
		// Loop caps at SearchFirst (100) raw nodes (including the 2 skipped nodes -> 98 PRs).
		if len(mine.Pulls) > SearchFirst {
			t.Errorf("pulls = %d, want <= %d", len(mine.Pulls), SearchFirst)
		}
		if mine.Count != SearchFirst+20 {
			t.Errorf("count = %d", mine.Count)
		}
	})

	t.Run("mine wrong JSON type falls back cleanly without panic", func(t *testing.T) {
		srv := fakehttp.New(t)
		srv.Handle("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":{"direct":{"issueCount":0,"nodes":[]},"any":{"issueCount":0,"nodes":[]},"mine":"not-an-object"}}`)
		})
		c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
		_, _, mine, _, _, err := c.ReviewSearch(ctx, "acme", "me", false)
		if err != nil {
			t.Fatal(err)
		}
		if mine.Err == "" || len(mine.Pulls) != 0 {
			t.Errorf("mine = %+v", mine)
		}
	})
}

func TestAttackOpenPullsOfMineFieldsAndTypeMismatch(t *testing.T) {
	srv := fakehttp.New(t)
	srv.Handle("POST /graphql", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":{"r0":{"nameWithOwner":"acme/api","pullRequests":{"totalCount":2,"nodes":[
			{"number":1,"title":"ok","headRefName":"feat/a","baseRefName":"main","isCrossRepository":true,"author":{"login":"me"}},
			{"number":2,"title":"bad-cross","headRefName":"feat/b","baseRefName":"main","isCrossRepository":"yes","author":{"login":"me"}}
		]}}}}`)
	})
	c, _ := New("gho_test", WithEndpoint(srv.URL+"/graphql"), WithHTTPClient(srv.Client()))
	got, err := c.OpenPullsOf(context.Background(), []RepoName{{Owner: "acme", Name: "api"}})
	if err != nil {
		t.Fatal(err)
	}
	// Type mismatch inside r0 makes r0 unmarshal fail safely as an error for r0 alone.
	if got.Repos[0] != nil || got.Errs[0] == "" {
		t.Errorf("expected r0 error on malformed node type, got repos=%+v errs=%+v", got.Repos, got.Errs)
	}
}
