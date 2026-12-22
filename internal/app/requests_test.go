package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The round of a request (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3 章, tasks 10.5):
// the user asks, an agent waits for it and takes it (one of two at once), drafts a reply
// tied to it, the user accepts the proposal (it is then in what to send), and the agent
// finishes. Only the user asks; only the taker drafts for it and finishes it.
func TestRequestRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	in := RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Note: "上限は 5 分で入れた、と答えて"}
	for _, by := range []actor.Actor{pubMCP, pubAgent, actor.UserWeb} {
		if _, err := f.review.Request(ctx, by, in); err == nil {
			t.Errorf("%s asked an agent", by)
		}
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "review"}); !errors.Is(err, review.ErrRequestKindRole) {
		t.Errorf("a review of one's own pull request: %v", err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply"}); !errors.Is(err, review.ErrRequestNeedsThreads) {
		t.Errorf("a reply with no thread: %v", err)
	}
	// Not handed yet: the agent reaches nothing of the thread.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "x"); err == nil {
		t.Fatal("an agent drafted on a thread not handed")
	}
	req, err := f.review.Request(ctx, pubUser, in)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if req.State != review.RequestQueued || req.CreatedBy != pubUser {
		t.Fatalf("request = %+v", req)
	}
	if _, err := f.review.Request(ctx, pubUser, in); !errors.Is(err, review.ErrRequestKindOpen) {
		t.Errorf("the same kind again: %v", err)
	}
	// wait_for_review counts it; wait_for_request returns it at once.
	if res, err := f.query.Wait(ctx, pubMCP, f.change, time.Second, WaitOptions{AfterPublish: true}); err != nil || res.Requests != 1 {
		t.Errorf("wait_for_review's requests = %d %v", res.Requests, err)
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, time.Second)
	if err != nil || w.Status != "queued" || len(w.Requests) != 1 || w.Requests[0].ID != req.ID || w.Requests[0].Note.String() != in.Note {
		t.Fatalf("wait for a request = %+v %v", w, err)
	}
	// Two agents take it at once: one does.
	other := actor.AgentMCP("other")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, by := range []actor.Actor{pubMCP, other} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.review.Take(ctx, by, req.ID)
		}()
	}
	wg.Wait()
	taker, loser := pubMCP, other
	switch {
	case errs[0] == nil && errors.Is(errs[1], review.ErrRequestTaken):
	case errs[1] == nil && errors.Is(errs[0], review.ErrRequestTaken):
		taker, loser = other, pubMCP
	default:
		t.Fatalf("two takes: %v, %v", errs[0], errs[1])
	}
	got, err := f.query.RequestTaken(ctx, taker, req.ID)
	if err != nil || len(got.Threads) != 1 || got.Threads[0].ID != line.ID || len(got.Threads[0].Comments) == 0 {
		t.Fatalf("what was taken: %+v %v", got, err)
	}
	if _, err := f.review.DraftReplyFor(ctx, loser, line.ID, "横取り", "", req.ID); err == nil {
		t.Error("another agent drafted for the request")
	}
	if _, err := f.review.Finish(ctx, loser, FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("another agent finished it: %v", err)
	}
	if _, err := f.review.DraftReplyFor(ctx, taker, line.ID, "上限は 5 分にしました", "", req.ID); err != nil {
		t.Fatalf("draft for the request: %v", err)
	}
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "上限は 5 分にしました", 1); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if d := f.thread(t, line.ID).ReplyDraft; d == nil || !d.Picked || d.Proposal != "accepted" {
		t.Errorf("the accepted proposal is not in what to send: %+v", d)
	}
	done, err := f.review.Finish(ctx, taker, FinishInput{Request: req.ID, Result: "done", Note: "テストは通った"})
	if err != nil || done.State != review.RequestDone || done.ResultNote != "テストは通った" {
		t.Fatalf("finish: %+v %v", done, err)
	}
	if _, err := f.review.Finish(ctx, taker, FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestEnded) {
		t.Errorf("finish twice: %v", err)
	}
	// The conversation keeps the request as the user's message.
	ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil || len(ms.Messages) == 0 || ms.Messages[0].Kind != "request" || ms.Messages[0].Request != req.ID {
		t.Errorf("the conversation: %+v %v", ms.Messages, err)
	}
}

// A request the user canceled is not finished by its agent, and one taken that has not
// moved for 30 minutes is shown as stale.
func TestRequestCancelAndStale(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	in := RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}
	req, err := f.review.Request(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	f.clock.mu.Lock()
	f.clock.now = f.clock.now.Add(review.RequestStaleAfter)
	f.clock.mu.Unlock()
	rs, err := f.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 || !rs.Requests[0].Stale {
		t.Fatalf("stale: %+v %v", rs, err)
	}
	if _, err := f.review.Cancel(ctx, pubMCP, req.ID); err == nil {
		t.Error("an agent canceled")
	}
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestCanceled) {
		t.Errorf("finish after canceling: %v", err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); !errors.Is(err, review.ErrRequestCanceled) {
		t.Errorf("take after canceling: %v", err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "x", "", req.ID); err == nil {
		t.Error("a draft for a canceled request")
	}
	// Canceled, the kind may be asked again.
	if _, err := f.review.Request(ctx, pubUser, in); err != nil {
		t.Errorf("ask again: %v", err)
	}
	if w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, MinWait); err != nil || len(w.Requests) != 1 {
		t.Errorf("queued after asking again: %+v %v", w, err)
	}
}

// A draft tied to a request says so in the drafts read (the dashboard's section 4 puts it
// under the request), and one thrown away is kept in the conversation tied to the request.
func TestRequestResultsTied(t *testing.T) {
	t.Parallel()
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
	ds, err := f.query.Drafts(ctx, pubUser, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Request != req.ID || ds.Drafts[0].Proposal != "waiting" {
		t.Fatalf("drafts = %+v %v", ds, err)
	}
	if err := f.review.Discard(ctx, pubUser, line.ID, 1); err != nil {
		t.Fatal(err)
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, m := range ms.Messages {
		if m.Kind == "discarded" {
			found = true
			if m.Request != req.ID || m.Body.String() != "上限を 5 分に" {
				t.Errorf("discarded = %+v", m)
			}
		}
	}
	if !found {
		t.Errorf("no discarded message: %+v", ms.Messages)
	}
	// A draft of the user's own is tied to nothing.
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "自分で書く"); err != nil {
		t.Fatal(err)
	}
	if ds, err := f.query.Drafts(ctx, pubUser, f.change); err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Request != "" {
		t.Errorf("the user's draft = %+v %v", ds, err)
	}
}

// The open requests of a change are at most 3, one of a kind.
func TestCheckOpenRequests(t *testing.T) {
	t.Parallel()
	open := []review.Request{{Kind: review.RequestReply, State: review.RequestTaken}, {Kind: review.RequestFix, State: review.RequestQueued},
		{Kind: review.RequestReview, State: review.RequestDone}}
	if err := review.CheckOpenRequests(open, review.RequestReply); !errors.Is(err, review.ErrRequestKindOpen) {
		t.Errorf("same kind: %v", err)
	}
	if err := review.CheckOpenRequests(open, review.RequestReview); err != nil {
		t.Errorf("a third: %v", err)
	}
	three := append(open[:2:2], review.Request{Kind: "x", State: review.RequestQueued})
	if err := review.CheckOpenRequests(three, review.RequestReview); !errors.Is(err, review.ErrTooManyRequests) {
		t.Errorf("a fourth: %v", err)
	}
}

// Two sessions of one client are one writer: when both take a request at once, only one
// gets it (a second take by the same writer is refused, not taken again).
func TestRequestTakeSameWriterOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.review.Take(ctx, pubMCP, req.ID)
		}()
	}
	wg.Wait()
	ok, taken := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, review.ErrRequestTaken):
			taken++
		}
	}
	if ok != 1 || taken != 1 {
		t.Fatalf("two takes by one writer: %v, %v", errs[0], errs[1])
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); !errors.Is(err, review.ErrRequestTaken) {
		t.Errorf("a take after the take: %v", err)
	}
}

// wait_for_review ends with "request" when the user asks while it waits, and not for a
// request that was queued before it began.
func TestWaitEndsOnRequest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.query.Wait(ctx, pubMCP, f.change, time.Second, WaitOptions{AfterPublish: true})
	if err != nil || res.Status != readmodel.WaitTimeout || res.Requests != 1 {
		t.Fatalf("a request queued before the wait: %+v %v", res, err)
	}
	done := make(chan readmodel.WaitResult, 1)
	go func() {
		res, err := f.query.Wait(ctx, pubMCP, f.change, 20*time.Second, WaitOptions{AfterPublish: true})
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	time.Sleep(300 * time.Millisecond)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "review_note_unused"}); err == nil {
		t.Fatal("an unknown kind was asked")
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{line.ID}}); err == nil {
		t.Fatal("fix was asked before stage 11")
	}
	// Cancel the first and ask again: a new id while waiting.
	rs, err := f.query.Requests(ctx, pubUser, f.change)
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("requests: %+v %v", rs, err)
	}
	if _, err := f.review.Cancel(ctx, pubUser, rs.Requests[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-done:
		if res.Status != readmodel.WaitRequest || res.Requests != 1 || res.NextAction == "" {
			t.Errorf("the wait = %+v", res)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the wait did not end on the request")
	}
}
