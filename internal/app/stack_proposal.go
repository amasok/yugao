package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// An agent's proposal of what becomes of GitHub's stack when the pull request of one's own
// change is made (openspec/changes/archive/2026-12-26-stack-add-one design-agent.md). Putting it sends nothing
// and asks GitHub nothing. All it does is choose whether the row of the stack is in at first
// (stackFirst), while it fits what the screen read: what the user chose at an approval before
// comes first, and what is approved is what the screen shows, never the proposal.

var (
	tAskBaseMoved  = i18n.New("案のあとに base が変わりました", "the base changed after it was proposed")
	tAskUnderMoved = i18n.New("案のあとに下の変更が変わりました", "the change below changed after it was proposed")
	tAskInNone     = i18n.New("#%d は stack に入っていません", "#%d is in no stack")
	tAskInOne      = i18n.New("#%d はもう stack に入っています", "#%d is in a stack already")

	// What approval show says of the stack (stackNote).
	tNoteStack     = i18n.New("GitHub の stack に足すかは、承認の画面で選びます", "whether it is added to a GitHub stack is chosen on the screen that approves it")
	tNoteStackAdd  = i18n.New("agent の案: GitHub の stack に足す (使うかは承認の画面で決まります)", "the agent proposes to add it to the GitHub stack (whether that is used is decided on the screen that approves it)")
	tNoteStackNew  = i18n.New("agent の案: 新しい GitHub の stack を作る (使うかは承認の画面で決まります)", "the agent proposes a new GitHub stack (whether that is used is decided on the screen that approves it)")
	tNoteStackNone = i18n.New("agent の案: GitHub の stack にしない (使うかは承認の画面で決まります)", "the agent proposes no GitHub stack (whether that is used is decided on the screen that approves it)")
)

// stackNote is what approval show says of the stack on the screen to publish change id, on
// under: where the user has it to choose, or an agent's proposal has something to say there
// ("": neither). It is of this repository's store alone: whether GitHub has a stack to add to
// is not known, and not said.
func (p approvalLocal) stackNote(ctx context.Context, id review.ChangeID, under layersUnder, now time.Time) (termsafe.Text, error) {
	ask, err := p.stackAsk(ctx, id, now)
	if err != nil {
		return "", err
	}
	below := len(under.ids) == 0 && len(under.under) > 0 && under.under[0].Section == readmodel.StackSectionMine && under.under[0].Number > 0 &&
		under.under[0].State != readmodel.StackMerged && under.under[0].State != readmodel.StackClosed
	var t i18n.Text
	switch {
	case ask.choice == review.StackNone && (below || len(under.ids) > 0):
		t = tNoteStackNone
	case ask.choice == review.StackAdd && len(under.ids) == 0:
		t = tNoteStackAdd
	case ask.choice == review.StackNew && len(under.ids) == 0:
		t = tNoteStackNew
	case below:
		t = tNoteStack
	default:
		return "", nil
	}
	return termsafe.TextOf(t.In(i18n.Default())), nil
}

// ProposeStackInput is a proposal of the stack: Choice is one of review.StackAdd, StackNew,
// StackNone and StackClear. Title and Body, when given, are written with it: all or nothing.
type ProposeStackInput struct {
	Choice      string
	Title, Body *string
}

// ProposeStack puts an agent's proposal of the stack on one's own change before its pull
// request (or takes it away), with the title and body when they are given
// (UpdateDescription's).
func (r *Review) ProposeStack(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, in ProposeStackInput) (review.Change, error) {
	if err := actor.Check(by, actor.OpProposeStack); err != nil {
		return review.Change{}, err
	}
	if in.Title != nil || in.Body != nil {
		if err := actor.Check(by, actor.OpUpdateDescription); err != nil {
			return review.Change{}, err
		}
	}
	return r.describe(ctx, by, lane, changeRef, describeInput{title: in.Title, body: in.Body, stack: &in.Choice})
}

// proposeStack writes choice on c as tx has it. A stack to add to or to make is refused
// when nothing of one's own is below: the base is what says on what (SetBase).
func proposeStack(tx Tx, c review.Change, by actor.Actor, choice string, now time.Time) error {
	if err := c.CheckStackProposable(); err != nil {
		return err
	}
	if choice == review.StackClear {
		return tx.ClearStackProposal(c.ID, now)
	}
	under, err := changeBelow(tx, c, now)
	if err != nil {
		return err
	}
	p, err := review.NewStackProposal(c, by, choice, under, now)
	if err != nil {
		return inputErr("stack", err)
	}
	return tx.PutStackProposal(p)
}

// changeBelow is the live change of one's own right below c, whose branch is c's base, as
// layersUnder finds it ("": there is none).
func changeBelow(tx ReadTx, c review.Change, now time.Time) (review.ChangeID, error) {
	entries, err := stackEntries(tx, now, nil)
	if err != nil {
		return "", err
	}
	layers, _ := downFrom(entries, string(c.ID))
	if len(layers) < 2 {
		return "", nil
	}
	id, err := review.ParseChangeID(layers[1].ChangeID)
	if err != nil {
		return "", nil // (a layer of no change here)
	}
	b, err := tx.Change(id)
	if err != nil {
		return "", err
	}
	if b.IsTheirs() || b.State == review.StateClosed || b.HeadBranch != c.BaseBranch {
		return "", nil
	}
	return id, nil
}

// proposedStack is change c's proposal as the agents read it (nil: none).
func proposedStack(tx ReadTx, c review.Change) (*readmodel.ProposedStack, error) {
	if c.CheckStackProposable() != nil {
		return nil, nil
	}
	p, ok, err := tx.StackProposal(c.ID)
	if err != nil || !ok {
		return nil, err
	}
	return readmodel.FromStackProposal(p), nil
}

// stackAsk is a change's proposal, and why it is of another place than the change is at now
// ("": it is not).
type stackAsk struct {
	choice string // "": there is none
	moved  termsafe.Text
}

// stackAsk reads change id's proposal with where the change is, of one reading.
func (p approvalLocal) stackAsk(ctx context.Context, id review.ChangeID, now time.Time) (stackAsk, error) {
	var out stackAsk
	err := p.store.View(ctx, func(tx ReadTx) error {
		x, ok, err := tx.StackProposal(id)
		if err != nil || !ok {
			return err
		}
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		under, err := changeBelow(tx, c, now)
		if err != nil {
			return err
		}
		out.choice = x.Choice
		switch {
		case c.BaseBranch != x.BaseBranch:
			out.moved = termsafe.TextOf(tAskBaseMoved.In(i18n.Default()))
		case under != x.Under:
			out.moved = termsafe.TextOf(tAskUnderMoved.In(i18n.Default()))
		}
		return nil
	})
	return out, err
}

// makes reports whether the proposal is to put the pull request in a stack.
func (a stackAsk) makes() bool { return a.choice == review.StackAdd || a.choice == review.StackNew }

// on is what comes of the proposal on st, whose stack was read from GitHub.
func (a stackAsk) on(st readmodel.PublishStack) readmodel.StackAdvice {
	out := readmodel.StackAdvice{Choice: a.choice, Why: a.moved}
	if !a.makes() || a.moved != "" {
		return out
	}
	l, with := i18n.Default(), 0
	if len(st.With) > 0 {
		with = st.With[len(st.With)-1].Number // (the one right below)
	}
	switch {
	case !st.CanStack:
		out.Why = st.Why
	case a.choice == review.StackAdd && (st.AddTo == 0 || len(st.With) != 1):
		out.Why = termsafe.TextOf(tAskInNone.F(l, with))
	case a.choice == review.StackNew && st.AddTo > 0:
		out.Why = termsafe.TextOf(tAskInOne.F(l, st.With[0].Number)) // (its top)
	}
	return out
}

// noStack is out, a pull request published alone where there is no stack to put it in, with
// a row of the stack that cannot be picked when one was proposed: it says why (why, or that
// the change is at another place now).
func (a stackAsk) noStack(out readmodel.PublishPreview, st readmodel.PublishStack, why termsafe.Text) readmodel.PublishPreview {
	if why != "" {
		a.moved = "" // (it says more: a pull request below merged, its change is closed too)
	}
	st.CanStack, st.Stack, st.Why = false, false, why
	st.Advice = a.on(st)
	if !a.makes() || st.Advice.Why == "" {
		return out
	}
	st.Why, out.Stack = st.Advice.Why, &st
	return out
}
