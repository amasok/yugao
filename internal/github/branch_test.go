package github

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The read of a merged pull request's branch and its deletion (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4 章).
func TestHeadBranchAndDelete(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	head := strings.Repeat("a", 40)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "MERGED"})
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = head })

	want := BranchState{Found: true, State: "MERGED", HeadOID: head, HeadRef: "feat/x", BaseRef: "main", BaseRepo: "octo/hello",
		RepoID: p.RepoID(), DefaultBranch: "main", There: true, OID: head, Date: githubDate}
	got, err := c.HeadBranch(ctx, pr.ID, "feat/x")
	if err != nil || got != want {
		t.Fatalf("branch = %+v %v, want %+v", got, err, want)
	}
	// At another commit GitHub refuses it: the deletion names the commit.
	if _, err := c.DeleteBranch(ctx, p.RepoID(), "feat/x", strings.Repeat("b", 40)); DeliveryOf(err) != Refused || IsProtected(err) {
		t.Fatalf("deleted at another commit: %v", err)
	}
	if _, err := c.DeleteBranch(ctx, p.RepoID(), "feat/x", head); err != nil {
		t.Fatal(err)
	}
	ds := p.Deletions()
	if len(ds) != 2 || ds[1] != (fakegithub.Deletion{RepoID: p.RepoID(), Ref: "refs/heads/feat/x", BeforeOID: head, AfterOID: strings.Repeat("0", 40)}) {
		t.Fatalf("deletions = %+v", ds)
	}
	if got, err = c.HeadBranch(ctx, pr.ID, "feat/x"); err != nil || got.There || got.OID != "" {
		t.Errorf("after the deletion: %+v %v", got, err)
	}
	for _, q := range f.Queries() {
		if q.Operation == "DeleteBranch" && (!strings.Contains(q.Query, "beforeOid: $at") || strings.Contains(q.Query, head)) {
			t.Errorf("the mutation: %s", q.Query)
		}
	}
}

func TestHeadBranchKeepers(t *testing.T) {
	head := strings.Repeat("a", 40)
	for name, tc := range map[string]struct {
		edit func(p *fakegithub.Pulls, r *fakegithub.ReviewData)
		add  *fakegithub.PR
		is   func(BranchState) bool
	}{
		"fork": {func(_ *fakegithub.Pulls, r *fakegithub.ReviewData) { r.HeadRepo = "other/hello" }, nil,
			func(s BranchState) bool { return s.CrossRepository }},
		"protected": {func(_ *fakegithub.Pulls, r *fakegithub.ReviewData) { r.Branch.Protected = true }, nil,
			func(s BranchState) bool { return s.Protected }},
		"ruleset": {func(_ *fakegithub.Pulls, r *fakegithub.ReviewData) { r.Branch.NoDeletions = true }, nil,
			func(s BranchState) bool { return s.Protected }},
		"auto": {func(_ *fakegithub.Pulls, r *fakegithub.ReviewData) { r.Branch.AutoDelete = true }, nil,
			func(s BranchState) bool { return s.DeleteOnMerge }},
		"to the parent": {func(_ *fakegithub.Pulls, r *fakegithub.ReviewData) { r.Branch.Upstream = true }, nil,
			func(s BranchState) bool { return s.OtherPulls }},
		"base of another":   {nil, &fakegithub.PR{Head: "feat/y", Base: "feat/x"}, func(s BranchState) bool { return s.OtherPulls }},
		"head of another":   {nil, &fakegithub.PR{Head: "feat/x", Base: "dev"}, func(s BranchState) bool { return s.OtherPulls }},
		"another, closed":   {nil, &fakegithub.PR{Head: "feat/x", Base: "dev", State: "CLOSED"}, func(s BranchState) bool { return !s.OtherPulls }},
		"another's nothing": {nil, &fakegithub.PR{Head: "feat/y", Base: "main"}, func(s BranchState) bool { return !s.OtherPulls }},
	} {
		_, p, c := fakePulls(t)
		pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "MERGED"})
		p.EditReview(pr.Number, func(r *fakegithub.ReviewData) {
			r.HeadOID = head
			if tc.edit != nil {
				tc.edit(p, r)
			}
		})
		if tc.add != nil {
			p.Add(*tc.add)
		}
		got, err := c.HeadBranch(context.Background(), pr.ID, "feat/x")
		if err != nil || !tc.is(got) {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

// What GitHub does not say, or not of its form, is taken the way that keeps the branch.
func TestHeadBranchNotSaid(t *testing.T) {
	f, _, c := fakePulls(t)
	ctx := context.Background()
	const node = `{"node":{"__typename":"PullRequest","id":"PR_1","state":"MERGED","merged":true`
	f.Answer("HeadBranch", node+`}}`)
	if s, err := c.HeadBranch(ctx, "PR_1", "feat/x"); err != nil || !s.CrossRepository || s.DefaultBranch != "" || s.HeadOID != "" {
		t.Errorf("bare = %+v %v", s, err)
	}
	f.Answer("HeadBranch", node+`,"isCrossRepository":false,"headRefOid":"zz","headRefName":"../x","baseRepository":{"id":"R_1",`+
		`"nameWithOwner":"a/b/c","ref":{"target":{"oid":"\u001b[31m"}}}}}`)
	if s, err := c.HeadBranch(ctx, "PR_1", "feat/x"); err != nil || !s.There || !s.Protected || !s.OtherPulls || s.OID != "" || s.HeadOID != "" ||
		s.HeadRef != "" || s.BaseRepo != "" || s.RepoID != "" {
		t.Errorf("not of their form = %+v %v", s, err)
	}
	// A rule that is null, and a list of the branch's pull requests cut short.
	const rest = `,"isCrossRepository":false,"baseRepository":{"id":"R_1","nameWithOwner":"a/b","based":{"totalCount":0},` +
		`"from":{"totalCount":0,"nodes":[]},"ref":{"rules":{"totalCount":1,"nodes":[%s]},"associatedPullRequests":{"totalCount":%d,"nodes":[]}}}}}`
	for _, a := range []struct {
		rule            string
		pulls           int
		protected, used bool
	}{{`{"type":"CREATION"}`, 0, false, false}, {`null`, 0, true, false}, {`{"type":"CREATION"}`, 1, false, true}} {
		f.Answer("HeadBranch", node+fmt.Sprintf(rest, a.rule, a.pulls))
		if s, err := c.HeadBranch(ctx, "PR_1", "feat/x"); err != nil || s.Protected != a.protected || s.OtherPulls != a.used {
			t.Errorf("%+v = %+v %v", a, s, err)
		}
	}
	f.Answer("HeadBranch", `{"node":{"__typename":"Issue","id":"PR_1"}}`)
	if s, err := c.HeadBranch(ctx, "PR_1", "feat/x"); err != nil || s.Found {
		t.Errorf("an issue = %+v %v", s, err)
	}
	if _, err := c.HeadBranch(ctx, "PR_1", "-x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("a bad branch: %v", err)
	}
	oid := strings.Repeat("a", 40)
	for _, b := range []struct{ repo, branch, oid string }{{"", "x", oid}, {"R_1", "", oid}, {"R_1", "a..b", oid}, {"R_1", "x", "abc"},
		{"R_1", "x", strings.Repeat("0", 40)}} {
		if _, err := c.DeleteBranch(ctx, b.repo, b.branch, b.oid); !errors.Is(err, ErrInvalid) {
			t.Errorf("delete %+v = %v", b, err)
		}
	}
}
