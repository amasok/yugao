package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// The screen holds a draft as termsafe.Text (readmodel), which drops what is not seen. a on
// the user's own draft gives that text back as the one seen: the draft must still be put in
// what to send, and taken out, though its stored bytes hold what the screen drops (#260).
func TestAttackPickSeenTextAsOnTheScreen(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"crlf":                "一行目\r\n二行目",
		"zero width space":    "直し\u200bました",
		"soft hyphen":         "hyphen\u00adated",
		"ideographic variant": "葛\U000e0100城さんの指摘を直しました",
		"escape":              "色 \x1b[31m付き",
		"bom":                 "\ufeff直しました",
		"line separator":      "一\u2028二",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := publishedReviewed(t, false)
			id := f.lineThread(t).ID
			if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.DraftReply(ctx, pubUser, id, body); err != nil {
				t.Fatal(err)
			}
			d := f.thread(t, id).Draft()
			if d.Body == termsafe.Text(body) {
				t.Fatalf("the screen's text is the one written: the case tells nothing")
			}
			// As Model.pickDraft does it.
			on := !d.Picked
			if _, err := f.review.PickSeen(ctx, pubUser, id, d.Body.String(), d.Version, on); err != nil {
				t.Fatalf("a on the draft on show (%v): %v", on, err)
			}
			if got := f.thread(t, id).Draft(); got.Picked != on {
				t.Fatalf("picked = %v, want %v", got.Picked, on)
			}
			if _, err := f.review.PickSeen(ctx, pubUser, id, d.Body.String(), d.Version, !on); err != nil {
				t.Fatalf("a again (%v): %v", !on, err)
			}
		})
	}
}
