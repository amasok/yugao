package github

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// OpenPullsOfHead (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 1 章).

// headsAnswer is an answer of OpenPullsOfHead of the branch feat/x with nodes, edited.
func headsAnswer(t *testing.T, nodes []any, mod func(repo, ref, prs map[string]any)) string {
	t.Helper()
	prs := map[string]any{"totalCount": len(nodes), "pageInfo": map[string]any{"hasNextPage": false}, "nodes": nodes}
	ref := map[string]any{"associatedPullRequests": prs}
	repo := map[string]any{"nameWithOwner": "Octo/Hello", "ref": ref}
	if mod != nil {
		mod(repo, ref, prs)
	}
	b, err := json.Marshal(map[string]any{
		"viewer":     map[string]any{"id": "U_me", "login": "me"},
		"rateLimit":  map[string]any{"remaining": 4999, "resetAt": "2030-01-01T00:00:00Z", "cost": 1},
		"repository": repo,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func headNode(n int, base string, mod func(m map[string]any)) map[string]any {
	m := map[string]any{
		"id": "PR_" + strings.Repeat("a", n), "number": n, "state": "OPEN", "title": "T", "headRefName": "feat/x", "baseRefName": base,
		"headRefOid": oidB, "isCrossRepository": false, "viewerDidAuthor": true, "author": map[string]any{"login": "me"},
		"commits": map[string]any{"totalCount": 1},
	}
	if mod != nil {
		mod(m)
	}
	return m
}

func headsClient(t *testing.T, answer string) (*fakegithub.Server, *Client) {
	t.Helper()
	f := fakegithub.New(t)
	f.Answer("OpenPullsOfHead", answer)
	return f, newClient(t, f.URL+"/graphql", f.Client())
}

func TestOpenPullsOfHead(t *testing.T) {
	f, c := headsClient(t, headsAnswer(t, []any{headNode(3, "main", nil), headNode(2, "dev", nil)}, nil))
	got, err := c.OpenPullsOfHead(context.Background(), "octo", "hello", "feat/x")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Complete || len(got.Pulls) != 2 || got.Pulls[0].Number != 3 || got.Pulls[1].BaseBranch != "dev" ||
		got.Pulls[0].Repo != "Octo/Hello" || got.Pulls[0].HeadOID != oidB || !got.Pulls[0].ViewerDidAuthor || got.Rate.Remaining != 4999 {
		t.Errorf("%+v", got)
	}
	// The repository's own ref is asked, by its whole name, and nothing is written.
	q := f.Queries()
	if len(q) != 1 || q[0].Variables["ref"] != "refs/heads/feat/x" || q[0].Variables["head"] != "feat/x" || strings.Contains(q[0].Query, "mutation") {
		t.Errorf("queries %+v", q)
	}
}

// Whatever keeps the list from being all of them says so.
func TestOpenPullsOfHeadComplete(t *testing.T) {
	one := []any{headNode(3, "main", nil)}
	for name, tc := range map[string]struct {
		answer   string
		complete bool
		n        int
	}{
		"no branch": {headsAnswer(t, nil, func(repo, _, _ map[string]any) { repo["ref"] = nil }), true, 0},
		"none open": {headsAnswer(t, []any{}, nil), true, 0},
		"another page": {headsAnswer(t, one, func(_, _, prs map[string]any) {
			prs["pageInfo"] = map[string]any{"hasNextPage": true}
		}), false, 1},
		"more counted than given": {headsAnswer(t, one, func(_, _, prs map[string]any) { prs["totalCount"] = 2 }), false, 1},
		"one not shown":           {headsAnswer(t, []any{nil, headNode(3, "main", nil)}, nil), false, 1},
		// What is not of the branch asked for is left out, whatever GitHub gives.
		"a fork's": {headsAnswer(t, []any{headNode(4, "main", func(m map[string]any) { m["isCrossRepository"] = true }), one[0]}, nil), true, 1},
		"another head": {headsAnswer(t, []any{headNode(4, "main", func(m map[string]any) { m["headRefName"] = "feat/X" }), one[0]},
			nil), true, 1},
	} {
		_, c := headsClient(t, tc.answer)
		got, err := c.OpenPullsOfHead(context.Background(), "octo", "hello", "feat/x")
		if err != nil || got.Complete != tc.complete || len(got.Pulls) != tc.n {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

// An answer not of its form is no list at all.
func TestOpenPullsOfHeadRefuses(t *testing.T) {
	many := make([]any, FindPage+1)
	for i := range many {
		many[i] = headNode(i+1, "main", nil)
	}
	bad := func(k string, v any) string {
		return headsAnswer(t, []any{headNode(3, "main", nil), headNode(4, "dev", func(m map[string]any) { m[k] = v })}, nil)
	}
	for name, answer := range map[string]string{
		"no repository": `{"viewer":{"id":"U_me","login":"me"},"repository":null}`,
		"no list":       headsAnswer(t, nil, func(_, ref, _ map[string]any) { ref["associatedPullRequests"] = nil }),
		"too many":      headsAnswer(t, many, nil),
		"node id":       bad("id", "PR 4"),
		"head commit":   bad("headRefOid", ""),
		"state":         bad("state", "DRAFT"),
		"base":          bad("baseRefName", "-x"),
	} {
		_, c := headsClient(t, answer)
		got, err := c.OpenPullsOfHead(context.Background(), "octo", "hello", "feat/x")
		var api *APIError
		if !errors.As(err, &api) || len(got.Pulls) != 0 || got.Complete {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	for _, in := range [][3]string{{"-octo", "hello", "feat/x"}, {"octo", "..", "feat/x"}, {"octo", "hello", "-x"}, {"octo", "hello", ""}} {
		f, c := headsClient(t, headsAnswer(t, nil, nil))
		if _, err := c.OpenPullsOfHead(context.Background(), in[0], in[1], in[2]); !errors.Is(err, ErrInvalid) || len(f.Queries()) != 0 {
			t.Errorf("%q: %v", in, err)
		}
	}
}
