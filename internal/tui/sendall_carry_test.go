package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screen read again: an agent's proposal the user put in stays in only while it is
// what the user saw. The user's own rows keep their choice as before.
func TestAttackSendAllCarryProposal(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*readmodel.ReviewItem)
		in     bool
	}{
		"the same":     {func(*readmodel.ReviewItem) {}, true},
		"put again":    {func(x *readmodel.ReviewItem) { x.ReplyID = "r9" }, true},
		"another text": {func(x *readmodel.ReviewItem) { x.Body = "swapped" }, false},
		"another line": {func(x *readmodel.ReviewItem) { x.Line, x.Label = 9, "a.go:9 (RIGHT)" }, false},
		"another file": {func(x *readmodel.ReviewItem) { x.Path = "b.go" }, false},
		"a range":      {func(x *readmodel.ReviewItem) { x.StartLine = 2 }, false},
		"another hand": {func(x *readmodel.ReviewItem) { x.WrittenBy = "agent:mcp:other" }, false},
		"the user's edit": {func(x *readmodel.ReviewItem) {
			x.Body, x.Proposal, x.AuthorKind = "mine now", false, "user"
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			old, pv := reviewSend(sendAllPV("c1")), sendAllPV("c1")
			old.rev.Lines[1].Selected = true // space
			c.change(&pv.Lines[1])
			pv.Lines[0].Body = "mine, edited"
			nv := reviewSend(pv)
			nv.carry(i18n.Ja, old)
			if got := nv.rev.Lines[1].Selected; got != c.in {
				t.Errorf("the proposal is in: %v, want %v", got, c.in)
			}
			if !nv.rev.Lines[0].Selected {
				t.Error("the user's row went out")
			}
		})
	}
}

// A reply an agent wrote over the user's own that was in is not in as the user's was.
func TestAttackSendAllCarryReplyRewritten(t *testing.T) {
	t.Parallel()
	old, nv := respSend(respPV("c1")), respSend(respPV("c1"))
	nv.resp.Replies[0].Body, nv.resp.Replies[0].Proposal, nv.resp.Replies[0].Selected = "swapped", true, false
	nv.carry(i18n.Ja, old)
	if nv.resp.Replies[0].Selected {
		t.Error("the agent's text is in")
	}
}
