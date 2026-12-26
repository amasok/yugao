package ghsync

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What did not reach GitHub, told apart (openspec/changes/archive/2026-12-26-send-all design-approve.md 4.2).

// The git remote not reached is not GitHub's API not reached.
func TestGitReportRemoteAway(t *testing.T) {
	t.Parallel()
	if r := gitReport(&gitrepo.PushError{NotReached: true}); r.Outcome != outbox.NotSent || !r.RemoteAway {
		t.Errorf("not reached = %+v", r)
	}
	if r := gitReport(gitrepo.ErrNotTheRepository); r.Outcome != outbox.Refused || r.RemoteAway {
		t.Errorf("another repository = %+v", r)
	}
}

// The token refused: nothing was sent, and what was approved waits for the login instead of
// failing, whichever operation meets it.
func TestTokenRefusedWaits(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	s := New(nil, WithClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(srv.URL+"/graphql"), github.WithHTTPClient(srv.Client()))
	}))
	s.gap = 0
	edit := vf(t, editOp(fakegithub.PR{ID: "PR_1", Number: 1}, "a", "b"))
	resp := func(k outbox.Kind) outbox.Verified {
		return vf(t, outbox.Op{ID: "op_1", ApprovalKind: outbox.ApprovalRespond, Kind: k, Marker: tok, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
			Respond: &outbox.RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", ThreadNodeID: "PRRT_1", Body: "x",
				Reviewers: []outbox.Reviewer{{ID: "U_rev", Login: "rev"}}}})
	}
	look := func(r *outbox.Report) outbox.Report {
		if r == nil {
			return outbox.Report{}
		}
		return *r
	}
	for name, r := range map[string]outbox.Report{
		"rewrite read":  look(s.PullRequestText(ctx, edit).Failed),
		"rewrite":       s.UpdatePullRequest(ctx, edit),
		"reply read":    look(s.Look(ctx, resp(outbox.KindReply)).Failed),
		"reply":         s.Reply(ctx, resp(outbox.KindReply)),
		"resolve":       s.Resolve(ctx, resp(outbox.KindResolve)),
		"request":       s.RequestReviews(ctx, resp(outbox.KindRequest)),
		"the PR's look": look(s.Find(ctx, vf(t, createOp()), []string{tok}, time.Time{}).Failed),
	} {
		if r.Outcome != outbox.NotSent || r.RemoteAway || r.Message == "" {
			t.Errorf("%s = %+v", name, r)
		}
	}
	if r := sentReport(errors.New("refused")); r.Outcome == outbox.NotSent {
		t.Errorf("another error = %+v", r)
	}
}
