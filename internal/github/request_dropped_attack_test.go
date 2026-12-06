package github

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// requestAnswer serves one fixed answer to a review request: the pull request's id and
// the review requests' JSON as given.
func requestAnswer(t *testing.T, prID, requests string) *Client {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":{"requestReviews":{"pullRequest":{"id":%q%s}}}}`, prID, requests)
	})
}

func reviewerNode(typ, id string) string {
	return fmt.Sprintf(`{"requestedReviewer":{"__typename":%q,"id":%q}}`, typ, id)
}

// Only part of the list came back (totalCount over what nodes hold, as with more than
// 100 requests): who was dropped cannot be told, so nothing is missing (Sent).
func TestAttackRequestReviewsPartialListIsNotMissing(t *testing.T) {
	c := requestAnswer(t, "PR_1", `,"reviewRequests":{"totalCount":101,"nodes":[`+reviewerNode("User", "U_alice")+`]}`)
	res, err := c.RequestReviews(context.Background(), "PR_1", []string{"U_alice", "U_bob"}, nil)
	if err != nil || res.Missing != nil {
		t.Fatalf("partial list: %+v, %v", res, err)
	}
}

// The edge: totalCount equal to the nodes is the whole list, so a missing one is told.
func TestAttackRequestReviewsFullListOfHundred(t *testing.T) {
	var nodes []string
	for i := 0; i < 100; i++ {
		nodes = append(nodes, reviewerNode("User", fmt.Sprintf("U_r%d", i)))
	}
	list := `,"reviewRequests":{"totalCount":100,"nodes":[` + strings.Join(nodes, ",") + `]}`
	c := requestAnswer(t, "PR_1", list)
	res, err := c.RequestReviews(context.Background(), "PR_1", []string{"U_r5", "U_gone"}, nil)
	if err != nil || !slices.Equal(res.Missing, []string{"U_gone"}) {
		t.Fatalf("full list: %+v, %v", res, err)
	}
}

// Users first, then teams, in the order given; a team the list lacks is missing too; an
// empty list means all are.
func TestAttackRequestReviewsMissingOrderAndTeams(t *testing.T) {
	c := requestAnswer(t, "PR_1", `,"reviewRequests":{"totalCount":1,"nodes":[`+reviewerNode("User", "U_b")+`]}`)
	res, err := c.RequestReviews(context.Background(), "PR_1", []string{"U_a", "U_b", "U_c"}, []string{"T_x", "T_y"})
	if err != nil || !slices.Equal(res.Missing, []string{"U_a", "U_c", "T_x", "T_y"}) {
		t.Fatalf("missing = %+v, %v", res, err)
	}
	c = requestAnswer(t, "PR_1", `,"reviewRequests":{"totalCount":0,"nodes":[]}`)
	res, err = c.RequestReviews(context.Background(), "PR_1", nil, []string{"T_x"})
	if err != nil || !slices.Equal(res.Missing, []string{"T_x"}) {
		t.Fatalf("empty list: %+v, %v", res, err)
	}
}

// A team only, listed: sent. A node without a reviewer (a deleted account) is skipped,
// not a crash, and does not hide a missing one.
func TestAttackRequestReviewsTeamOnlyAndNullReviewer(t *testing.T) {
	c := requestAnswer(t, "PR_1", `,"reviewRequests":{"totalCount":1,"nodes":[`+reviewerNode("Team", "T_core")+`]}`)
	res, err := c.RequestReviews(context.Background(), "PR_1", nil, []string{"T_core"})
	if err != nil || res.Missing != nil || res.At.IsZero() {
		t.Fatalf("team only: %+v, %v", res, err)
	}
	c = requestAnswer(t, "PR_1", `,"reviewRequests":{"totalCount":2,"nodes":[{"requestedReviewer":null},{"requestedReviewer":{"__typename":"Mannequin"}}]}`)
	res, err = c.RequestReviews(context.Background(), "PR_1", []string{"U_a"}, nil)
	if err != nil || !slices.Equal(res.Missing, []string{"U_a"}) {
		t.Fatalf("null reviewer: %+v, %v", res, err)
	}
}

// An answer without reviewRequests, or with it null, is an error, not a Sent: it cannot
// be told whether GitHub asked.
func TestAttackRequestReviewsNoListIsError(t *testing.T) {
	for name, extra := range map[string]string{"absent": ``, "null": `,"reviewRequests":null`} {
		c := requestAnswer(t, "PR_1", extra)
		res, err := c.RequestReviews(context.Background(), "PR_1", []string{"U_a"}, nil)
		if err == nil || res.Missing != nil || !res.At.IsZero() {
			t.Errorf("%s: %+v, %v", name, res, err)
		}
	}
}

// A malformed list (nodes of the wrong type) is an error too, not a panic.
func TestAttackRequestReviewsMalformedList(t *testing.T) {
	c := requestAnswer(t, "PR_1", `,"reviewRequests":{"totalCount":"many","nodes":7}`)
	if _, err := c.RequestReviews(context.Background(), "PR_1", []string{"U_a"}, nil); err == nil {
		t.Error("a malformed list was taken")
	}
}

// The fake drops the pull request's author too, and a collaborator set empty drops every
// user but not a team.
func TestAttackRequestReviewsAuthorAndEmptyCollaborators(t *testing.T) {
	c, _, p := fakeClient(t)
	pr := p.Add(fakegithub.PR{Head: "h", Base: "main"})
	p.Collaborators()
	res, err := c.RequestReviews(context.Background(), pr.ID, []string{"U_alice"}, []string{"T_core"})
	if err != nil || !slices.Equal(res.Missing, []string{"U_alice"}) {
		t.Fatalf("empty collaborators: %+v, %v", res, err)
	}
}
