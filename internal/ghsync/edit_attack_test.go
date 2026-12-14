package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A rewrite sends only the fields it sets; failures are not "done".
func TestAttackUpdatePullRequestFields(t *testing.T) {
	s, srv, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "T", Body: "b"})
	o := editOp(pr, "b", "b2")
	o.Edit.SetBody = false
	o.Edit.BeforeBody, o.Edit.AfterBody = "", ""
	o.Edit.SetTitle, o.Edit.BeforeTitle, o.Edit.AfterTitle = true, "T", "T2"
	if r := s.UpdatePullRequest(ctx, vf(t, o)); r.Outcome != outbox.Sent {
		t.Fatalf("title = %+v", r)
	}
	us := p.Updates()
	if len(us) != 1 || us[0].Body != nil || us[0].Title == nil || *us[0].Title != "T2" {
		t.Fatalf("updates = %+v", us)
	}
	o.Edit.SetTitle = false
	if r := s.UpdatePullRequest(ctx, vf(t, o)); r.Outcome != outbox.Refused {
		t.Fatalf("nothing set = %+v", r)
	}
	o.Edit.SetTitle = true
	for _, st := range []int{502, 429, 401} {
		srv.Fail("UpdatePullRequest", st, "no")
		r := s.UpdatePullRequest(ctx, vf(t, o))
		if r.Outcome == outbox.Sent || r.Edited != nil {
			t.Errorf("%d = %+v", st, r)
		}
	}
	srv.Clear("UpdatePullRequest")
}

// The read again with a pull request not there and a failing GitHub; text that is not
// safe compares but is not handed out.
func TestAttackPullRequestTextStates(t *testing.T) {
	s, srv, p := senderWithServer(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "T", Body: "b"})
	o := editOp(pr, "b", "b2")
	if got := s.PullRequestText(ctx, vf(t, o)); !got.Found || got.State != "OPEN" {
		t.Fatalf("open = %+v", got)
	}
	o.Edit.Number = 77
	if got := s.PullRequestText(ctx, vf(t, o)); got.Found || got.Failed != nil {
		t.Fatalf("not there = %+v", got)
	}
	o.Edit.Number = pr.Number
	for _, st := range []int{502, 429} {
		srv.Fail("PullRequestText", st, "no")
		got := s.PullRequestText(ctx, vf(t, o))
		if got.Failed == nil || got.Failed.Outcome == outbox.Sent || got.Found {
			t.Errorf("%d = %+v", st, got)
		}
		if got.Failed != nil && strings.Contains(got.Failed.Message, "\x1b") {
			t.Errorf("a control character in %q", got.Failed.Message)
		}
	}
	srv.Clear("PullRequestText")
	p.SetText(pr.Number, "T", "b\x1b[2J")
	if got := s.PullRequestText(ctx, vf(t, o)); got.Body.IsBefore || got.Body.IsAfter {
		t.Errorf("= %+v", got)
	}
}
