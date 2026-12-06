package github

import (
	"context"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// GitHub takes a request for a user who is not a collaborator (or the pull request's
// author) without an error and drops them (#40): RequestReviews says who is missing.
func TestRequestReviewsMissing(t *testing.T) {
	c, _, p := fakeClient(t)
	pr := p.Add(fakegithub.PR{Head: "h", Base: "main"})
	p.Collaborators("alice")
	ctx := context.Background()

	res, err := c.RequestReviews(ctx, pr.ID, []string{"U_alice", "U_bob", "U_me"}, []string{"T_core"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"U_bob", "U_me"}; !slices.Equal(res.Missing, want) {
		t.Errorf("missing = %v, want %v", res.Missing, want)
	}
	if res.At.IsZero() {
		t.Error("no date")
	}

	// Everyone in: nothing missing (alice asked already stays, union).
	res, err = c.RequestReviews(ctx, pr.ID, []string{"U_alice"}, []string{"T_core"})
	if err != nil || res.Missing != nil {
		t.Errorf("all asked: %+v, %v", res, err)
	}

	// An answer without the list is not of the expected form.
	p.OmitRequestList(true)
	if _, err := c.RequestReviews(ctx, pr.ID, []string{"U_alice"}, nil); err == nil {
		t.Error("an answer without reviewRequests was taken")
	}
}
