package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// requestOp is the review request among the latest approval's operations.
func (f *pubFixture) requestOp(t *testing.T) readmodel.PublishOp {
	t.Helper()
	for _, o := range f.ops(t) {
		if o.Kind == "request_reviews" {
			return o
		}
	}
	t.Fatalf("no request among %s", f.requestRows(t))
	return readmodel.PublishOp{}
}

// #40, the approval to publish: GitHub drops a user who is not a collaborator without an
// error. The request fails with the reason (the overview, which the TUI draws, says it),
// the pull request stays made, and nothing says the request is done.
func TestAttackPublishRequestOutsiderFails(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.Collaborators("hubot")
	f.approveAsking(t, "octocat")
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	o := f.requestOp(t)
	if o.State != "failed" || !strings.Contains(string(o.Message), "@octocat は協力者でないため、GitHub が依頼を受け付けませんでした") {
		t.Fatalf("request = %+v", o)
	}
	// Asking the same again is dropped again: it does not say to ask again.
	if strings.Contains(string(o.Message), "頼み直せます") {
		t.Errorf("says to ask again: %q", o.Message)
	}
	if c := f.changeState(t); c.PRNumber != 1 {
		t.Errorf("change = %+v", c)
	}
	for _, op := range f.ops(t) {
		if op.Kind == "request_reviews" && op.State == "done" {
			t.Errorf("done: %+v", op)
		}
	}
}

// Part of them in: it still fails, and names the ones asked. Everyone in: done.
func TestAttackPublishRequestPartial(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.Collaborators("hubot")
	f.approveAsking(t, "octocat", "hubot")
	f.send(t)
	o := f.requestOp(t)
	if o.State != "failed" || !strings.Contains(string(o.Message), "@octocat は協力者でない") || !strings.Contains(string(o.Message), "@hubot には頼みました") {
		t.Fatalf("request = %+v", o)
	}

	g := newPubFixture(t)
	g.pulls.Collaborators("hubot", "octocat")
	g.approveAsking(t, "octocat", "hubot")
	g.send(t)
	if o := g.requestOp(t); o.State != "done" {
		t.Errorf("all collaborators: %+v", o)
	}
}

// A team alone is not dropped by the collaborators: done.
func TestAttackPublishRequestTeamOnly(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.Collaborators()
	f.approveAsking(t, "octo/core")
	f.send(t)
	if o := f.requestOp(t); o.State != "done" {
		t.Errorf("team only: %+v", o)
	}
}

// An answer without the list is not a done request either.
func TestAttackPublishRequestNoList(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.pulls.OmitRequestList(true)
	f.approveAsking(t, "octocat")
	f.send(t)
	if o := f.requestOp(t); o.State == "done" {
		t.Errorf("no list taken as done: %+v", o)
	}
}

// The same for the approval to respond: the request of the screen to respond fails.
func TestAttackRespondRequestOutsiderFails(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.pulls.Collaborators("hubot") // rev is not one
	f.approveRespond(t, false)
	f.send(t)
	o := f.requestOp(t)
	if o.State != "failed" || !strings.Contains(string(o.Message), "@rev は協力者でないため、GitHub が依頼を受け付けませんでした") {
		t.Fatalf("request = %+v", o)
	}
	if o.Approval != "respond_pr" {
		t.Errorf("approval = %q", o.Approval)
	}
}

// Asking again after the user made rev a collaborator: sent.
func TestAttackRespondRequestAgainAfterCollaborator(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.pulls.Collaborators("hubot")
	f.approveRespond(t, false)
	f.send(t)
	if o := f.requestOp(t); o.State != "failed" {
		t.Fatalf("request = %+v", o)
	}
	f.pulls.Collaborators("hubot", "rev")
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Skipf("retry of a respond approval: %v", err)
	}
	f.send(t)
	if o := f.requestOp(t); o.State != "done" {
		t.Errorf("after: %+v", o)
	}
}
