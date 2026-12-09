package app

import (
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// ErrWebApproveNeedsProof is why Approve, ApproveRespond, ApproveMerge and ApproveReview
// refuse user:web: the browser approves only through the passkey's check
// (openspec/changes/archive/2026-12-07-web-approval design.md 2 章・4.3, ADR 0112).
var ErrWebApproveNeedsProof = i18n.Errorf(tWebApproveNeedsProof)

// refuseWebApprove is the check of the TUI's approvals (design.md 2 章: Approve* refuse
// user:web).
func refuseWebApprove(by actor.Actor) error {
	if by == actor.UserWeb {
		return ErrWebApproveNeedsProof
	}
	return nil
}

// tuiOnly refuses a user who is not the TUI's (user:web) a public method of an operation
// webOps holds only for an approval's preparation (design.md 2 章: the confirmation screen
// reads the head again and syncs inside Prepare*, never through these). An agent is left
// to actor.Check.
func tuiOnly(by actor.Actor) error {
	if by.IsUser() && by != actor.UserTUI {
		return actor.ErrTUIOnly
	}
	return nil
}
