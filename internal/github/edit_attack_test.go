package github

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A rewrite's failures say whether it may have been made (#166): a 5xx, a 429 and a 401
// are not "done"; an answer that is not the pull request rewritten is not "done" either.
func TestAttackUpdatePullRequestFailures(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "Old", Body: "b"})
	body := "new"
	for _, status := range []int{500, 502, 429, 401} {
		f.Fail("UpdatePullRequest", status, "boom")
		_, err := c.UpdatePullRequest(ctx, pr.ID, nil, &body)
		if err == nil {
			t.Fatalf("%d: no error", status)
		}
		if strings.Contains(err.Error(), body) {
			t.Errorf("%d: the body is in the error: %v", status, err)
		}
	}
	f.Clear("UpdatePullRequest")
	if got, _ := c.PullRequestText(ctx, "octo", "hello", pr.Number); got.Body != "b" {
		t.Errorf("a failed rewrite was made: %+v", got)
	}
	for _, ans := range []string{
		`{"updatePullRequest":{"pullRequest":{"id":"PR_other","title":"x","body":"y"}}}`,
		`{"updatePullRequest":{"pullRequest":{"id":"` + pr.ID + `","title":null,"body":"y"}}}`,
		`{"updatePullRequest":{"pullRequest":null}}`,
	} {
		f.Answer("UpdatePullRequest", ans)
		if _, err := c.UpdatePullRequest(ctx, pr.ID, nil, &body); err == nil {
			t.Errorf("accepted %s", ans)
		}
	}
}

// The read of a pull request's text: a title or body missing is an error (not ""), and
// a state is one of GitHub's.
func TestAttackPullRequestTextShapes(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "T", Body: "b"})
	for _, ans := range []string{
		`{"repository":{"pullRequest":{"id":"` + pr.ID + `","state":"OPEN","merged":false,"title":"T","body":null}}}`,
		`{"repository":{"pullRequest":{"id":"` + pr.ID + `","state":"OPEN","merged":false,"title":null,"body":"b"}}}`,
		`{"repository":{"pullRequest":{"id":"not a node id!","state":"OPEN","merged":false,"title":"T","body":"b"}}}`,
		`{"repository":"x"}`,
	} {
		f.Answer("PullRequestText", ans)
		if got, err := c.PullRequestText(ctx, "octo", "hello", pr.Number); err == nil {
			t.Errorf("accepted %s as %+v", ans, got)
		}
	}
	f.Fail("PullRequestText", 502, "bad gateway")
	if got, err := c.PullRequestText(ctx, "octo", "hello", pr.Number); err == nil || got.Found {
		t.Errorf("a 502 = %+v %v", got, err)
	}
	f.Clear("PullRequestText")
	f.Answer("PullRequestText", `{"repository":{"pullRequest":{"id":"`+pr.ID+`","state":"WEIRD","merged":true,"title":"T","body":"b"}}}`)
	if got, err := c.PullRequestText(ctx, "octo", "hello", pr.Number); err != nil || got.State != "MERGED" {
		t.Errorf("merged = %+v %v", got, err)
	}
	f.Answer("PullRequestText", `{"repository":{"pullRequest":{"id":"`+pr.ID+`","state":"WEIRD","merged":false,"title":"T","body":"b"}}}`)
	if got, err := c.PullRequestText(ctx, "octo", "hello", pr.Number); err != nil || got.State != "UNKNOWN" {
		t.Errorf("weird = %+v %v", got, err)
	}
	f.Clear("PullRequestText")
	n := len(f.Queries())
	for _, o := range []string{"", "a b", "../x"} {
		if _, err := c.PullRequestText(ctx, o, "hello", 1); err == nil {
			t.Errorf("owner %q accepted", o)
		}
	}
	if _, err := c.PullRequestText(ctx, "octo", "hello", 0); err == nil {
		t.Error("number 0 accepted")
	}
	if len(f.Queries()) != n {
		t.Error("an invalid read reached GitHub")
	}
}
