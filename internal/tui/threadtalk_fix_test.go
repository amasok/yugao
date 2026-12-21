package tui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// pickRec is talkRec with PickReply recorded.
type pickRec struct {
	*talkRec
	picks []bool
}

func (r *pickRec) PickReply(_ context.Context, _ actor.Actor, _ string, on bool) (review.GHReply, error) {
	r.picks = append(r.picks, on)
	return review.GHReply{}, nil
}

// a and e on a thread whose proposal was accepted act on the user's draft it is now (put
// in the send or taken out, edited), not on the proposal (review-layout 段 3b, M1).
func TestThreadKeysOnAcceptedProposal(t *testing.T) {
	t.Parallel()
	accepted := func() readmodel.Thread {
		th := hintGHThread("th_gh00000009", false, false)
		th.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "受けた案", WrittenBy: "agent:mcp:x", AuthorKind: "agent",
			State: "draft", Proposal: "accepted", Picked: true}
		return th
	}
	m, tr := talkModel(accepted())
	rec := &pickRec{talkRec: tr}
	m.opt.Review = rec
	onHeading(t, m, "th_gh00000009")
	for _, msg := range msgsOf(keyCmd(m, "a")) {
		m.update(msg)
	}
	if len(rec.picks) != 1 || rec.picks[0] {
		t.Fatalf("a: picks = %v, status %q", rec.picks, m.status)
	}
	if m.status == tConvAlready.In(i18n.Ja) {
		t.Fatalf("a: status %q", m.status)
	}

	m, _ = talkModel(accepted())
	onHeading(t, m, "th_gh00000009")
	keyCmd(m, "e")
	if m.input == nil || m.input.kind != inGHReply || m.input.body() != "受けた案" {
		t.Fatalf("e: input %+v, status %q", m.input, m.status)
	}
}

// C on one's own published pull request, not closed, starts a talk thread on the whole
// change; on a closed one it is refused (review-layout 段 3b, M2).
func TestWholeCommentAfterPublish(t *testing.T) {
	t.Parallel()
	m, rec := talkModel()
	m.ov.State = "published"
	m.ov.GH = &readmodel.GHBoard{State: "OPEN"}
	onLine(t, m, "three")
	keyCmd(m, "C")
	saveInput(t, m, "全体に")
	if len(rec.started) != 1 || rec.started[0].Path != "" || rec.started[0].Body != "全体に" {
		t.Fatalf("started = %+v, status %q", rec.started, m.status)
	}

	m, rec = talkModel()
	m.ov.State = "published"
	m.ov.GH = &readmodel.GHBoard{State: "MERGED"}
	onLine(t, m, "three")
	keyCmd(m, "C")
	if m.input != nil || len(rec.started) != 0 || m.status != tPrevNotOpen.In(i18n.Ja) {
		t.Fatalf("merged: input %v, started %+v, status %q", m.input != nil, rec.started, m.status)
	}
}
