package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// staleRefused checks that a screen which still shows a proposal of version seen of thread
// id neither throws away nor edits the one there is now, body, of version want.
func (f *sendFix) staleRefused(t *testing.T, id string, seen int, body string, want int) {
	t.Helper()
	ctx := context.Background()
	if d := f.thread(t, id).ReplyDraft; d == nil || d.Version != want {
		t.Fatalf("the next proposal = %+v, want version %d", d, want)
	}
	if err := f.review.Discard(ctx, pubUser, id, seen); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("discard as version %d: %v", seen, err)
	}
	if _, err := f.review.EditAccept(ctx, pubUser, id, "直した文", seen); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("edit as version %d: %v", seen, err)
	}
	if d := f.thread(t, id).ReplyDraft; d == nil || d.Body.String() != body || d.Proposal != "waiting" {
		t.Errorf("the proposal after the refusals = %+v", d)
	}
}

// A proposal after one the user deleted (D) goes on from its version, whether it was
// waiting, or edited and so the user's: an old screen's x and e never act on the new one.
func TestDeletedReplyVersionGoesOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, edited := range []bool{false, true} {
		f := publishedReviewed(t, false)
		id := f.lineThread(t).ID
		if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.DraftReply(ctx, pubMCP, id, "案 1"); err != nil {
			t.Fatal(err)
		}
		if edited {
			if _, err := f.review.EditAccept(ctx, pubUser, id, "直した案", 1); err != nil {
				t.Fatal(err)
			}
		}
		if err := deleteReplyNow(f.review, ctx, pubUser, id); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.DraftReply(ctx, pubMCP, id, "別の案"); err != nil {
			t.Fatal(err)
		}
		f.staleRefused(t, id, 1, "別の案", 2)
	}
}

// A proposal after a reply sent goes on from the sent one's version too.
func TestSentReplyVersionGoesOn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, _ := fixed(t)
	if _, err := f.review.SetResolveOnSend(ctx, pubUser, line.ID, false); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.send(t)
	if d := f.thread(t, line.ID).ReplyDraft; d != nil && d.State == "draft" {
		t.Fatalf("not sent: %+v (%s)", d, f.states(t))
	}
	if _, err := f.review.DraftReply(ctx, respMCP, line.ID, "次の案"); err != nil {
		t.Fatal(err)
	}
	f.staleRefused(t, line.ID, 1, "次の案", 2)
}
