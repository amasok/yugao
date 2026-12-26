package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// An agent's proposal of what becomes of GitHub's stack when the pull request of one's own
// change is made (openspec/changes/archive/2026-12-26-stack-add-one design-agent.md): one a change, put by an
// agent (actor.OpProposeStack). Nothing is sent: it is only whether the row of the stack is
// in at first on the list of what to send, while it fits what is there; the user puts it in
// or out, and approves. The row is not trusted: one not of its form is read as none.

// What may be proposed. StackClear is no proposal: it takes away the one there is.
const (
	StackAdd   = "add"  // to the stack the pull request below is the top of
	StackNew   = "new"  // a new one with the pull request below
	StackNone  = "none" // no stack: joined by the base only
	StackClear = "clear"
)

// StackProposal is a row of stack_proposals.
type StackProposal struct {
	ChangeID ChangeID
	Choice   string // StackAdd | StackNew | StackNone
	// BaseBranch and Under are the change's base and the change right below it when it was
	// put ("" for none, of a StackNone only): yugao's own reading, not the agent's word.
	BaseBranch string
	Under      ChangeID
	ProposedBy actor.Actor
	ProposedAt time.Time
}

var (
	tStackChoice    = i18n.New("stack は add・new・none・clear のどれかです", "stack is one of add, new, none and clear")
	tStackPublished = i18n.New("PR を出したあとは、stack の案を置けません", "a stack cannot be proposed after the PR is opened")
	tStackNoUnder   = i18n.New("積む先がありません。set_base (yugao review base --set) で、下にする自分の変更のブランチを選んでください",
		"there is nothing to stack on: choose the branch of your own change below with set_base (yugao review base --set)")
	tStackBase = i18n.New("base のブランチの名前がこの形では、stack の案を置けません", "a stack cannot be proposed on a base branch of this name")

	// ErrStackChoice is a proposal of a stack that is none of the four values.
	ErrStackChoice = i18n.Errorf(tStackChoice)
	// ErrStackPublished is a proposal of a stack on a change with a pull request.
	ErrStackPublished = i18n.Errorf(tStackPublished)
	// ErrStackNoUnder is StackAdd or StackNew on a change with none of one's own below it.
	ErrStackNoUnder = i18n.Errorf(tStackNoUnder)
	errStackBase    = i18n.Errorf(tStackBase)
)

// ValidStackChoice reports whether s may be given: a proposal, or StackClear.
func ValidStackChoice(s string) bool { return s == StackClear || validStack(s) }

func validStack(s string) bool { return s == StackAdd || s == StackNew || s == StackNone }

// CheckStackProposable is nil when a stack may be proposed on c, or the proposal taken
// away: one's own, open, and before its pull request.
func (c *Change) CheckStackProposable() error {
	if err := c.CheckOp(actor.OpProposeStack); err != nil {
		return err
	}
	switch {
	case c.State == StateClosed:
		return ErrChangeClosed
	case c.State != StateOpen, c.PRNumber != 0, c.PRNodeID != "":
		return ErrStackPublished
	}
	return nil
}

// NewStackProposal is by's proposal of choice on c, over under: the live change of one's own
// whose branch is c's base ("" for none). The writer is checked by the use case (actor.Check).
func NewStackProposal(c Change, by actor.Actor, choice string, under ChangeID, now time.Time) (StackProposal, error) {
	if !validStack(choice) {
		return StackProposal{}, ErrStackChoice
	}
	if err := c.CheckStackProposable(); err != nil {
		return StackProposal{}, err
	}
	switch {
	case under == "" && choice != StackNone:
		return StackProposal{}, ErrStackNoUnder
	case !ValidRef(c.BaseBranch):
		return StackProposal{}, errStackBase
	}
	return StackProposal{ChangeID: c.ID, Choice: choice, BaseBranch: c.BaseBranch, Under: under, ProposedBy: by, ProposedAt: now}, nil
}

// Valid reports whether p is of a proposal's form (a row read back may not be).
func (p StackProposal) Valid() bool {
	return ValidID(PrefixChange, string(p.ChangeID)) && validStack(p.Choice) && ValidRef(p.BaseBranch) &&
		(p.Under == "" && p.Choice == StackNone || ValidID(PrefixChange, string(p.Under))) &&
		p.ProposedBy.IsAgent() && !p.ProposedAt.IsZero()
}
