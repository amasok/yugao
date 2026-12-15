package github

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// PullRequestForLink (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 4.1).

func linkAnswer(t *testing.T, mod func(d, repo, pr map[string]any)) string {
	t.Helper()
	pr := map[string]any{
		"id": "PR_7", "number": 7, "state": "OPEN", "title": "Fix the cache", "headRefName": "feat/x", "baseRefName": "main",
		"headRefOid": oidB, "isCrossRepository": false, "viewerDidAuthor": true, "author": map[string]any{"login": "me"},
		"commits": map[string]any{"totalCount": 3},
	}
	repo := map[string]any{"nameWithOwner": "Octo/Hello", "pullRequest": pr}
	d := map[string]any{
		"viewer":     map[string]any{"id": "U_me", "login": "me"},
		"rateLimit":  map[string]any{"remaining": 4999, "resetAt": "2030-01-01T00:00:00Z", "cost": 1},
		"repository": repo,
	}
	if mod != nil {
		mod(d, repo, pr)
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func linkClient(t *testing.T, answer string) (*fakegithub.Server, *Client) {
	t.Helper()
	f := fakegithub.New(t)
	f.Answer("LinkPR", answer)
	return f, newClient(t, f.URL+"/graphql", f.Client())
}

func TestPullRequestForLink(t *testing.T) {
	f, c := linkClient(t, linkAnswer(t, nil))
	got, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.ViewerID != "U_me" || got.ViewerLogin != "me" || got.Repo != "Octo/Hello" || got.Number != 7 || got.NodeID != "PR_7" ||
		got.State != "OPEN" || got.Title != "Fix the cache" || got.HeadBranch != "feat/x" || got.BaseBranch != "main" ||
		got.HeadOID != oidB || got.CrossRepository || !got.ViewerDidAuthor || got.AuthorLogin != "me" || got.Commits != 3 ||
		!got.Rate.Known || got.Rate.Remaining != 4999 {
		t.Errorf("%+v", got)
	}
	q := f.Queries()
	if len(q) != 1 || q[0].Operation != "LinkPR" || q[0].Variables["o"] != "octo" || q[0].Variables["n"] != "hello" ||
		q[0].Variables["num"] != float64(7) {
		t.Fatalf("queries %+v", q)
	}
	// Only reads: no mutation, and the commits are counted, not read.
	if strings.Contains(q[0].Query, "mutation") || strings.Contains(q[0].Query, "nodes") {
		t.Errorf("query %s", q[0].Query)
	}
}

// Every value not of its form is refused (design-ui.md 6 章「GitHub の読み」).
func TestPullRequestForLinkRefusesForms(t *testing.T) {
	for name, mod := range map[string]func(d, repo, pr map[string]any){
		"node id":         func(_, _, pr map[string]any) { pr["id"] = "PR 7" },
		"empty node id":   func(_, _, pr map[string]any) { pr["id"] = "" },
		"number":          func(_, _, pr map[string]any) { pr["number"] = 8 },
		"state":           func(_, _, pr map[string]any) { pr["state"] = "DRAFT" },
		"head option":     func(_, _, pr map[string]any) { pr["headRefName"] = "-x" },
		"head control":    func(_, _, pr map[string]any) { pr["headRefName"] = "a\x1bb" },
		"head dotdot":     func(_, _, pr map[string]any) { pr["headRefName"] = "a..b" },
		"base empty":      func(_, _, pr map[string]any) { pr["baseRefName"] = "" },
		"base colon":      func(_, _, pr map[string]any) { pr["baseRefName"] = "a:b" },
		"oid short":       func(_, _, pr map[string]any) { pr["headRefOid"] = "abc" },
		"oid upper":       func(_, _, pr map[string]any) { pr["headRefOid"] = strings.ToUpper(oidB) },
		"author":          func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": "a b"} },
		"author long":     func(_, _, pr map[string]any) { pr["author"] = map[string]any{"login": strings.Repeat("a", 40)} },
		"commits":         func(_, _, pr map[string]any) { pr["commits"] = map[string]any{"totalCount": -1} },
		"repository":      func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo" },
		"repository dots": func(_, repo, _ map[string]any) { repo["nameWithOwner"] = "octo/.." },
		"viewer id":       func(d, _, _ map[string]any) { d["viewer"] = map[string]any{"id": "U me", "login": "me"} },
		"viewer login":    func(d, _, _ map[string]any) { d["viewer"] = map[string]any{"id": "U_me", "login": "-me"} },
		"no viewer":       func(d, _, _ map[string]any) { delete(d, "viewer") },
	} {
		_, c := linkClient(t, linkAnswer(t, mod))
		_, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7)
		var api *APIError
		if !errors.As(err, &api) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPullRequestForLinkTitle(t *testing.T) {
	_, c := linkClient(t, linkAnswer(t, func(_, _, pr map[string]any) {
		pr["title"] = "a\x1b]8;;https://x\x07b\nc‮" + strings.Repeat("題", 300)
	}))
	got, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7)
	if err != nil {
		t.Fatal(err)
	}
	if !termsafe.Safe(got.Title) || strings.ContainsAny(got.Title, "\n\x1b\x07‮") {
		t.Errorf("title %q", got.Title)
	}
	if n := len([]rune(got.Title)); n != MaxTitle {
		t.Errorf("title of %d characters", n)
	}
	// A deleted author is no author.
	_, c = linkClient(t, linkAnswer(t, func(_, _, pr map[string]any) { pr["author"] = nil }))
	if got, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7); err != nil || got.AuthorLogin != "" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestPullRequestForLinkNotFound(t *testing.T) {
	_, c := linkClient(t, linkAnswer(t, func(_, repo, _ map[string]any) { repo["pullRequest"] = nil }))
	if _, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7); !errors.Is(err, ErrNoPullRequest) {
		t.Errorf("%v", err)
	}
	_, c = linkClient(t, linkAnswer(t, func(d, _, _ map[string]any) { d["repository"] = nil }))
	if _, err := c.PullRequestForLink(context.Background(), "octo", "hello", 7); !errors.Is(err, ErrNoPullRequest) {
		t.Errorf("no repository: %v", err)
	}
	for _, in := range []struct {
		owner, name string
		number      int
	}{{"octo", "hello", 0}, {"octo", "hello", 1_000_000_001}, {"-octo", "hello", 1}, {"octo", "..", 1}} {
		f, c := linkClient(t, linkAnswer(t, nil))
		if _, err := c.PullRequestForLink(context.Background(), in.owner, in.name, in.number); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
		if len(f.Queries()) != 0 {
			t.Errorf("%+v asked GitHub", in)
		}
	}
}

// The fake's state answers LinkPR: the author, the head's oid, the state, a fork and the
// number of commits change as a test sets them.
func TestPullRequestForLinkFromFake(t *testing.T) {
	f := fakegithub.New(t)
	pulls := f.ServePulls("octo", "hello")
	pr := pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "t"})
	pulls.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID, r.Commits = oidA, 2 })
	c := newClient(t, f.URL+"/graphql", f.Client())
	read := func() LinkPull {
		t.Helper()
		got, err := c.PullRequestForLink(context.Background(), "octo", "hello", pr.Number)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); !got.ViewerDidAuthor || got.AuthorLogin != "me" || got.HeadOID != oidA || got.Commits != 2 ||
		got.CrossRepository || got.State != "OPEN" || got.NodeID != pr.ID {
		t.Errorf("%+v", got)
	}
	pulls.SetAuthor(pr.Number, "octocat")
	pulls.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID, r.Commits = oidB, 1001 })
	pulls.SetState(pr.Number, "CLOSED")
	pulls.SetCross(pr.Number, true)
	if got := read(); got.ViewerDidAuthor || got.AuthorLogin != "octocat" || got.HeadOID != oidB || got.Commits != 1001 ||
		!got.CrossRepository || got.State != "CLOSED" {
		t.Errorf("%+v", got)
	}
	pulls.SetAuthor(pr.Number, "me")
	pulls.SetViewer("U_other", "other")
	if got := read(); got.ViewerDidAuthor || got.ViewerID != "U_other" {
		t.Errorf("another viewer: %+v", got)
	}
	if _, err := c.PullRequestForLink(context.Background(), "octo", "hello", 99); !errors.Is(err, ErrNoPullRequest) {
		t.Errorf("a pull request not there: %v", err)
	}
}
