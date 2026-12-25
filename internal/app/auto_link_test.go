package app

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// GitHub is not asked again about one change in autoLinkGap, nor ever about a proposal it
// was asked about until its contents change (design-link.md 2 章).
func TestAutoLinkGap(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	clock := newClock(now)
	s := &Sync{deps: deps{clock: clock}}
	plain := autoStore{c: review.Change{HeadBranch: "feat/x", BaseBranch: "main"}}
	proposed := plain
	proposed.proposal = &review.LinkProposal{Repo: "octo/hello", Number: 3, NodeID: "PR_3", ProposedAt: now}
	asked := func(st autoStore) bool { _, ok := s.lastAutoTry("chg_1", st); return !ok }
	try := func(st autoStore, read bool) {
		s.putAutoTry("chg_1", autoTry{at: clock.Now(), head: st.c.HeadBranch, base: st.c.BaseBranch, proposal: proposalKey(st.proposal), read: read,
			res: AutoLinkResult{Number: 3}})
	}

	if !asked(plain) {
		t.Error("never looked at, and not asked")
	}
	try(plain, true)
	if res, ok := s.lastAutoTry("chg_1", plain); !ok || res.Number != 3 {
		t.Errorf("what was found is not told again: %+v %v", res, ok)
	}
	if !asked(proposed) {
		t.Error("a proposal made since is not looked at")
	}
	moved := plain
	moved.c.BaseBranch = "dev"
	if !asked(moved) {
		t.Error("another base is not looked at")
	}
	clock.add(autoLinkGap - time.Second)
	if asked(plain) {
		t.Error("asked again before the gap")
	}
	clock.add(time.Second)
	if !asked(plain) {
		t.Error("not asked after the gap")
	}

	try(proposed, true)
	clock.add(time.Hour)
	if asked(proposed) {
		t.Error("the same proposal is asked about again")
	}
	other := proposed
	other.proposal = &review.LinkProposal{Repo: "octo/hello", Number: 3, NodeID: "PR_3", ProposedAt: now.Add(time.Minute)}
	if !asked(other) {
		t.Error("a proposal of other contents is not looked at")
	}
	// GitHub not read: tried again after the gap.
	try(proposed, false)
	if asked(proposed) {
		t.Error("asked again at once after a failure")
	}
	clock.add(autoLinkGap)
	if !asked(proposed) {
		t.Error("never asked again after a failure")
	}
	s.forgetTries("chg_1")
	if !asked(plain) {
		t.Error("forgotten, and not asked")
	}
}
