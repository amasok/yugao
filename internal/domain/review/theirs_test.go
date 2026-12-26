package review

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// On another person's pull request the operations of one's own are refused, whoever asks;
// the local round trip is not.
func TestTheirsRefusesTheOperationsOfOnesOwn(t *testing.T) {
	theirs := Change{Role: RoleTheirs, State: StateOpen}
	mine := Change{Role: RoleMine, State: StateOpen}
	for _, op := range []actor.Op{actor.OpUpdateDescription, actor.OpProposeReviewers, actor.OpApprove, actor.OpApproveMerge,
		actor.OpProposeStack, actor.OpFastForward, actor.OpLinkPR, actor.OpApproveRespond, actor.OpApproveEdit} {
		if err := theirs.CheckOp(op); !errors.Is(err, ErrTheirs) {
			t.Errorf("theirs %s: %v", op, err)
		}
		if err := mine.CheckOp(op); err != nil {
			t.Errorf("mine %s: %v", op, err)
		}
	}
	// The review of another person's pull request is theirs only (stage 3).
	if err := mine.CheckOp(actor.OpApproveReview); !errors.Is(err, ErrNotTheirs) {
		t.Errorf("mine approve_review: %v", err)
	}
	for _, op := range []actor.Op{actor.OpComment, actor.OpHandOff, actor.OpRequestReview, actor.OpMarkAddressed, actor.OpClose,
		actor.OpTakeBack, actor.OpResolve, actor.OpReopen, actor.OpSync, actor.OpRefresh, actor.OpStartReview,
		actor.OpDraftReply, actor.OpPickReply, actor.OpApproveReview} {
		if err := theirs.CheckOp(op); err != nil {
			t.Errorf("theirs %s: %v", op, err)
		}
	}
	if err := theirs.UpdateDescription(new(string), nil, time.Now()); !errors.Is(err, ErrTheirs) {
		t.Errorf("UpdateDescription: %v", err)
	}
}

// An open theirs change is synced; an open one of one's own is not (it has no pull request
// yet), a published one is.
func TestTheirsIsSynced(t *testing.T) {
	for _, c := range []struct {
		role  Role
		state State
		want  bool
	}{
		{RoleTheirs, StateOpen, true}, {RoleTheirs, StatePublished, false}, {RoleTheirs, StateClosed, false},
		{RoleMine, StateOpen, false}, {RoleMine, StatePublished, true},
	} {
		ch := Change{Role: c.role, State: c.state}
		if got := ch.Synced(); got != c.want {
			t.Errorf("%s %s: %v", c.role, c.state, got)
		}
	}
	now := time.Now()
	ch := Change{Role: RoleTheirs, State: StateOpen}
	if !ch.CloseTheirs(now) || ch.State != StateClosed || ch.ClosedBy != ClosedByGitHub {
		t.Errorf("CloseTheirs: %+v", ch)
	}
	mine := Change{Role: RoleMine, State: StateOpen}
	if mine.CloseTheirs(now) || mine.State != StateOpen {
		t.Errorf("CloseTheirs on mine: %+v", mine)
	}
}

// The link of another person's pull request is signed over v2 with the role: the same
// values of one's own make another message, so a role written over in the store does not
// check out.
func TestTheirsLinkMessageNamesTheRole(t *testing.T) {
	m := RepoMeta{Owner: "Octo", Name: "Hello"}
	c := Change{ID: "chg_1", Role: RoleTheirs, PRNumber: 3, PRNodeID: "PR_3", HeadBranch: "fix", BaseBranch: "main"}
	theirs := LinkOf(c, m).Message()
	c.Role = RoleMine
	mine := LinkOf(c, m).Message()
	if !bytes.HasPrefix(theirs, []byte(LinkV2+"\x00")) || !bytes.HasSuffix(theirs, []byte("\x00theirs")) {
		t.Errorf("theirs = %q", theirs)
	}
	if !bytes.HasPrefix(mine, []byte(LinkV1+"\x00")) || bytes.Equal(mine, theirs) {
		t.Errorf("mine = %q", mine)
	}
}
