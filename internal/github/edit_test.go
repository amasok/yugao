package github

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The read of a pull request's title and body, and their rewrite with only the fields
// given (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 6 章).
func TestPullRequestTextAndUpdate(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "Old", Body: "body\r\n"})

	got, err := c.PullRequestText(ctx, "octo", "hello", pr.Number)
	if err != nil {
		t.Fatal(err)
	}
	want := PRText{Found: true, ID: pr.ID, State: "OPEN", Title: "Old", Body: "body\r\n", Date: githubDate, BaseBranch: "main"}
	if got != want {
		t.Fatalf("text = %+v, want %+v", got, want)
	}
	if got, err := c.PullRequestText(ctx, "octo", "hello", 99); err != nil || got.Found {
		t.Fatalf("a pull request not there = %+v %v", got, err)
	}

	// The body only: the title is not in the input at all.
	body := "new body"
	up, err := c.UpdatePullRequest(ctx, pr.ID, nil, &body)
	if err != nil || up.ID != pr.ID || up.Title != "Old" || up.Body != body || !up.Date.Equal(githubDate) {
		t.Fatalf("update = %+v %v", up, err)
	}
	title := "New"
	if up, err = c.UpdatePullRequest(ctx, pr.ID, &title, nil); err != nil || up.Title != "New" || up.Body != body {
		t.Fatalf("update of the title = %+v %v", up, err)
	}
	us := p.Updates()
	if len(us) != 2 || us[0].Title != nil || us[0].Body == nil || *us[0].Body != body || us[1].Body != nil || *us[1].Title != "New" {
		t.Fatalf("updates = %+v", us)
	}
	for _, q := range f.Queries() {
		if q.Operation != "UpdatePullRequest" {
			continue
		}
		if strings.Contains(q.Query, body) || strings.Contains(q.Query, title) {
			t.Errorf("the mutation does not take the values as variables: %s", q.Query)
		}
		if _, ok := q.Variables["t"]; ok != strings.Contains(q.Query, "title: $t") {
			t.Errorf("a title in the variables but not in the input, or the other way: %s %v", q.Query, q.Variables)
		}
		if _, ok := q.Variables["b"]; ok != strings.Contains(q.Query, "body: $b") {
			t.Errorf("a body in the variables but not in the input, or the other way: %s %v", q.Query, q.Variables)
		}
	}

	// Nothing to send, a title GitHub does not take, a body too large: refused here.
	bad := "a\nb"
	long := strings.Repeat("x", MaxBody+1)
	for _, tc := range []struct {
		name        string
		id          string
		title, body *string
	}{
		{"nothing", pr.ID, nil, nil},
		{"title of two lines", pr.ID, &bad, nil},
		{"body too large", pr.ID, nil, &long},
		{"bad id", "x y", &title, nil},
	} {
		if _, err := c.UpdatePullRequest(ctx, tc.id, tc.title, tc.body); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if n := len(p.Updates()); n != 2 {
		t.Errorf("%d updates reached GitHub", n)
	}
}

// An answer lost after the rewrite was made may have made it (Unknown); a pull request
// not there is GitHub's refusal.
func TestUpdatePullRequestDelivery(t *testing.T) {
	f, p, c := fakePulls(t)
	ctx := context.Background()
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "Old", Body: "b"})
	body := "new"
	f.CutAfter("UpdatePullRequest", 1)
	if _, err := c.UpdatePullRequest(ctx, pr.ID, nil, &body); DeliveryOf(err) != Unknown {
		t.Fatalf("a lost answer = %v (%v)", err, DeliveryOf(err))
	}
	if got, _ := c.PullRequestText(ctx, "octo", "hello", pr.Number); got.Body != body {
		t.Fatalf("the rewrite was not made: %+v", got)
	}
	if _, err := c.UpdatePullRequest(ctx, "PR_nope", nil, &body); DeliveryOf(err) != Refused {
		t.Fatalf("a pull request not there = %v", err)
	}
	// An error of no type in an answer of 200 may have made it.
	f.Answer("UpdatePullRequest", `{"updatePullRequest":null}`)
	if _, err := c.UpdatePullRequest(ctx, pr.ID, nil, &body); DeliveryOf(err) == Refused {
		t.Fatalf("an answer without a result = %v", err)
	}
}
