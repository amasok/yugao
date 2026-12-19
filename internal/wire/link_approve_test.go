package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The screen link_pr and its approval in the TUI, through wire (#169,
// openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 6 章「TUI の承認」「承認できない」「書き手」):
// an agent's proposal opens only on GitHub read again, of the registered repository; y
// signs the link of the pull request read, and nothing is linked when GitHub changed since
// the screen opened.

// proposed is a registered fixture with the MCP server's proposal of linking a change of
// feat/x to the user's pull request #3; it gives the fixture and the change's id.
func proposed(t *testing.T) (*theirsFixture, review.ChangeID) {
	t.Helper()
	w := readyForMCP(t)
	w.register(t, "octo/hello")
	w.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/x", Base: "main", Title: "Fix cache"})
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = w.repo.OID("feat/x"), w.repo.OID("main"), "octo/hello", 1
	})
	m := w.openMCP(t)
	c, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.State != review.StateOpen || c.PRNumber != 0 {
		t.Fatalf("proposed change = %+v", c)
	}
	return w, c.ID
}

// proposalOf is change id's proposal row.
func (f *pubFixture) proposalOf(t *testing.T, id review.ChangeID) (review.LinkProposal, review.Change) {
	t.Helper()
	var p review.LinkProposal
	var c review.Change
	if err := f.s.store.View(ctx, func(tx *store.Tx) error {
		var err error
		if p, _, err = tx.LinkProposal(id); err != nil {
			return err
		}
		c, err = tx.Change(id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func TestLinkApproveInTUI(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	pv, err := w.s.Sync.PrepareLink(ctx, user, string(id))
	if err != nil {
		t.Fatal(err)
	}
	if pv.Number != 3 || pv.Head != "feat/x" || pv.Base != "main" || pv.Repo != "octo/hello" || pv.Pushed ||
		pv.HeadOID != w.repo.OID("feat/x") || !review.ValidFingerprint(pv.Fingerprint) {
		t.Fatalf("preview = %+v", pv)
	}
	if _, err := w.s.Sync.ApproveLink(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	p, c := w.proposalOf(t, id)
	if c.State != review.StatePublished || c.PRNumber != 3 {
		t.Fatalf("change = %+v", c)
	}
	if _, err := w.s.Sync.LinkedPR(ctx, id); err != nil {
		t.Errorf("the link does not check out: %v", err)
	}
	if p.ApprovedBy != user || p.Fingerprint != pv.Fingerprint || p.ApprovalID == "" {
		t.Errorf("proposal = %+v", p)
	}
	noMutation(t, w.fake)
}

// GitHub's head moved after the screen opened: y links nothing, the proposal stays.
func TestLinkApproveRefusesAPush(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	pv, err := w.s.Sync.PrepareLink(ctx, user, string(id))
	if err != nil {
		t.Fatal(err)
	}
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID = w.repo.OID("main") })
	if _, err := w.s.Sync.ApproveLink(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("err = %v, want ErrChanged", err)
	}
	p, c := w.proposalOf(t, id)
	if c.State != review.StateOpen || c.PRNumber != 0 || p.Approved() {
		t.Fatalf("after a refused approval: change %+v, proposal %+v", c, p)
	}
}

// The head approved must be the head read again and the proposal's head the one shown:
// a screen whose head's oid is not GitHub's (the fingerprint alone the same), or whose
// proposal was put again of another oid since, links nothing.
func TestLinkApproveChecksTheHeadsOID(t *testing.T) {
	t.Parallel()
	t.Run("the screen's head", func(t *testing.T) {
		t.Parallel()
		w, id := proposed(t)
		pv, err := w.s.Sync.PrepareLink(ctx, user, string(id))
		if err != nil {
			t.Fatal(err)
		}
		pv.HeadOID = w.repo.OID("main")
		if _, err := w.s.Sync.ApproveLink(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
			t.Fatalf("err = %v, want ErrChanged", err)
		}
		p, c := w.proposalOf(t, id)
		if c.State != review.StateOpen || p.Approved() {
			t.Fatalf("change %+v, proposal %+v", c, p)
		}
	})
	t.Run("the proposal's head", func(t *testing.T) {
		t.Parallel()
		w, id := proposed(t)
		pv, err := w.s.Sync.PrepareLink(ctx, user, string(id))
		if err != nil {
			t.Fatal(err)
		}
		p, _ := w.proposalOf(t, id)
		p.HeadOID = w.repo.OID("main")
		if err := w.s.store.Update(ctx, func(tx *store.Tx) error { return tx.PutLinkProposal(p) }); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.Sync.ApproveLink(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
			t.Fatalf("err = %v, want ErrChanged", err)
		}
		p, c := w.proposalOf(t, id)
		if c.State != review.StateOpen || p.Approved() {
			t.Fatalf("change %+v, proposal %+v", c, p)
		}
	})
}

// The pull request is no longer the user's: the screen does not open.
func TestLinkPrepareRefusesAnotherAuthor(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	w.pulls.SetAuthor(3, "octocat")
	_, err := w.s.Sync.PrepareLink(ctx, user, string(id))
	var lb *app.LinkBlockedError
	if !errors.As(err, &lb) || !errors.Is(err, review.ErrLinkNotYours) {
		t.Fatalf("err = %v, want ErrLinkNotYours", err)
	}
}

// repo_meta (and the proposal) rewritten to another repository than the registered one,
// as a sandbox could: GitHub is not read.
func TestLinkPrepareReadsOnlyTheRegistered(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	db := w.rawDB(t)
	if _, err := db.Exec(`UPDATE repo_meta SET owner='octo', name='other'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE link_proposals SET repo='octo/other'`); err != nil {
		t.Fatal(err)
	}
	n := len(w.fake.Queries())
	if _, err := w.s.Sync.PrepareLink(ctx, user, string(id)); err == nil {
		t.Fatal("opened on another repository's registration")
	}
	if got := len(w.fake.Queries()); got != n {
		t.Errorf("GitHub was asked %d times", got-n)
	}
}

// The agents' side reaches none of it; the browser may not discard.
func TestLinkWriters(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	for _, by := range []actor.Actor{actor.AgentMCP("claude"), actor.AgentCLI} {
		if _, err := w.s.Sync.PrepareLink(ctx, by, string(id)); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s PrepareLink: %v", by, err)
		}
		if err := w.s.Sync.DiscardLinkProposal(ctx, by, string(id)); !errors.Is(err, actor.ErrUserOnly) {
			t.Errorf("%s DiscardLinkProposal: %v", by, err)
		}
	}
	if err := w.s.Sync.DiscardLinkProposal(ctx, actor.UserWeb, string(id)); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("user:web DiscardLinkProposal: %v", err)
	}
	if err := w.s.Sync.DiscardLinkProposal(ctx, user, string(id)); err != nil {
		t.Fatal(err)
	}
	if p, c := w.proposalOf(t, id); p.ChangeID != "" || c.State != review.StateOpen {
		t.Errorf("after discard: proposal %+v, change %+v", p, c)
	}
}
