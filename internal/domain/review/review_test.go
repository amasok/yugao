package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

var t0 = time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

func newChange() Change {
	return Change{ID: "chg_01J00000000000000000000000", HeadOID: strings.Repeat("a", 40), Turn: TurnUser, State: StateOpen}
}

// The turn goes user → agent (HandOff) → user (RequestReview), with one round each time.
func TestTurns(t *testing.T) {
	c := newChange()
	if _, err := c.HandOff(false, t0); !errors.Is(err, ErrNothingToHandOff) {
		t.Fatalf("HandOff with nothing = %v", err)
	}
	if c.Turn != TurnUser || c.Round != 0 {
		t.Fatalf("changed after a refused hand-off: %+v", c)
	}
	if err := c.RequestReview(&Round{}, "", t0); !errors.Is(err, ErrUserTurn) {
		t.Fatalf("RequestReview on the user's turn = %v", err)
	}
	r, err := c.HandOff(true, t0)
	if err != nil {
		t.Fatal(err)
	}
	if c.Turn != TurnAgent || c.Round != 1 || r.Number != 1 || c.ReviewedOID != c.HeadOID || r.HandedOffOID != c.HeadOID {
		t.Fatalf("after HandOff: %+v %+v", c, r)
	}
	if _, err := c.HandOff(true, t0); !errors.Is(err, ErrAgentTurn) {
		t.Fatalf("HandOff on the agent's turn = %v", err)
	}
	c.HeadOID = strings.Repeat("b", 40)
	if err := c.RequestReview(&r, "2 件直しました", t0); err != nil {
		t.Fatal(err)
	}
	if c.Turn != TurnUser || !r.Closed() || r.ClosedBy != ClosedByRequest || r.RequestedOID != c.HeadOID || r.Message != "2 件直しました" {
		t.Fatalf("after RequestReview: %+v %+v", c, r)
	}
	if err := c.TakeBack(&r, t0); !errors.Is(err, ErrUserTurn) {
		t.Fatalf("TakeBack on the user's turn = %v", err)
	}
	r2, _ := c.HandOff(true, t0)
	if err := c.TakeBack(&r2, t0); err != nil || r2.ClosedBy != ClosedByTakeBack || c.Turn != TurnUser || c.Round != 2 {
		t.Fatalf("TakeBack = %v, %+v %+v", err, c, r2)
	}
}

func TestClosedChangeDoesNotMove(t *testing.T) {
	c := newChange()
	if err := c.Close(t0); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(t0); !errors.Is(err, ErrChangeClosed) {
		t.Errorf("Close twice = %v", err)
	}
	if _, err := c.HandOff(true, t0); !errors.Is(err, ErrChangeClosed) {
		t.Errorf("HandOff closed = %v", err)
	}
	title := "x"
	if err := c.UpdateDescription(&title, nil, t0); !errors.Is(err, ErrChangeClosed) {
		t.Errorf("UpdateDescription closed = %v", err)
	}
}

func TestThreadStates(t *testing.T) {
	th := Thread{State: ThreadOpen}
	if err := th.Reopen(t0); !errors.Is(err, ErrAlreadyOpen) {
		t.Errorf("Reopen open = %v", err)
	}
	if err := th.Resolve(t0); err != nil || th.State != ThreadResolved {
		t.Errorf("Resolve = %v, %s", err, th.State)
	}
	if err := th.Resolve(t0); !errors.Is(err, ErrAlreadyResolved) {
		t.Errorf("Resolve twice = %v", err)
	}
	if !th.ReopenForUserReply(t0) || th.State != ThreadOpen || th.ReopenForUserReply(t0) {
		t.Errorf("ReopenForUserReply: %s", th.State)
	}
}

func TestComments(t *testing.T) {
	user, err := NewComment("cm_1", "th_1", actor.UserTUI, "直して", 3, t0)
	if err != nil || user.State != Draft || user.Round != 0 {
		t.Fatalf("user's comment = %+v, %v", user, err)
	}
	agent, err := NewComment("cm_2", "th_1", actor.AgentCLI, "直しました", 3, t0)
	if err != nil || agent.State != SentLocal || agent.Round != 3 {
		t.Fatalf("agent's comment = %+v, %v", agent, err)
	}
	if user.VisibleTo(actor.AgentCLI) || !user.VisibleTo(actor.UserTUI) || !agent.VisibleTo(actor.UserTUI) {
		t.Error("visibility of a draft")
	}
	if err := user.Edit(actor.AgentCLI, "x", t0); !errors.Is(err, ErrNotYourDraft) {
		t.Errorf("agent edits the user's draft = %v", err)
	}
	if err := agent.Edit(actor.AgentCLI, "x", t0); !errors.Is(err, ErrNotDraft) {
		t.Errorf("edit a sent comment = %v", err)
	}
	th := Thread{State: ThreadOpen}
	if NeedsAgent(th, []Comment{user}, GHSide{}) {
		t.Error("a draft makes the thread need the agent")
	}
	user.Send(1, t0)
	if !NeedsAgent(th, []Comment{agent, user}, GHSide{}) || NeedsAgent(th, []Comment{user, agent}, GHSide{}) {
		t.Error("NeedsAgent by the last sent comment")
	}
	th.State = ThreadAddressed
	if NeedsAgent(th, []Comment{agent, user}, GHSide{}) {
		t.Error("an addressed thread needs the agent")
	}
}

func TestLimits(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"body max", ValidateCommentBody(strings.Repeat("a", MaxCommentBytes)), nil},
		{"body too long", ValidateCommentBody(strings.Repeat("a", MaxCommentBytes+1)), ErrBodyTooLong},
		{"body empty", ValidateCommentBody(" \n"), ErrBodyEmpty},
		{"body bad utf-8", ValidateCommentBody("a\xff"), ErrNotUTF8},
		{"title max", ValidateTitle(strings.Repeat("あ", MaxTitleRunes)), nil},
		{"title too long", ValidateTitle(strings.Repeat("あ", MaxTitleRunes+1)), ErrTitle},
		{"title two lines", ValidateTitle("a\nb"), ErrTitle},
		{"title escape", ValidateTitle("a\x1b[2J"), ErrTitle},
		{"title empty", ValidateTitle(""), ErrTitle},
		{"description max", ValidateDescription(strings.Repeat("a", MaxDescriptionBytes)), nil},
		{"description too long", ValidateDescription(strings.Repeat("a", MaxDescriptionBytes+1)), ErrDescription},
		{"description empty", ValidateDescription(""), nil},
	} {
		if !errors.Is(tc.err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, tc.err, tc.want)
		}
	}
}

func TestIDs(t *testing.T) {
	if !ValidID(PrefixThread, "th_01J8Z2DWC614PJ03VKDSHABH94") {
		t.Error("a valid thread id")
	}
	for _, s := range []string{"th_01J8Z2DWC614PJ03VKDSHABH9", "th_01J8Z2DWC614PJ03VKDSHABH9I", "chg_01J8Z2DWC614PJ03VKDSHABH94",
		"th_01j8z2dwc614pj03vkdshabh94", "th_01J8Z2DWC614PJ03VKDSHABH94\n", "' OR 1=1 --"} {
		if ValidID(PrefixThread, s) {
			t.Errorf("ValidID(%q)", s)
		}
	}
	if !ValidOID(strings.Repeat("a", 40)) || ValidOID("-"+strings.Repeat("a", 39)) || ValidOID("HEAD") {
		t.Error("ValidOID")
	}
}
