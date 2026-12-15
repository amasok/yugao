package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// link_pr in the browser, through wire (#169, openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 6
// 章「Web の承認」「承認できない」): the screen is listed whoever's turn it is, made from
// GitHub read again; the passkey's approval signs the link, records web_approvals of kind
// link_pr and its fingerprint, queues nothing, and the change is synced right after.

// webLinkScreen is the browser's link_pr screen of change id, made again as begin does.
func webLinkScreen(t *testing.T, f *pubFixture, id review.ChangeID) (app.WebScreenIn, readmodel.LinkPreview) {
	t.Helper()
	got := screensOf(t, f, readmodel.ScreenLink)
	if len(got) != 1 || got[0].Change != string(id) || !got[0].Screen.Opens {
		t.Fatalf("link_pr screens = %+v", got)
	}
	for _, s := range screensOf(t, f, readmodel.ScreenPublish) {
		if s.Change == string(id) {
			t.Fatalf("publish_pr listed with a live proposal: %+v", s)
		}
	}
	again, err := f.s.Publish.WebScreenAgain(ctx, web, string(id), readmodel.ScreenLink, app.WebPicks{})
	if err != nil || !again.Screen.Opens {
		t.Fatalf("again = %+v, %v", again, err)
	}
	pv, ok := again.Preview.(readmodel.LinkPreview)
	if !ok {
		t.Fatalf("preview = %T", again.Preview)
	}
	return again, pv
}

func TestLinkWebApprove(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	sc, pv := webLinkScreen(t, f, id)
	l := sc.Screen.Link
	if l == nil || l.Head.String() != "feat/x" || l.Base.String() != "main" || l.HeadOID != w.repo.OID("feat/x") || l.Pushed ||
		sc.Screen.Repo.String() != "octo/hello" || sc.Screen.PRNumber != 3 {
		t.Fatalf("screen = %+v link %+v", sc.Screen, l)
	}
	// Made from GitHub read again.
	if c := sc.Screen.CheckedOnGitHub; c == nil || !*c {
		t.Errorf("checked_on_github = %v", c)
	}
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	proof, items := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if items[0].Kind != readmodel.ScreenLink || items[0].Change != string(id) || items[0].Fingerprint != pv.Fingerprint {
		t.Fatalf("item = %+v", items[0])
	}
	before := len(f.ops(t))
	ops, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof)
	if err != nil {
		t.Fatalf("approve verified: %v", err)
	}
	if len(ops) != 0 || len(f.ops(t)) != before {
		t.Fatalf("queued %+v", ops)
	}
	p, c := f.proposalOf(t, id)
	if c.State != review.StatePublished || c.PRNumber != 3 || p.ApprovedBy != web || p.Fingerprint != pv.Fingerprint {
		t.Fatalf("change %+v proposal %+v", c, p)
	}
	if _, err := f.s.Sync.LinkedPR(ctx, id); err != nil {
		t.Errorf("the link does not check out: %v", err)
	}
	row, ok := webApprovalRow(t, f, p.ApprovalID)
	if !ok || row.Kind != outbox.WebKindLinkPR || row.Fingerprint != pv.Fingerprint {
		t.Fatalf("web_approvals = %+v, %v", row, ok)
	}
	// The proof's item is used up.
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Error("approved twice with one proof")
	}
	// approval show records link_pr (version 2), and version 1 does not.
	a := showApproval(t, f.repo.Dir, string(id))
	if a.Recorded == nil || a.Recorded.Kind != readmodel.ScreenLink || a.Recorded.ApprovedBy != string(web) ||
		a.Recorded.Fingerprint != pv.Fingerprint || len(a.Recorded.Ops) != 0 {
		t.Fatalf("recorded = %+v", a.Recorded)
	}
	// Synced right after (the browser's only sync).
	if _, err := f.s.Publish.SyncLinked(ctx, web, string(id)); err != nil {
		t.Fatalf("sync linked: %v", err)
	}
	noMutation(t, w.fake)
}

// GitHub's head moved after the passkey's check: not linked, nothing recorded.
func TestLinkWebChangedSinceProof(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	_, pv := webLinkScreen(t, f, id)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID = w.repo.OID("main") })
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrChangedSinceProof) {
		t.Fatalf("err = %v, want ErrChangedSinceProof", err)
	}
	p, c := f.proposalOf(t, id)
	if c.State != review.StateOpen || p.Approved() {
		t.Fatalf("change %+v proposal %+v", c, p)
	}
}

// The approval's transaction compares repo_meta with the scope of the proof's part
// (approveLinkVerified's record): a Publish of another scope than the one link_pr read
// (here the Sync reads the registered octo/hello, the proof's part is octo/other's) passes
// the core's checks, and only that comparison refuses it.
func TestLinkWebRefusesRepoMetaOfAnotherScope(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	_, pv := webLinkScreen(t, f, id)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	f.s.Publish.WithScope("octo/other")
	proof, _ := webApprove(t, f, newSoftKey(t), "octo/other", pv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrChangedSinceProof) {
		t.Fatalf("err = %v, want ErrChangedSinceProof", err)
	}
	p, c := f.proposalOf(t, id)
	if c.State != review.StateOpen || p.Approved() {
		t.Fatalf("change %+v proposal %+v", c, p)
	}
	if n := f.webApprovalCount(t); n != 0 {
		t.Errorf("web_approvals = %d", n)
	}
}

// SyncLinked syncs only a change linked by an approved proposal.
func TestLinkWebSyncLinkedRefusesOthers(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	if _, err := f.s.Publish.SyncLinked(ctx, web, string(id)); !errors.Is(err, app.ErrNotLinkedByProposal) {
		t.Errorf("before the approval: %v", err)
	}
	if _, err := f.s.Publish.SyncLinked(ctx, user, string(id)); err == nil {
		t.Error("the TUI's user may not use the browser's sync")
	}
}
