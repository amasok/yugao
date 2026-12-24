package app

import (
	"errors"
	"maps"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// A draft's body is made only after the reply is seen to be the draft shown (it may read
// git and fail): what is no draft of the thread and the change is refused as changed, not
// with the body's error; and the body's error is the approval's.
func TestSameDraftAsksTheBodyLast(t *testing.T) {
	t.Parallel()
	draft := review.GHReply{ID: "r1", ChangeID: "c1", ThreadID: "t1", State: review.ReplyDraft}
	errBody := errors.New("git failed")
	sent := draft
	sent.State = review.ReplyPosted
	for name, tc := range map[string]struct {
		r     review.GHReply
		found bool
	}{
		"not in the store":  {draft, false},
		"sent":              {sent, true},
		"of another thread": {review.GHReply{ID: "r1", ChangeID: "c1", ThreadID: "t2", State: review.ReplyDraft}, true},
		"of another change": {review.GHReply{ID: "r1", ChangeID: "c2", ThreadID: "t1", State: review.ReplyDraft}, true},
	} {
		asked := false
		same, err := sameDraft(tc.r, tc.found, "t1", "c1", "body", func() (string, error) {
			asked = true
			return "", errBody
		})
		if same || err != nil || asked {
			t.Errorf("%s: same %v, err %v, the body asked %v; want refused without asking", name, same, err, asked)
		}
	}
	if same, err := sameDraft(draft, true, "t1", "c1", "body", func() (string, error) { return "", errBody }); same || !errors.Is(err, errBody) {
		t.Errorf("the body failed: same %v, err %v; want its error", same, err)
	}
	if same, err := sameDraft(draft, true, "t1", "c1", "body", func() (string, error) { return "other", nil }); same || err != nil {
		t.Errorf("another body: same %v, err %v; want refused", same, err)
	}
	if same, err := sameDraft(draft, true, "t1", "c1", "body", func() (string, error) { return "body", nil }); !same || err != nil {
		t.Errorf("the draft shown: same %v, err %v; want the same", same, err)
	}
}

// The drafts a screen shows: of the change, and still drafts.
func TestLiveDrafts(t *testing.T) {
	t.Parallel()
	mine := review.GHReply{ID: "r1", ChangeID: "c1", ThreadID: "t1", State: review.ReplyDraft}
	got := liveDrafts([]review.GHReply{
		mine,
		{ID: "r2", ChangeID: "c1", ThreadID: "t2", State: review.ReplyPosted},
		{ID: "r3", ChangeID: "c2", ThreadID: "t3", State: review.ReplyDraft},
	}, "c1")
	if want := map[review.ThreadID]review.GHReply{"t1": mine}; !maps.Equal(got, want) {
		t.Errorf("liveDrafts = %v, want %v", got, want)
	}
}
