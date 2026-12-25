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

// heldEdit is a rewrite the user approved on the TUI and GitHub moved from under: held.
func heldEdit(t *testing.T) (*pubFixture, string) {
	t.Helper()
	f := editProposed(t)
	pv, err := f.s.Publish.PrepareEdit(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	ops, err := f.s.Publish.ApproveEdit(ctx, user, pv)
	if err != nil {
		t.Fatal(err)
	}
	f.pulls.SetText(1, "Someone else's title", "someone else's body")
	f.send(t)
	return f, ops[0].ApprovalID
}

// A rewrite held is a screen of the browser even though the proposal is gone; the respond
// and merge screens do not carry its approval, and approving them is not offered as
// "again" over it.
func TestAttackWebHeldRewriteScreens(t *testing.T) {
	t.Parallel()
	f, approval := heldEdit(t)
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindUpdatePR) && o.State != "held" {
			t.Fatalf("rewrite = %+v", o)
		}
	}
	set, err := f.s.Publish.WebScreens(ctx, web)
	if err != nil {
		t.Fatal(err)
	}
	var edits int
	for _, s := range set.Screens {
		switch s.Kind {
		case readmodel.ScreenEdit:
			edits++
			if s.LastApproval != approval {
				t.Errorf("edit screen's last approval = %q, want %q", s.LastApproval, approval)
			}
			if s.SignatureHeld {
				t.Errorf("a held rewrite the TUI signed is held for its signature")
			}
		case readmodel.ScreenRespond, readmodel.ScreenMerge:
			if s.LastApproval == approval {
				t.Errorf("%s screen is bound to the rewrite's approval", s.Kind)
			}
			if s.Screen.Opens {
				t.Errorf("%s screen opens over a held rewrite", s.Kind)
			}
		}
	}
	if edits != 1 {
		t.Fatalf("%d edit screens, want 1 (GitHub moved: it shows why it does not open or the new text)", edits)
	}
	// The browser's own respond screen does not discard the rewrite.
	if _, err := f.s.Publish.PrepareRespond(ctx, web, f.change, true); err == nil {
		t.Error("respond opened with again over a held rewrite")
	}
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindUpdatePR) && o.State != "held" {
			t.Errorf("the held rewrite = %+v", o)
		}
	}
}

// Without a proposal nor a stuck rewrite there is no edit_pr screen, and PrepareEdit is
// not what lists it; a rewrite sent and done leaves none either.
func TestAttackWebNoEditScreenAfterDone(t *testing.T) {
	t.Parallel()
	f := editProposed(t)
	pv, err := f.s.Publish.PrepareEdit(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveEdit(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if got := screensOf(t, f, readmodel.ScreenEdit); len(got) != 0 {
		t.Fatalf("edit screens after a done rewrite = %+v", got)
	}
	if n := len(f.pulls.Updates()); n != 1 {
		t.Errorf("%d updates", n)
	}
}

// A proof made for one rewrite is not good for another: the fingerprint binds the values.
func TestAttackWebEditProofBoundToFingerprint(t *testing.T) {
	t.Parallel()
	f := editProposed(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.PrepareEdit(ctx, web, f.change)
	if err != nil {
		t.Fatal(err)
	}
	proof, items := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	// Another viewer behind the same screen (the fingerprint has the viewer).
	other := pv
	other.ViewerID = "U_somebody_else"
	if _, err := f.s.Publish.ApproveVerified(ctx, web, other, proof); err == nil {
		t.Fatal("a proof of another viewer's rewrite was taken")
	}
	// The user:tui's call and an agent's with the browser's proof.
	for _, by := range []actor.Actor{user, agent} {
		if _, err := f.s.Publish.ApproveVerified(ctx, by, pv, proof); err == nil {
			t.Errorf("%s approved with the browser's proof", by)
		}
	}
	// The challenge item of another kind for the same change is not an edit's.
	bad := items[0]
	bad.Kind = readmodel.ScreenMerge
	if in, err := challengeOf(f.s.Publish, pv.Repo.String(), []app.ChallengeItem{bad, bad}); err == nil {
		t.Errorf("a challenge of one screen twice = %+v", in)
	}
	for _, o := range f.ops(t) {
		if o.Kind == string(outbox.KindUpdatePR) {
			t.Errorf("queued %+v", o)
		}
	}
	// The right preview with a right proof works once (a refused try takes the first
	// proof's item: made again).
	proof, _ = webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
		t.Fatalf("the right proof = %v", err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Error("the same proof was taken twice")
	}
}

// An agent has no screen of the browser.
func TestAttackWebEditAgentRefused(t *testing.T) {
	t.Parallel()
	f := editProposed(t)
	if _, err := f.s.Publish.WebScreenAgain(ctx, agent, f.change, readmodel.ScreenEdit, app.WebPicks{}); err == nil {
		t.Error("an agent read the edit screen")
	}
	if _, err := f.s.Publish.WebScreenAgain(ctx, web, f.change, "edit_pr_x", app.WebPicks{}); err == nil || errors.Is(err, nil) {
		t.Error("a screen kind that is not one")
	}
	if _, err := f.s.Publish.WebScreens(ctx, agent); err == nil {
		t.Error("an agent listed the screens")
	}
	if strings.Contains(string(actor.UserWeb), "tui") {
		t.Fatal("web is tui")
	}
}
