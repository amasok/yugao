package wire

import (
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The screen leaves out a closed pull request of the stack, so the send must too: what was
// approved on the screen is asked.
func TestStackMergeAttackClosedUnder(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.pulls.Add(fakegithub.PR{Number: 4, Head: "feat/old", Base: "main", Title: "閉じた PR", State: "CLOSED",
		Stack: &fakegithub.Stack{Number: stackNo, Size: 4, Position: 0, Base: "main"}})
	f.approveStack(t, 2)
	res := f.send(t)
	if len(f.hub.Asks()) != 1 || !slices.Equal(res.Waiting, f.ids[:2]) {
		t.Errorf("asked %d times, %+v, the merge: %+v", len(f.hub.Asks()), res, f.op(t, 2))
	}
}
