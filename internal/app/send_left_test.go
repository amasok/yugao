package app

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What is left of a y and sent again with another (openspec/changes/archive/2026-12-26-send-all design.md 2.4,
// design-approve.md 4 章), on the hub's fake GitHub and the real store.

// The push of a y refused, its rewrite is held behind it too. The push taken out, what links
// to none of its commits goes by itself, and the rewrite is left as it was.
func TestReplyWithoutThePushRefused(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.git.setRuns()
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) { return refused("no"), true })
	f.send(t)
	if got := f.stateOf(t, outbox.KindPush, outbox.KindUpdatePR, outbox.KindComment); got != "failed,held,held" {
		t.Fatalf("ops = %s", got)
	}
	pv := f.together(t, readmodel.ScreenRespond)[0].(readmodel.RespondPreview)
	pv.PushOff = true
	for i := range pv.Replies {
		r := &pv.Replies[i]
		if r.Kind == string(outbox.KindComment) {
			f.markSeen(t, review.ThreadItemName(review.ThreadID(r.ThreadID)))
			continue
		}
		r.Selected, r.Resolve, r.Aside = false, false, true // its fix is not on GitHub
	}
	for i := range pv.Resolves {
		pv.Resolves[i].Selected = false
	}
	for i := range pv.Reviewers {
		pv.Reviewers[i].Selected = false
	}
	if _, err := f.approveAll(pv); err != nil {
		t.Fatalf("approve without the push: %v", err)
	}
	f.send(t)
	if got := f.stateOf(t, outbox.KindPush, outbox.KindUpdatePR, outbox.KindComment); got != "held,done" {
		t.Errorf("ops = %s", got)
	}
	if got := f.wroteAll(); got != "AddPRComment" {
		t.Errorf("writes = %s", got)
	}
}

// One y by ApproveAll, sent: the artifact goes after the push, bound to the head pushed.
func TestSendAllThreeKinds(t *testing.T) {
	t.Parallel()
	f, fix, _ := allThree(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID = "" }) // the head follows the push
	screens := f.all(t)
	for _, n := range []review.SendItemName{review.SendPush, review.SendEdit, review.ArtifactItemName("plan")} {
		f.markSeen(t, n)
	}
	if _, err := f.approveAll(screens...); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	if got := f.stateOf(t, outbox.KindPush, outbox.KindUpdatePR, outbox.KindReply, outbox.KindPutArtifact); got != "done,done,done,done" {
		t.Fatalf("send = %+v, ops %s", r, got)
	}
	if got := f.wroteAll(); !strings.HasSuffix(got, "PutArtifact") {
		t.Errorf("writes = %s", got)
	}
	f.hub.hmu.Lock()
	defer f.hub.hmu.Unlock()
	if a := f.hub.byNumber(1).artifacts; len(a) != 1 || a[0].CommitOID != fix {
		t.Errorf("artifacts = %+v, want one of %s", a, fix)
	}
}
