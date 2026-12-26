package tui

// The row of the list of what to send that puts the pull request made in a stack of GitHub's
// with those below it (openspec/changes/archive/2026-12-26-stack-add-one design.md 2・5 章): beside the row of
// the pull request, and by itself once that is made and only the stack is left.

import (
	"context"
	"errors"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	tToSendStack      = i18n.New("stack", "stack")
	tToSendStackAdd   = i18n.New("#%[1]d の stack に足す (%[2]d 枚)", "add to the stack of #%[1]d (%[2]d in all)")
	tToSendStackAddN  = i18n.New("#%[1]d の stack に %[2]d 枚足す (%[3]d 枚)", "add %[2]d to the stack of #%[1]d (%[3]d in all)")
	tToSendStackNew   = i18n.New("#%[1]d と stack にする (%[2]d 枚)", "make a stack with #%[1]d (%[2]d in all)")
	tToSendStackNo    = i18n.New("足せません", "cannot be added")
	tToSendStackAfter = i18n.New("PR ができたあと、GitHub の stack に入れます", "put in the GitHub stack once the pull request is made")
	tToSendStackAlso  = i18n.New("%s とこの PR を足します", "%s and this pull request are added")
	tToSendStackFresh = i18n.New("#%d はまだ stack に入っていません。入れると、新しい stack を作ります", "#%d is in no stack yet: put in, this makes a new one")
	tToSendStackAll   = i18n.New("%s とこの PR で、新しい stack を作ります", "%s and this pull request make a new stack")
	tToSendStackJoin  = i18n.New("・", ", ")

	tToSendStackHeadAdd = i18n.New("GitHub の stack に足す (全部で %d 枚)", "add to the GitHub stack (%d in all)")
	tToSendStackHeadNew = i18n.New("GitHub の stack を作る (全部で %d 枚)", "make a GitHub stack (%d in all)")
	tToSendStackThis    = i18n.New("この PR", "this PR")
	tToSendStackNow     = i18n.New("いまから", "goes now")
	tToSendStackOut     = i18n.New("外すと、PR は出して base でつなぐだけです。", "Taken out, the pull request is made and only joined by its base.")
	tToSendStackIn      = i18n.New("いまは入れません。PR は出して、base でつなぐだけです (space で入れる)。", "It is out: the pull request is made and only joined by its base (space puts it in).")
	tToSendStackKeeps   = i18n.New("足せなかったときも、PR は残ります。", "The pull request stays even when it cannot be added.")
	tToSendStackKeepsN  = i18n.New("作れなかったときも、PR は残ります。", "The pull request stays even when the stack cannot be made.")
	tToSendStackPlain   = i18n.New("PR は出せます。base でつなぐだけになります。", "The pull request can be made: it is only joined by its base.")

	// An agent's proposal of it (design-agent.md 3 章): never a word of the agent's own.
	tStackAsked     = i18n.New("agent の案", "the agent's proposal")
	tStackAskedSays = i18n.New("agent の案 ・ %s", "the agent's proposal · %s")
	tStackAskedNone = i18n.New("agent の案: stack にしない", "the agent proposes no stack")
	tStackAskedNot  = i18n.New("agent の案は使いません: %s", "the agent's proposal is not used: %s")
	tStackAskedAdd  = i18n.New("前の承認の選びのままにしました (agent の案: stack に足す)", "as you chose at the approval before (the agent proposes to add it to the stack)")
	tStackAskedNew  = i18n.New("前の承認の選びのままにしました (agent の案: 新しい stack を作る)", "as you chose at the approval before (the agent proposes a new stack)")
	tStackAskedOut  = i18n.New("前の承認の選びのままにしました (agent の案: stack にしない)", "as you chose at the approval before (the agent proposes no stack)")

	// Only the stack is left.
	tToSendStackLeftAdd  = i18n.New("#%d の stack に足す", "add to the stack of #%d")
	tToSendStackLeftNew  = i18n.New("#%d と stack にする", "make a stack with #%d")
	tToSendStackLeftMade = i18n.New("出した %d 枚を stack にする", "make the %d opened a stack")
	tToSendStackAgain    = i18n.New("y もう一度 (PR は作り直しません)", "y again (the pull request is not made anew)")
	tToSendStackGiveUp   = i18n.New("x やめる (PR は base でつながったままです)", "x give up (the pull request stays joined by its base)")
	tToSendStackUnasked  = i18n.New("レビューの依頼 (%s) もまだです。やめると (x)、依頼も送りません", "the review request (%s) is not sent yet either: x gives it up too")
	tToSendStackMerge    = i18n.New("stack の行を送るか、x でやめたあと", "once the row of the stack is sent, or given up with x")
	tToSendStackDone     = i18n.New("GitHub の stack に入れました", "put in the GitHub stack")
	tToSendStackFailed   = i18n.New("stack はもう一度送れませんでした (ほかは承認しました): %s", "the stack could not be sent again (the rest is approved): %s")

	tToSendOneLayer = i18n.New("下の PR はもう出ています。この 1 枚は「送るもの」から送ります", "those below are open already: this one is sent from this list")
)

// besidePR reports whether r is one of what goes along with the making of the pull request,
// by the user's own choice only: whom to ask, and the stack.
func besidePR(r readmodel.SendRow) bool {
	return r.Kind == readmodel.SendRowRequest || r.Kind == readmodel.SendRowStack && r.Op == nil
}

// newStack is what the pull request to be made may go in by r (nil: r is not of that).
func (v *sendView) newStack(r readmodel.SendRow) *readmodel.PublishStack {
	if r.Kind != readmodel.SendRowStack || r.Op != nil || v.list.Publish == nil {
		return nil
	}
	return v.list.Publish.Stack
}

// withNumbers are the pull requests with, in words.
func withNumbers(l i18n.Lang, with []readmodel.PublishWith) string {
	ns := make([]string, 0, len(with))
	for _, x := range with {
		ns = append(ns, "#"+itoa(x.Number))
	}
	return strings.Join(ns, tToSendStackJoin.In(l))
}

// stackWhat is the row of the stack in a line.
func (v *sendView) stackWhat(l i18n.Lang, r readmodel.SendRow) string {
	if r.Op != nil {
		return stackLeftWhat(l, r.Op.Stack)
	}
	st := v.newStack(r)
	switch {
	case st == nil:
		return ""
	case !st.CanStack || len(st.With) == 0:
		return tToSendStackNo.In(l)
	case st.AddTo > 0 && len(st.With) == 1:
		return tToSendStackAdd.F(l, st.With[0].Number, st.Size)
	case st.AddTo > 0:
		return tToSendStackAddN.F(l, st.With[0].Number, len(st.With), st.Size) // (those over the first, and this one)
	}
	return tToSendStackNew.F(l, st.With[len(st.With)-1].Number, st.Size)
}

// stackLeftWhat is what an operation approved does with the stack.
func stackLeftWhat(l i18n.Lang, s *readmodel.SendStack) string {
	switch {
	case s == nil:
		return ""
	case s.Of == 0:
		return tToSendStackLeftMade.F(l, s.Layers)
	case s.Adds:
		return tToSendStackLeftAdd.F(l, s.Of)
	}
	return tToSendStackLeftNew.F(l, s.Of)
}

// stackUnasked says of the stack left whose reviews are not asked for yet either: they go, or
// are given up, with it ("": none is).
func stackUnasked(l i18n.Lang, r readmodel.SendRow) string {
	if r.Op == nil || r.Op.Stack == nil {
		return ""
	}
	return unaskedWarning(l, r.Op.Stack.Unasked)
}

// unaskedWarning says that names, the reviewers of a stack left, are not asked yet ("": none).
func unaskedWarning(l i18n.Lang, names []termsafe.Text) string {
	if len(names) == 0 {
		return ""
	}
	return "⚠ " + tToSendStackUnasked.F(l, oneLine(strings.Join(textStrings(names), ", ")))
}

// stackUnder are the lines under the row: what comes of it, whole.
func (v *sendView) stackUnder(l i18n.Lang, r readmodel.SendRow, w int) []string {
	if s := stackUnasked(l, r); s != "" {
		var out []string
		for _, x := range wrap(s, "", max(w-5, 10)) {
			out = append(out, stWarn.Render(cut("     "+x, w)))
		}
		return out
	}
	st := v.newStack(r)
	if st == nil {
		return nil
	}
	says, asked := tToSendStackAfter.In(l), stackAsked(l, r.Advice)
	switch {
	case r.Why != nil:
		says = oneLine(readmodel.MessageText(l, r.Why))
	case r.Picked && !v.list.Goes(r):
		says = tToSendWithPR.In(l)
	case st.AddTo > 0 && len(st.With) > 1:
		says = tToSendStackAlso.F(l, withNumbers(l, st.With[1:]))
	case st.AddTo > 0:
	case len(st.With) > 1, len(st.With) == 1 && r.Agent && r.Picked:
		says = tToSendStackAll.F(l, withNumbers(l, st.With))
	case len(st.With) == 1:
		says = tToSendStackFresh.F(l, st.With[0].Number)
	}
	lines := []string{says}
	switch {
	case asked == "":
	case r.Why != nil:
		if r.Advice.Why == "" {
			break // (none is proposed, and none can be)
		}
		if asked == tStackAskedNot.F(l, says) {
			lines = nil // (one reason, once)
		}
		lines = append(lines, asked)
	case r.Agent:
		lines = []string{tStackAskedSays.F(l, says)}
	case r.Advice.Used() && !r.Picked:
		lines = []string{asked}
	default:
		lines = append(lines, asked)
	}
	var out []string
	for _, x := range lines {
		for _, s := range wrap(x, "", max(w-5, 10)) {
			out = append(out, stDim.Render(cut("     "+s, w)))
		}
	}
	return out
}

// stackAsked is what came of an agent's proposal of the stack, in words ("": there is none).
func stackAsked(l i18n.Lang, a readmodel.StackAdvice) string {
	switch {
	case a.Choice == "":
		return ""
	case a.Why != "":
		return tStackAskedNot.F(l, oneLine(a.Why))
	case a.Kept && a.Choice == review.StackAdd:
		return tStackAskedAdd.In(l)
	case a.Kept && a.Choice == review.StackNew:
		return tStackAskedNew.In(l)
	case a.Kept:
		return tStackAskedOut.In(l)
	case a.Choice == review.StackNone:
		return tStackAskedNone.In(l)
	}
	return tStackAsked.In(l)
}

// stackAskedLines are what came of the proposal over the contents of the row: beside why the
// row cannot be picked, which is said there too.
func stackAskedLines(l i18n.Lang, r readmodel.SendRow, w int) []string {
	asked := stackAsked(l, r.Advice)
	switch {
	case asked == "", r.Why != nil && (r.Advice.Why == "" || readmodel.MessageText(l, r.Why) == r.Advice.Why):
		return nil
	case r.Agent:
		asked = gl().Agent + " " + asked
	}
	return hangStyled(stDim.Render, " "+asked, w)
}

// stackHead is the row of the stack over its contents.
func (v *sendView) stackHead(l i18n.Lang, r readmodel.SendRow) string {
	st := v.newStack(r)
	switch {
	case st == nil || !st.CanStack:
		return v.stackWhat(l, r)
	case st.AddTo > 0:
		return tToSendStackHeadAdd.F(l, st.Size)
	}
	return tToSendStackHeadNew.F(l, st.Size)
}

// stackBody is what there is to read of the row: the stack as it is once this one is in it,
// or what became of it and what the keys do.
func (v *sendView) stackBody(r readmodel.SendRow, l i18n.Lang, w int) rowText {
	b := rowText{counts: true}
	add := func(ls ...string) { b.lines = append(b.lines, ls...) }
	if r.Op != nil {
		add("")
		add(opWhyWhole(l, *r.Op, w)...)
		if s := stackUnasked(l, r); s != "" {
			add(warnLines(hang(" "+s, w))...)
		}
		add("")
		if r.Why == nil {
			add(wrap(tToSendStackAgain.In(l), " ", w)...)
		}
		add(wrap(tToSendStackGiveUp.In(l), " ", w)...)
		return b
	}
	st := v.newStack(r)
	if st == nil {
		return b
	}
	type layer struct{ name, head, note string }
	layers := []layer{{tToSendStackThis.In(l), oneLine(v.list.Publish.Head), tToSendStackNow.In(l)}}
	for _, x := range st.Under {
		layers = append(layers, layer{"#" + itoa(x.Number), oneLine(x.Head), ""})
	}
	nw := 0
	for _, x := range layers {
		nw = max(nw, cellWidth(x.name))
	}
	hw := max(w-nw-cellWidth(layers[0].note)-11, 8)
	add("")
	for i, x := range layers {
		at := ""
		if n := st.Size - i; st.CanStack && n > 0 {
			at = itoa(n) // (its place in the stack)
		}
		add(cut(strings.TrimRight(" "+fit(at, 3)+fit(x.name, nw+4)+cut(x.head, hw)+"   "+x.note, " "), w))
	}
	add(stDim.Render(cut("    "+oneLine(st.Trunk), w)), "")
	if !st.CanStack {
		add(wrap(tToSendStackPlain.In(l), " ", w)...)
		return b
	}
	if !r.Picked {
		add(wrap(tToSendStackIn.In(l), " ", w)...)
		return b
	}
	add(wrap(tToSendStackOut.In(l), " ", w)...)
	keeps := tToSendStackKeepsN
	if st.AddTo > 0 {
		keeps = tToSendStackKeeps
	}
	add(wrap(keeps.In(l), " ", w)...)
	return b
}

// opWhyWhole is why o was held or failed, whole.
func opWhyWhole(l i18n.Lang, o readmodel.SendOp, w int) []string {
	why := oneLine(o.Message)
	if why == "" {
		why = tToSendNoWhy.In(l)
	}
	switch {
	case o.State == string(outbox.Failed):
		return hangStyled(stErr.Render, " "+tToSendFailed.F(l, why), w)
	case o.Stuck():
		return warnLines(hang(" "+tToSendHeld.F(l, why), w))
	}
	return opWhyLines(l, o, w)
}

// stackIsLeft reports whether only the stack is left of the pull request made.
func (v *sendView) stackIsLeft() bool {
	return v.list.Publish == nil && slices.ContainsFunc(v.list.Rows, func(r readmodel.SendRow) bool {
		return r.Kind == readmodel.SendRowStack && r.Op != nil
	})
}

// stackAgain is a stack left that y sends again as it was approved.
type stackAgain struct{ change, op string }

// approveAll approves sel and then sends the stacks left again, in this order: what is on its
// way would refuse the approval. Refused, nothing is sent again; left is what came of the
// stacks when the approval itself went through.
func approveAll(ctx context.Context, p Publisher, sel app.SendSelection, again []stackAgain) (err, left error) {
	if len(sel.Screens) > 0 {
		var linked *app.LinkedSyncError // (approved)
		if _, err = p.ApproveAll(ctx, me, sel); err != nil && !errors.As(err, &linked) {
			return err, nil
		}
	}
	for _, x := range again {
		if e := p.RetryStack(ctx, me, x.change, x.op); e != nil && left == nil {
			left = e
		}
	}
	if len(sel.Screens) == 0 {
		return left, nil
	}
	return err, left
}

// errOneLayer is a screen of several layers read as one of a single pull request.
var errOneLayer = errors.New("tui: one layer left")

// prepareSeveral is prepare for a change to be published with the layers under it. Should
// they have got their pull requests before the screen is read, the change is alone, and the
// screen of one pull request takes no y: the list of what to send has it (oneLayer).
func (m *Model) prepareSeveral(again bool, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	return m.askConfirm(readmodel.ScreenPublish, confirmAsk{again: again, note: note,
		prepare: func(ctx context.Context, m *Model, change string) (readmodel.Screen, error) {
			pv, err := m.opt.Publish.Prepare(ctx, me, change, again)
			switch {
			case err != nil:
				return nil, err
			case pv.Stack == nil:
				return nil, errOneLayer
			}
			return pv, nil
		}})
}

// oneLayer goes from the screen of several layers (old, nil: not opened yet) to the list of
// what to send, which has the one left.
func (m *Model) oneLayer(old confirmScreen) tea.Cmd {
	if old != nil {
		m.drop(old)
	}
	return m.askToSend(sendPublishKey, tToSendOneLayer.In(m.lang))
}
