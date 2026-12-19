package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// editProposed is a published change whose pull request's text was read, with the
// agent's proposal to add a line to its body.
func editProposed(t *testing.T) *pubFixture {
	t.Helper()
	f := mergeable(t) // GitHub has the head: the sync reads the pull request
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	body := "a.go の 2 行目\nRefs: #9"
	if _, err := f.s.Review.UpdateDescription(ctx, agent, "", f.change, nil, &body); err != nil {
		t.Fatalf("propose: %v", err)
	}
	return f
}

// screensOf are the browser's screens of kind.
func screensOf(t *testing.T, f *pubFixture, kind string) []app.WebScreenIn {
	t.Helper()
	set, err := f.s.Publish.WebScreens(ctx, web)
	if err != nil {
		t.Fatal(err)
	}
	var out []app.WebScreenIn
	for _, s := range set.Screens {
		if s.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

// The browser lists a rewrite's screen only when there is a proposal (or a rewrite held or
// failed), and approves it with the passkey: the rewrite is then sent as the TUI's is.
func TestWebApprovesARewrite(t *testing.T) {
	t.Parallel()
	f := mergeable(t) // GitHub has the head: the sync reads the pull request
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := screensOf(t, f, readmodel.ScreenEdit); len(got) != 0 {
		t.Fatalf("edit screens without a proposal = %+v", got)
	}
	body := "a.go の 2 行目\nRefs: #9"
	if _, err := f.s.Review.UpdateDescription(ctx, agent, "", f.change, nil, &body); err != nil {
		t.Fatalf("propose: %v", err)
	}
	got := screensOf(t, f, readmodel.ScreenEdit)
	if len(got) != 1 || !got[0].Screen.Opens || got[0].Screen.TUIKey != "E" {
		t.Fatalf("edit screens = %+v", got)
	}
	sc := got[0].Screen
	if len(sc.Sends) != 1 || sc.Sends[0].Op != string(outbox.KindUpdatePR) || sc.Sends[0].Edit == nil {
		t.Fatalf("sends = %+v", sc.Sends)
	}
	e := sc.Sends[0].Edit
	if e.SetTitle || !e.SetBody || !strings.Contains(e.After.Body.String(), "Refs: #9") ||
		strings.Contains(e.Before.Body.String(), "Refs: #9") || sc.Sends[0].AuthorKind != "agent" {
		t.Errorf("edit = %+v (author %q)", e, sc.Sends[0].AuthorKind)
	}
	if sc.GitHub == nil || sc.GitHub.PRNodeID == "" || sc.GitHub.ReadAt == nil || len(sc.GitHub.BodyDiff) == 0 {
		t.Errorf("github = %+v", sc.GitHub)
	}
	again, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, readmodel.ScreenEdit, app.WebPicks{})
	if err != nil || !again.Screen.Opens {
		t.Fatalf("again = %+v, %v", again, err)
	}
	pv, ok := again.Preview.(readmodel.EditPreview)
	if !ok {
		t.Fatalf("preview = %T", again.Preview)
	}
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	// The TUI's call refuses the browser's user.
	if _, err := f.s.Publish.ApproveEdit(ctx, web, pv); err == nil {
		t.Fatal("ApproveEdit by user:web was not refused")
	}
	proof, items := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if items[0].Kind != readmodel.ScreenEdit || items[0].Change != f.change {
		t.Fatalf("item = %+v", items[0])
	}
	ops, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof)
	if err != nil {
		t.Fatalf("approve verified: %v", err)
	}
	if len(ops) != 1 || ops[0].Kind != outbox.KindUpdatePR || ops[0].ApprovedBy != actor.UserWeb ||
		readmodel.ApprovalFingerprint(ops) != items[0].Fingerprint {
		t.Fatalf("ops = %+v", ops)
	}
	if _, ok := webApprovalRow(t, f, ops[0].ApprovalID); !ok {
		t.Error("no web_approvals row")
	}
	res := f.send(t)
	if len(res.Edited) != 1 {
		t.Fatalf("send = %+v", res)
	}
	ups := f.pulls.Updates()
	if len(ups) != 1 || ups[0].Title != nil || ups[0].Body == nil || !strings.Contains(*ups[0].Body, "Refs: #9") {
		t.Fatalf("updates = %+v", ups)
	}
	// Sent: the proposal is gone, and so is the screen.
	if got := screensOf(t, f, readmodel.ScreenEdit); len(got) != 0 {
		t.Errorf("edit screens after the send = %+v", got)
	}
}

// A proposal changed after the browser's screen was bound is not approved with its proof.
func TestWebRewriteChangedSinceProof(t *testing.T) {
	t.Parallel()
	f := editProposed(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.PrepareEdit(ctx, web, f.change)
	if err != nil {
		t.Fatal(err)
	}
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	body := "a.go の 2 行目\nRefs: #10"
	if _, err := f.s.Review.UpdateDescription(ctx, agent, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Fatal("approved a proposal changed since the proof")
	} else if !errors.Is(err, app.ErrChanged) && !errors.Is(err, app.ErrChangedSinceProof) {
		t.Errorf("approve = %v", err)
	}
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindUpdatePR) {
			t.Errorf("queued %+v", o)
		}
	}
}
