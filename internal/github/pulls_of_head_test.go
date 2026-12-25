package github

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The pull requests whose head is a branch, and where the branch is now: what the merge's
// guard asks (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章, tasks 6.4). It reads only.
func TestPullRequestsOfHead(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)

	// No pull request from the branch.
	got, err := c.PullRequestsOfHead(ctx, "octo", "hello", "feat/x")
	if err != nil || len(got.Pulls) != 0 || got.BranchOID != "" {
		t.Fatalf("none: %+v %v", got, err)
	}
	merged := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "MERGED"})
	p.EditReview(merged.Number, func(r *fakegithub.ReviewData) { r.HeadOID = a })
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "CLOSED"})
	p.Add(fakegithub.PR{Head: "feat/other", Base: "main"})
	fork := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Cross: true})
	open := p.Add(fakegithub.PR{Head: "feat/x", Base: "develop"})
	p.EditReview(open.Number, func(r *fakegithub.ReviewData) { r.HeadOID = b })

	got, err = c.PullRequestsOfHead(ctx, "octo", "hello", "feat/x")
	want := HeadPulls{BranchOID: b, Pulls: []HeadPull{
		{Number: open.Number, State: "OPEN", Base: "develop", HeadOID: b},
		{Number: merged.Number, State: "MERGED", Base: "main", HeadOID: a},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v %v\nwant %+v (the fork's #%d and the closed one left out)", got, err, want, fork.Number)
	}
	// The branch moved on after the newest pull request's head.
	p.SetBranchHead("feat/x", a)
	if got, err = c.PullRequestsOfHead(ctx, "octo", "hello", "feat/x"); err != nil || got.BranchOID != a {
		t.Errorf("moved: %+v %v", got, err)
	}
	// Deleted: the pull requests are asked of the branch, and there is none.
	p.SetBranchHead("feat/x", "")
	if got, err = c.PullRequestsOfHead(ctx, "octo", "hello", "feat/x"); err != nil || got.BranchOID != "" || len(got.Pulls) != 0 {
		t.Errorf("deleted: %+v %v", got, err)
	}
	// Only a query: no mutation, and the branch goes as a variable, never in the text.
	for _, q := range f.Queries() {
		if q.Operation != "PullRequestsOfHead" {
			continue
		}
		if strings.Contains(q.Query, "mutation") || strings.Contains(q.Query, "feat/x") || q.Variables["ref"] != "refs/heads/feat/x" || q.Variables["head"] != "feat/x" {
			t.Errorf("the query: %s %v", q.Query, q.Variables)
		}
	}
	// Names that are not a repository's or a branch's are not sent.
	n := len(f.Queries())
	for _, bad := range [][3]string{{"octo", "hello", "feat/x y"}, {"octo", "hello", "-x"}, {"octo", "hello", ""}, {"oc to", "hello", "main"}, {"octo", "..", "main"}} {
		if _, err := c.PullRequestsOfHead(ctx, bad[0], bad[1], bad[2]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(f.Queries()) != n {
		t.Error("a name that is not of its form was sent")
	}
}

// An answer that is not of the form asked for is an error, not a list to trust.
func TestPullRequestsOfHeadBadAnswers(t *testing.T) {
	a := strings.Repeat("a", 40)
	node := func(over map[string]any) map[string]any {
		n := map[string]any{"number": 7, "state": "OPEN", "baseRefName": "main", "headRefName": "feat/x", "headRefOid": a, "isCrossRepository": false}
		for k, v := range over {
			n[k] = v
		}
		return n
	}
	answer := func(target any, nodes ...any) map[string]any {
		return map[string]any{"repository": map[string]any{"ref": map[string]any{"target": target, "associatedPullRequests": map[string]any{"nodes": nodes}}}}
	}
	many := make([]any, FindPage+1)
	for i := range many {
		many[i] = node(map[string]any{"number": i + 1})
	}
	for name, tc := range map[string]struct {
		data map[string]any
		ok   func(HeadPulls) bool
	}{
		"no repository":                   {map[string]any{"repository": nil}, nil},
		"a ref without its pull requests": {map[string]any{"repository": map[string]any{"ref": map[string]any{"target": nil}}}, nil},
		"the branch is not there": {map[string]any{"repository": map[string]any{"ref": nil}},
			func(h HeadPulls) bool { return len(h.Pulls) == 0 && h.BranchOID == "" }},
		"a number of zero": {answer(nil, node(map[string]any{"number": 0})), nil},
		"a closed one":     {answer(nil, node(map[string]any{"state": "CLOSED"})), nil},
		"a bad base":       {answer(nil, node(map[string]any{"baseRefName": "ma in"})), nil},
		"too many":         {answer(nil, many...), nil},
		"another head, a fork's and a null are left out": {answer(nil, node(map[string]any{"headRefName": "feat/y"}), node(map[string]any{"isCrossRepository": true}), nil),
			func(h HeadPulls) bool { return len(h.Pulls) == 0 }},
		"object ids not of their form are told as none": {answer(map[string]any{"oid": "\x1b[2Jzz"}, node(map[string]any{"headRefOid": "$(id)"})),
			func(h HeadPulls) bool { return h.BranchOID == "" && len(h.Pulls) == 1 && h.Pulls[0].HeadOID == "" }},
	} {
		f, _, c := fakePulls(t)
		tc.data["rateLimit"] = map[string]any{"remaining": 4999, "resetAt": "2031-05-05T13:00:00Z", "cost": 1}
		raw, err := json.Marshal(tc.data)
		if err != nil {
			t.Fatal(err)
		}
		f.Answer("PullRequestsOfHead", string(raw))
		got, err := c.PullRequestsOfHead(context.Background(), "octo", "hello", "feat/x")
		if tc.ok == nil {
			var api *APIError
			if !errors.As(err, &api) {
				t.Errorf("%s: %+v %v, want an error", name, got, err)
			}
			continue
		}
		if err != nil || !tc.ok(got) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}
