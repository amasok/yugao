package tui

import (
	"context"
	"testing"
)

// The answer to the creation of the pull request is lost on the way: GitHub made it, and one
// y on the list makes no second one, here or when yugao sends again.
func TestToSendPublishAnswerLost(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.fake.CutAfter("createPullRequest", 1)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.sendPR()
	r.waitFor("PR #1")
	if _, err := f.tui.Publish.Send(context.Background()); err != nil {
		t.Log(err)
	}
	if cs := f.pulls.Creates(); len(cs) != 1 {
		t.Errorf("creates = %+v", cs)
	}
	if got := f.remoteOID("feat/x"); got != f.repo.OID("feat/x") {
		t.Errorf("pushed %q", got)
	}
}
