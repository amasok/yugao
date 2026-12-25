package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// nestedMarkerBody is a draft of which taking the markers out once leaves another (Issue
// #399): what the screen would show is not what is sent, which takes them out again.
const nestedMarkerBody = "直しました\n<!-- yu<!-- yugao:op=x -->gao:op=y -->"

// wantMarkersWhy checks the reason of a row that cannot go for a marker left in its body.
func wantMarkersWhy(t *testing.T, why termsafe.Text) {
	t.Helper()
	if got, want := why.String(), i18n.Message(i18n.Ja, errBodyMarkers); got != want {
		t.Errorf("why = %q, want %q", got, want)
	}
}

// A branch's name is compared with the screen's as the store gives it, which is text
// already made safe (the store's driver): the screen's text of it is the name itself, so
// a name with a character the screen drops does not make an approval differ (Issue #399).
// Unlike a draft's body, nothing is made of the name after it is read.
func TestBranchNameShownIsTheStores(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"feature/\ufe0fx", "\ufe0f", "a\n\ufe0fb", "fix-<!-- yugao:op=x -->\ufe0f1", "ok\x1b[31m"} {
		stored := termsafe.String(name) // what a read of the store gives
		if shown := termsafe.TextOf(stored).String(); shown != stored {
			t.Errorf("%q: the screen's %q is not the store's %q", name, shown, stored)
		}
	}
}

// resolveOf is the screen's resolve of thread id among rs.
func resolveOf(t *testing.T, rs []readmodel.RespondItem, id string) readmodel.RespondItem {
	t.Helper()
	for _, r := range rs {
		if r.ThreadID == id {
			return r
		}
	}
	t.Fatalf("no resolve of %s in %+v", id, rs)
	return readmodel.RespondItem{}
}

// The review of another person's pull request: a thread chosen to be resolved whose reply
// cannot go is not resolved with nothing said (Issue #399). The resolve's row is shown,
// not selected; approving the screen as it opened queues no resolve.
func TestReviewResolveNotSelectedWhenReplyCannotGo(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		body string
		hub  func(*hubThread)
	}{
		"a character the screen drops": {body: loneSelectorBody},
		"nested markers":               {body: nestedMarkerBody},
		"no reply allowed":             {body: "確認しました", hub: func(th *hubThread) { th.cannotReply = true }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			w := newThreadsFix(t)
			mine := w.thread(t, "PRRT_mine")
			if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, tc.body); err != nil {
				t.Fatalf("draft: %v", err)
			}
			if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
				t.Fatalf("pick: %v", err)
			}
			if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
				t.Fatalf("resolve on send: %v", err)
			}
			if tc.hub != nil {
				w.hub.editThread(2, "PRRT_mine", tc.hub)
			}
			pv := w.prepareReview(t, w.id)
			if len(pv.Replies) != 1 || pv.Replies[0].CanSend || pv.Replies[0].Selected || pv.Replies[0].Why.String() == "" {
				t.Fatalf("replies = %+v", pv.Replies)
			}
			res := resolveOf(t, pv.Resolves, mine.ID)
			if !res.CanSend {
				t.Fatalf("the resolve cannot be chosen by the user: %+v", res)
			}
			if res.Selected {
				t.Fatalf("the resolve of a thread whose reply cannot go is selected: %+v", res)
			}
			ops, err := w.publish.ApproveReview(ctx, pubUser, pv)
			for _, o := range ops {
				if o.Kind == outbox.KindResolve {
					t.Errorf("approving the screen as it opened queued a resolve (err %v): %+v", err, o)
				}
			}
		})
	}
}

// A reply that can go but is not in what to send leaves the resolve selected, as before.
func TestReviewResolveSelectedWhenReplyNotPicked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, "確認しました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, mine.ID, false); err != nil {
		t.Fatalf("unpick: %v", err)
	}
	if _, err := w.review.SetResolveOnSend(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("resolve on send: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	if len(pv.Replies) != 1 || !pv.Replies[0].CanSend || pv.Replies[0].Selected {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	if res := resolveOf(t, pv.Resolves, mine.ID); !res.CanSend || !res.Selected {
		t.Fatalf("resolve = %+v", res)
	}
}

// The screen to respond, a reply in the conversation alone (Issue #399): a body the screen
// cannot show as it is sent does not go, and says why.
func TestRespondConversationBodyNotShownAsSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := fixed(t)
	conv := f.convThread(t)
	if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, loneSelectorBody); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	pv := f.prepareRespond(t)
	at := -1
	for i, r := range pv.Replies {
		if r.ThreadID == conv.ID {
			at = i
		}
	}
	if at < 0 {
		t.Fatalf("the conversation's reply is not on the screen: %+v", pv.Replies)
	}
	r := pv.Replies[at]
	if r.Kind != string(outbox.KindComment) {
		t.Fatalf("kind = %s", r.Kind)
	}
	if r.Body.String() == loneSelectorSent {
		t.Fatalf("the screen's body is what is sent (%q)", r.Body)
	}
	if r.CanSend || r.Selected {
		t.Fatalf("a reply shown other than it is sent can go: %+v", r)
	}
	wantUnshownWhy(t, r.Why)
	only := pv
	only.Replies = []readmodel.RespondItem{r}
	only.Replies[0].CanSend, only.Replies[0].Selected = true, true
	only.Resolves, only.Reviewers = nil, nil
	if _, err := f.publish.ApproveRespond(ctx, pubUser, only); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if got := f.hub.opsOf(); got != "" {
		t.Errorf("writes = %s", got)
	}
}

// A draft with markers nested, so that taking them out once leaves one (Issue #399): what
// is sent takes them out again and would not be the body shown, so the row does not go,
// on each screen; handed back as selected it is refused.
func TestNestedMarkersBodyDoesNotGo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("respond", func(t *testing.T) {
		t.Parallel()
		f := handedOff(t, true)
		line := f.lineThread(t)
		if _, err := f.review.DraftReply(ctx, respMCP, line.ID, nestedMarkerBody); err != nil {
			t.Fatalf("draft: %v", err)
		}
		if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "直しました"); err != nil {
			t.Fatalf("request: %v", err)
		}
		if _, err := f.review.PickReply(ctx, pubUser, line.ID, true); err != nil {
			t.Fatalf("pick: %v", err)
		}
		pv := f.prepareRespond(t)
		if len(pv.Replies) != 1 {
			t.Fatalf("replies = %+v", pv.Replies)
		}
		r := pv.Replies[0]
		if r.CanSend || r.Selected {
			t.Fatalf("a reply whose markers are taken out again as it is sent can go: %+v", r)
		}
		wantMarkersWhy(t, r.Why)
		pv.Replies[0].CanSend, pv.Replies[0].Selected = true, true
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve = %v", err)
		}
	})
	t.Run("review", func(t *testing.T) {
		t.Parallel()
		w := newThreadsFix(t)
		w.bodyDrafted(t, w.id, nestedMarkerBody)
		mine := w.thread(t, "PRRT_mine")
		if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, nestedMarkerBody); err != nil {
			t.Fatalf("draft: %v", err)
		}
		if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
			t.Fatalf("pick: %v", err)
		}
		if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: w.id, Path: "c.go", Line: 1, Body: nestedMarkerBody}); err != nil {
			t.Fatalf("draft at: %v", err)
		}
		pv := w.prepareReview(t, w.id)
		if pv.Body == nil || pv.Body.CanSend || pv.Body.Selected {
			t.Fatalf("body = %+v", pv.Body)
		}
		wantMarkersWhy(t, pv.Body.Why)
		if len(pv.Lines) != 1 || pv.Lines[0].CanSend || pv.Lines[0].Selected {
			t.Fatalf("lines = %+v", pv.Lines)
		}
		wantMarkersWhy(t, pv.Lines[0].Why)
		if len(pv.Replies) != 1 || pv.Replies[0].CanSend || pv.Replies[0].Selected {
			t.Fatalf("replies = %+v", pv.Replies)
		}
		wantMarkersWhy(t, pv.Replies[0].Why)
		withBody := pv
		b := *pv.Body
		b.CanSend, b.Selected = true, true
		withBody.Body = &b
		if _, err := w.publish.ApproveReview(ctx, pubUser, withBody); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve with the body = %v", err)
		}
		withLine := pv
		withLine.Lines = append([]readmodel.ReviewItem(nil), pv.Lines...)
		withLine.Lines[0].CanSend, withLine.Lines[0].Selected = true, true
		if _, err := w.publish.ApproveReview(ctx, pubUser, withLine); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve with the line = %v", err)
		}
		withReply := pv
		withReply.Replies = append([]readmodel.RespondItem(nil), pv.Replies...)
		withReply.Replies[0].CanSend, withReply.Replies[0].Selected = true, true
		if _, err := w.publish.ApproveReview(ctx, pubUser, withReply); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve with the reply = %v", err)
		}
	})
}
