package outbox

import "testing"

// Stacked is the one rule of what a done operation put on the viewer's pending review
// (openspec/changes/archive/2026-12-18-hub-feed design.md 1.3): the sender's and approval show's.
func TestStacked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		o    Op
		want bool
	}{
		{"respond reply at once", Op{Kind: KindReply, Respond: &RespondPayload{}}, false},
		{"respond reply stacked", Op{Kind: KindReply, Respond: &RespondPayload{Pending: true}}, true},
		{"respond reply GitHub stacked", Op{Kind: KindReply, Respond: &RespondPayload{}, Result: Result{Pending: true}}, true},
		{"respond comment", Op{Kind: KindComment, Respond: &RespondPayload{}}, false},
		{"respond review body", Op{Kind: KindReviewBody, Respond: &RespondPayload{}}, true},
		{"review submit", Op{Kind: KindSubmitReview, Review: &ReviewPayload{}}, false},
		{"review line", Op{Kind: KindReviewThread, Review: &ReviewPayload{}}, true},
		{"review body", Op{Kind: KindReviewBody, Review: &ReviewPayload{}}, true},
		{"review reply at once", Op{Kind: KindReply, Review: &ReviewPayload{}}, false},
		{"review reply stacked", Op{Kind: KindReply, Review: &ReviewPayload{Pending: true}}, true},
		{"review reply GitHub stacked", Op{Kind: KindReply, Review: &ReviewPayload{}, Result: Result{Pending: true}}, true},
		// The sender's review reply, sent as respond_pr's (Respond made from Review).
		{"review reply as respond", Op{Kind: KindReply, Review: &ReviewPayload{}, Respond: &RespondPayload{}}, false},
		{"push", Op{Kind: KindPush, Push: &PushPayload{}}, false},
		{"no payload", Op{Kind: KindReply}, false},
	} {
		if got := Stacked(tc.o); got != tc.want {
			t.Errorf("%s: Stacked = %v, want %v", tc.name, got, tc.want)
		}
	}
}
