package readmodel

import (
	"slices"
	"testing"
)

// The row of the stack is written on the screen that makes the pull request, with its one
// layer as it is chosen there (openspec/changes/archive/2026-12-26-stack-add-one design.md 3 章).
func TestSendListStack(t *testing.T) {
	t.Parallel()
	list := func(can, picked, makes bool) SendList {
		pv := PublishPreview{ChangeID: "chg_a", Title: "a", Draft: true, TaskOff: true, Reviewers: []PublishReviewer{{Name: "x"}, {Name: "y", Selected: true}}}
		old := pv
		old.Draft, old.TaskOff = false, false
		pv.Stack = &PublishStack{Layers: []PublishPreview{old}, CanStack: can, AddTo: 9, With: []PublishWith{{Number: 1}}}
		return SendList{Publish: &pv, Rows: []SendRow{{Kind: SendRowPush, At: -1, Picked: makes}, {Kind: SendRowPublish, At: -1, Picked: makes},
			{Kind: SendRowRequest, At: 0, Picked: true}, {Kind: SendRowRequest, At: 1}, {Kind: SendRowStack, At: -1, Picked: picked}}}
	}
	l := list(true, true, true)
	pv, ok := l.Screens()[0].(PublishPreview)
	if !ok || pv.Stack == nil || !pv.Stack.Stack || pv.Stack.AddTo != 9 || len(pv.Stack.Layers) != 1 {
		t.Fatalf("screens = %+v", l.Screens())
	}
	one := pv.Stack.Layers[0]
	if !one.Draft || !one.TaskOff || !one.Reviewers[0].Selected || one.Reviewers[1].Selected || one.Stack != nil {
		t.Errorf("the layer is not as chosen: %+v", one)
	}
	if l.Publish.Stack.Stack || l.Publish.Stack.Layers[0].Draft {
		t.Error("the list's own screen was written")
	}
	if got := l.Count().Rows; got != 4 {
		t.Errorf("%d things to send: the stack is not one more", got)
	}
	for name, l := range map[string]SendList{"taken out": list(true, false, true), "cannot be": list(false, true, true)} {
		if pv, ok := l.Screens()[0].(PublishPreview); !ok || pv.Stack != nil {
			t.Errorf("%s: %+v", name, l.Screens())
		}
	}
	if l := list(true, true, false); len(l.Screens()) != 0 || l.Goes(l.Rows[4]) {
		t.Error("the stack goes without its pull request")
	}
}

// What is left of a stack is of no screen: it is sent again by its operation.
func TestSendListStackLeft(t *testing.T) {
	t.Parallel()
	l := SendList{Rows: []SendRow{{Kind: SendRowStack, At: -1, Picked: true, Op: &SendOp{ID: "op_a", State: "failed", Stack: &SendStack{Of: 1}}},
		{Kind: SendRowStack, At: -1, Op: &SendOp{ID: "op_b", State: "held"}}}}
	if got := l.StackLeft(); !slices.Equal(got, []string{"op_a"}) || len(l.Screens()) != 0 || l.Kind(l.Rows[0]) != "" {
		t.Errorf("left %v, screens %+v, of %q", got, l.Screens(), l.Kind(l.Rows[0]))
	}
	if c := l.Count(); c.Rows != 2 || c.Failed != 1 || c.Held != 1 {
		t.Errorf("count = %+v", c)
	}
}
