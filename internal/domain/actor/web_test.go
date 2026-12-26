package actor

import (
	"errors"
	"testing"
)

// user:web (ADR 0112) is the user, but may only approve and prepare an approval: every
// other operation of the user's is the TUI's, refused with ErrTUIOnly; an agent's stays
// ErrAgentOnly.
func TestWebCan(t *testing.T) {
	if UserWeb.Kind() != KindUser || !UserWeb.IsUser() || UserWeb.IsAgent() {
		t.Fatalf("user:web is of kind %s", UserWeb.Kind())
	}
	web := map[Op]bool{OpApprove: true, OpApproveRespond: true, OpApproveMerge: true, OpApproveReview: true,
		OpApproveEdit: true, OpApproveLink: true, OpApproveAlignBase: true, OpRefresh: true, OpSync: true,
		OpExcludeGroupItem: true, OpDiscardGroup: true, OpPrepare: true, OpCleanup: true}
	agentOnly := map[Op]bool{OpMarkAddressed: true, OpRequestReview: true, OpProposeReviewers: true,
		OpProposeLink: true, OpProposeReview: true, OpTakeRequest: true, OpFinishRequest: true,
		OpGroupApprovals: true, OpWithdrawDraft: true, OpProposeStack: true}
	for _, op := range Ops {
		if got := UserWeb.Can(op); got != web[op] {
			t.Errorf("user:web Can(%s) = %v, want %v", op, got, web[op])
		}
		err := Check(UserWeb, op)
		switch {
		case web[op]:
			if err != nil {
				t.Errorf("Check(user:web, %s) = %v", op, err)
			}
		case op == OpAutoRequest:
			if !errors.Is(err, ErrAutoOnly) {
				t.Errorf("Check(user:web, %s) = %v, want ErrAutoOnly", op, err)
			}
			continue // no user's
		case op == OpApproveInTUI: // the browser may, another way
			if !errors.Is(err, ErrWebApproveNeedsProof) {
				t.Errorf("Check(user:web, %s) = %v, want ErrWebApproveNeedsProof", op, err)
			}
		case agentOnly[op]:
			if !errors.Is(err, ErrAgentOnly) {
				t.Errorf("Check(user:web, %s) = %v, want ErrAgentOnly", op, err)
			}
		default:
			if !errors.Is(err, ErrTUIOnly) {
				t.Errorf("Check(user:web, %s) = %v, want ErrTUIOnly", op, err)
			}
		}
		// The TUI's user keeps every operation of the user's.
		if !agentOnly[op] && !UserTUI.Can(op) {
			t.Errorf("user:tui may no longer %s", op)
		}
	}
	for _, s := range []string{"user:web ", "User:web", "user:web\n", "user:webx", "user:we", "‮user:web"} {
		if Actor(s).Kind() != KindUnknown {
			t.Errorf("%q is of kind %s", s, Actor(s).Kind())
		}
	}
}
