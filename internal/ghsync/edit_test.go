package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// editOp is a rewrite of pull request pr's body from before to after.
func editOp(pr fakegithub.PR, before, after string) outbox.Op {
	return outbox.Op{ID: "op_1", ApprovalKind: outbox.ApprovalEdit, Kind: outbox.KindUpdatePR, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Edit: &outbox.EditPayload{Owner: "octo", Name: "hello", Number: pr.Number, PRNodeID: pr.ID,
			SetBody: true, BeforeBody: before, AfterBody: after, ProposedBy: "agent:cli"}}
}

// The read again compares GitHub's body (its "\r\n" as "\n") with the before and the
// after, and hands out only that.
func TestPullRequestTextCompares(t *testing.T) {
	s, p := sender(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "T", Body: "a\r\nb"})
	o := editOp(pr, "a\nb", "a\nb\nc")
	got := s.PullRequestText(ctx, vf(t, o))
	if got.Failed != nil || !got.Found || got.NodeID != pr.ID || got.State != "OPEN" || !got.Body.IsBefore || got.Body.IsAfter ||
		got.Title != (outbox.FieldSeen{}) {
		t.Fatalf("seen = %+v", got)
	}
	p.SetText(pr.Number, "T", "a\nb\nc")
	if got = s.PullRequestText(ctx, vf(t, o)); got.Body.IsBefore || !got.Body.IsAfter {
		t.Fatalf("after = %+v", got)
	}
	p.SetText(pr.Number, "T", "someone else's")
	if got = s.PullRequestText(ctx, vf(t, o)); got.Body.IsBefore || got.Body.IsAfter {
		t.Fatalf("neither = %+v", got)
	}
	// Not a rewrite: refused before GitHub is asked.
	o.Kind = outbox.KindMerge
	if got = s.PullRequestText(ctx, vf(t, o)); got.Failed == nil || got.Failed.Outcome != outbox.Refused {
		t.Fatalf("not a rewrite = %+v", got)
	}
}

// The rewrite sends only the body; an answer that is not the after is done with a warning
// only, and keeps GitHub's text out of the result; a lost answer is unsure.
func TestUpdatePullRequestSends(t *testing.T) {
	s, srv, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "T", Body: "a"})
	o := editOp(pr, "a", "a\n\nb")
	r := s.UpdatePullRequest(ctx, vf(t, o))
	if r.Outcome != outbox.Sent || r.Result.Warning != "" || r.Edited == nil || r.Edited.Body != "a\n\nb" || r.Edited.Title != "T" {
		t.Fatalf("report = %+v", r)
	}
	us := p.Updates()
	if len(us) != 1 || us[0].Title != nil || us[0].Body == nil || *us[0].Body != "a\n\nb" || us[0].PRID != pr.ID {
		t.Fatalf("updates = %+v", us)
	}

	p.OnUpdate(func(pr *fakegithub.PR) { pr.Body = "rewritten by GitHub ‮" })
	r = s.UpdatePullRequest(ctx, vf(t, o))
	if r.Outcome != outbox.Sent || r.Result.Warning == "" || strings.Contains(r.Result.Warning, "rewritten") ||
		strings.Contains(r.Result.Message, "rewritten") {
		t.Fatalf("an answer that differs = %+v", r)
	}
	p.OnUpdate(nil)

	srv.CutAfter("UpdatePullRequest", 1)
	if r = s.UpdatePullRequest(ctx, vf(t, o)); r.Outcome != outbox.Unsure || r.Edited != nil {
		t.Fatalf("a lost answer = %+v", r)
	}

	o.Kind = outbox.KindMerge
	if r = s.UpdatePullRequest(ctx, vf(t, o)); r.Outcome != outbox.Refused {
		t.Fatalf("not a rewrite = %+v", r)
	}
	if n := len(p.Updates()); n != 3 {
		t.Errorf("%d updates, want 3", n)
	}
}
