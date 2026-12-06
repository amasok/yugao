package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A reviewer GitHub drops without an error (#40) fails the request, saying who and why,
// both for the request of an approval to publish and for one of an approval to respond.
func TestRequestDroppedIsRefused(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.Collaborators("alice")
	ctx := context.Background()

	op := publishedRequest([]outbox.Reviewer{{ID: "U_alice", Login: "alice"}, {ID: "U_bob", Login: "bob"}}, nil)
	op.Viewer = outbox.Viewer{ID: "U_me", Login: "me"}
	r := s.RequestPublished(ctx, op, pr.ID)
	if r.Outcome != outbox.Refused {
		t.Fatalf("a dropped reviewer: %+v", r)
	}
	for _, want := range []string{"@bob は協力者でないため、GitHub が依頼を受け付けませんでした", "@alice には頼みました"} {
		if !strings.Contains(r.Message, want) {
			t.Errorf("message %q lacks %q", r.Message, want)
		}
	}

	// The viewer (the pull request's author) is dropped too, with its own reason.
	resp := outbox.Op{Kind: outbox.KindRequest, ApprovalKind: outbox.ApprovalRespond, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Respond: &outbox.RespondPayload{PRNodeID: pr.ID, Reviewers: []outbox.Reviewer{{ID: "U_me", Login: "me"}}}}
	r = s.RequestReviews(ctx, resp)
	if r.Outcome != outbox.Refused || !strings.Contains(r.Message, "@me は PR を出した本人のため") || strings.Contains(r.Message, "には頼みました") {
		t.Errorf("the viewer: %+v", r)
	}

	// Everyone a collaborator: sent, as before.
	resp.Respond.Reviewers = []outbox.Reviewer{{ID: "U_alice", Login: "alice"}}
	if r := s.RequestReviews(ctx, resp); r.Outcome != outbox.Sent {
		t.Errorf("a collaborator: %+v", r)
	}
}

func TestDroppedMessageTeams(t *testing.T) {
	msg := droppedMessage([]string{"T_core"}, "U_me", []outbox.Reviewer{{ID: "U_a", Login: "a"}},
		[]outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}})
	if !strings.Contains(msg, "チーム octo/core への依頼を GitHub が受け付けませんでした") || !strings.Contains(msg, "@a には頼みました") {
		t.Errorf("message = %q", msg)
	}
}
