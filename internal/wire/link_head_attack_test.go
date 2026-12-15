package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The proposal is put again (the same PR, only the head's oid another) after the browser's
// passkey check: the approval links nothing. (#169)
func TestAttackLinkWebProposalPutAgainAfterProof(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	_, pv := webLinkScreen(t, f, id)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if _, err := f.rawDB(t).Exec(`UPDATE link_proposals SET head_oid = ?`, w.repo.OID("main")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Fatal("linked a proposal put again of another oid")
	}
	p, c := f.proposalOf(t, id)
	if c.State != review.StateOpen || c.PRNumber != 0 || p.Approved() {
		t.Fatalf("change %+v proposal %+v", c, p)
	}
	if n := f.webApprovalCount(t); n != 0 {
		t.Errorf("web_approvals = %d", n)
	}
}

// The proposal's head oid is rewritten between the read of the pull request and the write
// (inside the transaction's window): nothing is linked.
func TestAttackLinkApproveProposalOIDRewrittenBetweenReadAndWrite(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	db := f.rawDB(t)
	other := f.repo.OID("main")
	s, ht := f.hooked(t, func() {
		if _, err := db.Exec(`UPDATE link_proposals SET head_oid = ?`, other); err != nil {
			t.Errorf("rewrite: %v", err)
		}
	})
	pv, err := s.Sync.PrepareLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	ht.armed = true
	if _, err := s.Sync.ApproveLink(ctx, user, pv); err == nil {
		t.Fatal("linked on a proposal whose oid changed between the read and the write")
	}
	if _, c := f.proposalOf(t, review.ChangeID(f.change)); c.State == review.StatePublished || c.PRNumber != 0 {
		t.Errorf("change linked: %+v", c)
	}
}

// A proposal whose proposed_by hides a character is no proposal: putting it again
// (start_review {pr}) and approving it end in words, not an internal English error, and
// link nothing.
func TestAttackLinkHiddenWriterProposalIsRefusedInWords(t *testing.T) {
	t.Parallel()
	f := proposedOwn(t)
	pv, err := f.s.Sync.PrepareLink(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.rawDB(t).Exec(`UPDATE link_proposals SET proposed_by = 'agent:mcp:clau' || char(27) || 'de'`); err != nil {
		t.Fatal(err)
	}
	_, aerr := f.s.Sync.PrepareLink(ctx, user, f.change)
	if aerr == nil {
		t.Fatal("the screen opened for a hidden writer's proposal")
	}
	_, apErr := f.s.Sync.ApproveLink(ctx, user, pv)
	if apErr == nil {
		t.Fatal("approved a hidden writer's proposal")
	}
	if _, c := f.proposalOf(t, review.ChangeID(f.change)); c.PRNumber != 0 {
		t.Errorf("linked: %+v", c)
	}
	for name, err := range map[string]error{"prepare": aerr, "approve": apErr} {
		msg := i18n.Message(i18n.Ja, err)
		if msg == "" || !hasNonASCII(msg) || strings.Contains(strings.ToLower(msg), "sql") {
			t.Errorf("%s: not in words: %q", name, msg)
		}
	}
	// Put again: a new, clean proposal replaces it (no English internal error), and it is
	// the one the screen opens for.
	if _, err := f.propose(t, 3); err != nil {
		t.Errorf("start_review {pr} after the hidden proposal: %q", i18n.Message(i18n.Ja, err))
	}
	if _, err := f.s.Sync.PrepareLink(ctx, user, f.change); err != nil {
		t.Errorf("the screen after the proposal is put again: %v", err)
	}
}

func hasNonASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}
