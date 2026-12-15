package review

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// The review's proposal (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 3.2・11 章).

var proposalAt = time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

func theirsChange() Change {
	return Change{ID: "chg_01", Role: RoleTheirs, State: StateOpen, HeadOID: strings.Repeat("a", 40)}
}

func TestNewReviewProposal(t *testing.T) {
	c := theirsChange()
	by := actor.AgentMCP("claude")
	p, err := NewReviewProposal(c, by, EventRequestChanges, SendModePending, "境界の値で落ちる", proposalAt)
	if err != nil {
		t.Fatal(err)
	}
	if p.ChangeID != c.ID || p.Event != EventRequestChanges || p.SendMode != SendModePending || p.Reason != "境界の値で落ちる" ||
		p.HeadOID != c.HeadOID || p.ProposedBy != by || !p.ProposedAt.Equal(proposalAt) || !p.Valid() || !p.Current(c) {
		t.Errorf("%+v", p)
	}
	// Either alone is a proposal.
	for _, tc := range [][2]string{{EventComment, ""}, {EventApprove, ""}, {"", SendModeSubmit}} {
		if _, err := NewReviewProposal(c, by, tc[0], tc[1], "", proposalAt); err != nil {
			t.Errorf("%v: %v", tc, err)
		}
	}
	if _, err := NewReviewProposal(c, by, "", "", strings.Repeat("x", MaxProposalReason), proposalAt); !errors.Is(err, ErrProposalEmpty) {
		t.Errorf("both empty: %v", err)
	}
	for _, tc := range []struct {
		name, event, mode, reason string
		want                      error
	}{
		{"lower event", "comment", "", "", ErrProposalEvent},
		{"dismiss", "DISMISS", "", "", ErrProposalEvent},
		{"event space", "COMMENT ", "", "", ErrProposalEvent},
		{"mode", "", "draft", "", ErrProposalSendMode},
		{"mode upper", "", "PENDING", "", ErrProposalSendMode},
		{"reason 1025", EventComment, "", strings.Repeat("x", MaxProposalReason+1), ErrProposalReason},
		{"reason NUL", EventComment, "", "a\x00b", ErrProposalReason},
		{"reason bad UTF-8", EventComment, "", "a\xffb", ErrProposalReason},
	} {
		if _, err := NewReviewProposal(c, by, tc.event, tc.mode, tc.reason, proposalAt); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	// 1,024 bytes are taken; a terminal's controls are kept (taken away when shown).
	if _, err := NewReviewProposal(c, by, EventComment, "", strings.Repeat("あ", 341)+"x", proposalAt); err != nil {
		t.Errorf("1024 bytes: %v", err)
	}
	if _, err := NewReviewProposal(c, by, EventComment, "", "\x1b[2J‮", proposalAt); err != nil {
		t.Errorf("controls: %v", err)
	}
	// A change without a head would have a proposal always of it.
	c.HeadOID = ""
	if _, err := NewReviewProposal(c, by, EventComment, "", "", proposalAt); !errors.Is(err, ErrProposalNoHead) {
		t.Errorf("no head: %v", err)
	}
}

func TestReviewProposalCurrentAndValid(t *testing.T) {
	c := theirsChange()
	p, err := NewReviewProposal(c, actor.AgentCLI, EventComment, "", "", proposalAt)
	if err != nil {
		t.Fatal(err)
	}
	pushed := c
	pushed.HeadOID = strings.Repeat("b", 40)
	if p.Current(pushed) {
		t.Error("current after a push")
	}
	other := c
	other.ID = "chg_02"
	if p.Current(other) {
		t.Error("current on another change")
	}
	for name, edit := range map[string]func(*ReviewProposal){
		"user writer":  func(p *ReviewProposal) { p.ProposedBy = actor.UserTUI },
		"web writer":   func(p *ReviewProposal) { p.ProposedBy = actor.UserWeb },
		"upper agent":  func(p *ReviewProposal) { p.ProposedBy = "AGENT:x" },
		"bad event":    func(p *ReviewProposal) { p.Event = "DISMISS" },
		"bad mode":     func(p *ReviewProposal) { p.SendMode = "later" },
		"both empty":   func(p *ReviewProposal) { p.Event, p.SendMode = "", "" },
		"bad head":     func(p *ReviewProposal) { p.HeadOID = "HEAD" },
		"no time":      func(p *ReviewProposal) { p.ProposedAt = time.Time{} },
		"long reason":  func(p *ReviewProposal) { p.Reason = strings.Repeat("x", MaxProposalReason+1) },
		"reason NUL":   func(p *ReviewProposal) { p.Reason = "\x00" },
		"empty writer": func(p *ReviewProposal) { p.ProposedBy = "" },
	} {
		q := p
		edit(&q)
		if q.Valid() {
			t.Errorf("%s: valid", name)
		}
	}
}

// The review's proposal is of another person's pull request only.
func TestCheckOpProposeReview(t *testing.T) {
	theirs := theirsChange()
	mine := Change{Role: RoleMine, State: StateOpen}
	if err := mine.CheckOp(actor.OpProposeReview); !errors.Is(err, ErrNotTheirs) {
		t.Errorf("mine: %v", err)
	}
	if err := theirs.CheckOp(actor.OpProposeReview); err != nil {
		t.Errorf("theirs: %v", err)
	}
}
