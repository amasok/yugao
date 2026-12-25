package app

import (
	"errors"
	"maps"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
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
		sent, same, err := sameDraft(tc.r, tc.found, "t1", "c1", "body", func() (string, error) {
			asked = true
			return "", errBody
		})
		if same || err != nil || asked || sent != "" {
			t.Errorf("%s: same %v, err %v, the body asked %v, sent %q; want refused without asking", name, same, err, asked, sent)
		}
	}
	if sent, same, err := sameDraft(draft, true, "t1", "c1", "body", func() (string, error) { return "", errBody }); same || !errors.Is(err, errBody) || sent != "" {
		t.Errorf("the body failed: same %v, err %v, sent %q; want its error", same, err, sent)
	}
	if sent, same, err := sameDraft(draft, true, "t1", "c1", "body", func() (string, error) { return "other", nil }); same || err != nil || sent != "" {
		t.Errorf("another body: same %v, err %v, sent %q; want refused", same, err, sent)
	}
	if sent, same, err := sameDraft(draft, true, "t1", "c1", "body", func() (string, error) { return "body", nil }); !same || err != nil || sent != "body" {
		t.Errorf("the draft shown: same %v, err %v, sent %q; want the same, and the store's body to send", same, err, sent)
	}
}

// What is sent is the store's body, never the screen's text: a text termsafe changed (the
// store's has a control the screen's has not) is another body, and nothing is sent.
func TestSameDraftSendsTheStoresBody(t *testing.T) {
	t.Parallel()
	draft := review.GHReply{ID: "r1", ChangeID: "c1", ThreadID: "t1", State: review.ReplyDraft}
	stored := "a\x1b[2Jb"
	shown := termsafe.TextOf(stored)
	if shown.String() == stored {
		t.Fatalf("termsafe left %q as it is", stored)
	}
	if sent, same, err := sameDraft(draft, true, "t1", "c1", shown, func() (string, error) { return stored, nil }); same || err != nil || sent != "" {
		t.Errorf("a body the screen showed otherwise: same %v, err %v, sent %q; want refused", same, err, sent)
	}
	stored = "本文\n2 行目\tタブ"
	sent, same, err := sameDraft(draft, true, "t1", "c1", termsafe.TextOf(stored), func() (string, error) { return stored, nil })
	if !same || err != nil || sent != stored {
		t.Errorf("same %v, err %v, sent %q; want %q", same, err, sent, stored)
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
