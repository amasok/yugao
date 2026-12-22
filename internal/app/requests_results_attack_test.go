package app

import (
	"context"
	"testing"
)

// takenReply is a change with request req taken by pubMCP and a reply to the line thread
// drafted for it.
func takenReply(t *testing.T) (*sendFix, string, string) {
	t.Helper()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "上限を 5 分に", "", req.ID); err != nil {
		t.Fatal(err)
	}
	return f, line.ID, req.ID
}

// An accepted proposal stays under its request (as accepted); the edit-accept keeps the
// tie (edited, the user's now) and keeps the agent's text in the conversation under the
// same request.
func TestAttackResultsKeepTieAfterAccept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, th, req := takenReply(t)
	if _, err := f.review.AcceptSeen(ctx, pubUser, th, "上限を 5 分に", 1); err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Request != req || ds.Drafts[0].Proposal != "accepted" {
		t.Fatalf("accepted: %+v %v", ds, err)
	}
}

func TestAttackResultsKeepTieAfterEditAccept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, th, req := takenReply(t)
	if _, err := f.review.EditAccept(ctx, pubUser, th, "直した文", 1); err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Request != req || ds.Drafts[0].Proposal != "" ||
		ds.Drafts[0].Body.String() != "直した文" {
		t.Fatalf("edited: %+v %v", ds, err)
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range ms.Messages {
		if m.Kind == "edited" {
			n++
			if m.Request != req || m.Body.String() != "上限を 5 分に" {
				t.Errorf("edited message = %+v", m)
			}
		}
	}
	if n != 1 {
		t.Errorf("edited messages = %d", n)
	}
}

// A discard of a proposal of a request that was canceled and of one drafted by another
// request: each message names the request the proposal was tied to then, not another.
func TestAttackResultsDiscardNamesItsOwnRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, th, reqA := takenReply(t)
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: reqA, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if err := f.review.Discard(ctx, pubUser, th, 1); err != nil {
		t.Fatal(err)
	}
	// A second round on the same thread, tied to request B.
	reqB, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{th}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubMCP, reqB.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, th, "二度目", "", reqB.ID); err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Request != reqB.ID {
		t.Fatalf("second draft: %+v %v (request A must not leak: %s)", ds, err, reqA)
	}
	// The second draft goes on from the version thrown away.
	if err := f.review.Discard(ctx, pubUser, th, 2); err != nil {
		t.Fatal(err)
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range ms.Messages {
		if m.Kind == "discarded" {
			got[m.Body.String()] = m.Request
		}
	}
	if got["上限を 5 分に"] != reqA || got["二度目"] != reqB.ID {
		t.Errorf("discarded messages by body = %v (A %s, B %s)", got, reqA, reqB.ID)
	}
}

// A draft an agent wrote with no request, after the earlier one tied to a request was
// thrown away, is tied to nothing (the new row has no tie).
func TestAttackResultsRedraftAfterDiscardUntied(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, th, _ := takenReply(t)
	if err := f.review.Discard(ctx, pubUser, th, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, th, "結ばない"); err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Request != "" {
		t.Fatalf("redraft after discard: %+v %v", ds, err)
	}
}

// An agent's rewrite of its proposal with no request, after the request it was tied to
// has ended, is not an answer to that request: the old request must not show it.
func TestAttackResultsRewriteWithoutRequestAfterEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, th, req := takenReply(t)
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, th, "終わったあとの書き直し"); err != nil {
		t.Skipf("an agent cannot rewrite after the end: %v", err)
	}
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 1 {
		t.Fatalf("drafts %+v %v", ds, err)
	}
	if ds.Drafts[0].Request == req {
		t.Errorf("a rewrite with no request is shown under the ended request %s", req)
	}
}
