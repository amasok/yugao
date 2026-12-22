package tui

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// pickRec is talkRec with PickSeen recorded.
type pickRec struct {
	*talkRec
	picks []bool
	seen  []string // the text and version given with each
}

func (r *pickRec) PickSeen(_ context.Context, _ actor.Actor, _, seen string, v int, on bool) (review.GHReply, error) {
	r.picks, r.seen = append(r.picks, on), append(r.seen, seen+" v"+itoa(v))
	return review.GHReply{}, nil
}

// a and e on a thread whose proposal was accepted act on the user's draft it is now (put
// in the send or taken out, edited), not on the proposal (review-layout 段 3b, M1).
func TestThreadKeysOnAcceptedProposal(t *testing.T) {
	t.Parallel()
	accepted := func() readmodel.Thread {
		th := hintGHThread("th_gh00000009", false, false)
		th.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "受けた案", WrittenBy: "agent:mcp:x", AuthorKind: "agent",
			State: "draft", Proposal: "accepted", Picked: true, Version: 2}
		return th
	}
	m, tr := talkModel(accepted())
	rec := &pickRec{talkRec: tr}
	m.opt.Review = rec
	onHeading(t, m, "th_gh00000009")
	for _, msg := range msgsOf(keyCmd(m, "a")) {
		m.update(msg)
	}
	if len(rec.picks) != 1 || rec.picks[0] || rec.seen[0] != "受けた案 v2" {
		t.Fatalf("a: picks = %v of %q, status %q", rec.picks, rec.seen, m.status)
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

// verRec is talkRec with the versions a and x pass recorded.
type verRec struct {
	*talkRec
	seen []int
}

func (r *verRec) AcceptSeen(_ context.Context, _ actor.Actor, _, _ string, v int) (review.GHReply, error) {
	r.seen = append(r.seen, v)
	return review.GHReply{}, nil
}

func (r *verRec) Discard(_ context.Context, _ actor.Actor, _ string, v int) error {
	r.seen = append(r.seen, -v)
	return nil
}

// a and x on the diff's thread pane pass the proposal's version as read, not 0 (which the
// store never has, so every act would be refused as moved; review-layout 段 6a, M1).
func TestThreadKeysPassTheVersionRead(t *testing.T) {
	t.Parallel()
	waiting := func() readmodel.Thread {
		th := hintGHThread("th_gh00000009", false, false)
		th.ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "案", WrittenBy: "agent:mcp:x", AuthorKind: "agent",
			State: "draft", Proposal: "waiting", Version: 3}
		return th
	}
	for _, key := range []string{"a", "x"} {
		m, tr := talkModel(waiting())
		rec := &verRec{talkRec: tr}
		m.opt.Review = rec
		onHeading(t, m, "th_gh00000009")
		for _, msg := range msgsOf(keyCmd(m, key)) {
			m.update(msg)
		}
		want := 3
		if key == "x" {
			want = -3
		}
		if len(rec.seen) != 1 || rec.seen[0] != want {
			t.Errorf("%s: versions passed %v, status %q", key, rec.seen, m.status)
		}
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
