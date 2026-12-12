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
	r := s.RequestPublished(ctx, vf(t, op), pr.ID)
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
	r = s.RequestReviews(ctx, vf(t, resp))
	if r.Outcome != outbox.Refused || !strings.Contains(r.Message, "@me は PR を出した本人のため") || strings.Contains(r.Message, "には頼みました") {
		t.Errorf("the viewer: %+v", r)
	}

	// Everyone a collaborator: sent, as before.
	resp.Respond.Reviewers = []outbox.Reviewer{{ID: "U_alice", Login: "alice"}}
	if r := s.RequestReviews(ctx, vf(t, resp)); r.Outcome != outbox.Sent {
		t.Errorf("a collaborator: %+v", r)
	}
}

// A team missing from the answer is only noted (a team's automatic assignment may put users
// in its place; not checked on the real GitHub): the request is done, with a warning. With
// a user dropped too, it fails and says both.
func TestDroppedTeamIsANote(t *testing.T) {
	const note = "チーム @octo/core は依頼の一覧に見当たりません (GitHub の自動割り当てで個人に置き換わった可能性があります)"
	teams := []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}}
	failed, msg, got := dropped([]string{"T_core"}, "U_me", []outbox.Reviewer{{ID: "U_a", Login: "a"}}, teams)
	if failed || msg != "" || got != note {
		t.Errorf("a team alone: %v %q %q", failed, msg, got)
	}
	failed, msg, _ = dropped([]string{"U_b", "T_core"}, "U_me", []outbox.Reviewer{{ID: "U_a", Login: "a"}, {ID: "U_b", Login: "b"}}, teams)
	if !failed || !strings.Contains(msg, "@b は協力者でないため") || !strings.Contains(msg, "@a には頼みました") || !strings.Contains(msg, note) {
		t.Errorf("a user and a team: %v %q", failed, msg)
	}
}

// Through the sender with the fake GitHub: a team the answer leaves out is sent with the
// warning; a user dropped is refused as Dropped.
func TestRequestDroppedTeamSentWithWarning(t *testing.T) {
	s, _, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	p.DropTeams(true)
	op := publishedRequest(nil, []outbox.TeamReviewer{{ID: "T_core", Slug: "octo/core"}})
	r := s.RequestPublished(context.Background(), vf(t, op), pr.ID)
	if r.Outcome != outbox.Sent || r.Dropped || !strings.Contains(r.Result.Warning, "チーム @octo/core は依頼の一覧に見当たりません") {
		t.Errorf("a team left out: %+v", r)
	}
	p.Collaborators()
	r = s.RequestPublished(context.Background(), vf(t, publishedRequest([]outbox.Reviewer{{ID: "U_bob", Login: "bob"}}, nil)), pr.ID)
	if r.Outcome != outbox.Refused || !r.Dropped {
		t.Errorf("a user dropped: %+v", r)
	}
}
