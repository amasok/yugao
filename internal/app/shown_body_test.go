package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A draft whose body the screen cannot show as it is sent (Issue #380): taking out what
// reads as a marker leaves a U+FE0F alone at the start of a line, which the screen's text
// drops. The store's text is safe (the selector comes right after the marker's ">"), what
// is sent is not.
const loneSelectorBody = "直しました\n<!-- yugao:op=x -->\ufe0f次の行"

// loneSelectorSent is what loneSelectorBody sends (but the marker).
const loneSelectorSent = "直しました\n\ufe0f次の行"

// wantUnshownWhy checks the reason of a row that cannot go for its body, in both languages.
func wantUnshownWhy(t *testing.T, why termsafe.Text) {
	t.Helper()
	if got, want := why.String(), i18n.Message(i18n.Ja, errBodyUnshown); got != want {
		t.Errorf("why = %q, want %q", got, want)
	}
	if ja, en := i18n.Message(i18n.Ja, errBodyUnshown), i18n.Message(i18n.En, errBodyUnshown); !strings.Contains(ja, "書き直") ||
		!strings.Contains(en, "rewrite") {
		t.Errorf("the reason does not say what to do: %q / %q", ja, en)
	}
}

// The screen to respond says that the reply cannot go and why, instead of an approval
// refused each time as changed with no reason; nothing is sent, the bytes are not changed.
func TestRespondBodyNotShownAsSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	line := f.lineThread(t)
	if _, err := f.review.DraftReply(ctx, respMCP, line.ID, loneSelectorBody); err != nil {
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
	if r.Body.String() == loneSelectorSent {
		t.Fatalf("the screen's body is what is sent: the test's body is shown as it is (%q)", r.Body)
	}
	if r.CanSend || r.Selected {
		t.Fatalf("a reply shown other than it is sent can go: %+v", r)
	}
	wantUnshownWhy(t, r.Why)
	// Handed back as selected, it is still refused: the store's body is not the one shown.
	pv.Replies[0].CanSend, pv.Replies[0].Selected = true, true
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if got := f.hub.opsOf(); strings.Contains(got, "AddThreadReply") {
		t.Errorf("writes = %s", got)
	}
}

// The same of a line comment of the review of another person's pull request.
func TestReviewBodyNotShownAsSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.give(t, id)
	if _, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: loneSelectorBody}); err != nil {
		t.Fatalf("draft at: %v", err)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != 1 {
		t.Fatalf("lines = %+v", pv.Lines)
	}
	l := pv.Lines[0]
	if l.Body.String() == loneSelectorSent {
		t.Fatalf("the screen's body is what is sent (%q)", l.Body)
	}
	if l.CanSend || l.Selected {
		t.Fatalf("a line shown other than it is sent can go: %+v", l)
	}
	wantUnshownWhy(t, l.Why)
	pv.Lines[0].CanSend, pv.Lines[0].Selected = true, true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
}

// The same of the review's body (the conversation's draft) and of a reply to a thread of
// the review of another person's pull request.
func TestReviewBodyAndReplyNotShownAsSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newThreadsFix(t)
	w.bodyDrafted(t, w.id, loneSelectorBody)
	mine := w.thread(t, "PRRT_mine")
	if _, err := w.review.DraftReply(ctx, pubUser, mine.ID, loneSelectorBody); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, err := w.review.PickReply(ctx, pubUser, mine.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	pv := w.prepareReview(t, w.id)
	if pv.Body == nil || pv.Body.CanSend || pv.Body.Selected {
		t.Fatalf("body = %+v", pv.Body)
	}
	wantUnshownWhy(t, pv.Body.Why)
	at := -1
	for i, r := range pv.Replies {
		if r.ReplyID == "" {
			continue
		}
		at = i
		if r.CanSend || r.Selected {
			t.Fatalf("a reply shown other than it is sent can go: %+v", r)
		}
		wantUnshownWhy(t, r.Why)
	}
	if at < 0 {
		t.Fatalf("the reply is not on the screen: %+v", pv.Replies)
	}
	// Handed back as selected, each is still refused by the comparison with the store.
	withBody := pv
	b := *pv.Body
	b.CanSend, b.Selected = true, true
	withBody.Body = &b
	if _, err := w.publish.ApproveReview(ctx, pubUser, withBody); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve with the body = %v", err)
	}
	withReply := pv
	withReply.Replies = append([]readmodel.RespondItem(nil), pv.Replies...)
	withReply.Replies[at].CanSend, withReply.Replies[at].Selected = true, true
	if _, err := w.publish.ApproveReview(ctx, pubUser, withReply); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve with the reply = %v", err)
	}
}

// A body the screen shows as it is sent goes as before: an emoji's selector stays.
func TestRespondBodyWithEmojiSelectorGoes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	line := f.lineThread(t)
	const body = "直しました ❤\ufe0f"
	if _, err := f.review.DraftReply(ctx, respMCP, line.ID, body); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, _, err := f.review.RequestReview(ctx, respMCP, "", f.change, "直しました"); err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 1 || !pv.Replies[0].CanSend || !pv.Replies[0].Selected || pv.Replies[0].Body.String() != body {
		t.Fatalf("replies = %+v", pv.Replies)
	}
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
}
