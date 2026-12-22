package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// A request in one line (ask, #243, openspec/changes/archive/2026-12-22-agent-watch design-ask.md 5 章) at the
// use-case layer: a change before its pull request, one's own pull request and another
// person's.

func askEvents(es []review.Event) (n int) {
	for _, e := range es {
		if e.Kind == review.EventAgentRequest && e.RequestKind == review.RequestAsk {
			n++
		}
	}
	return n
}

// Before a pull request: the user asks in one line, the event has the kind ask and count 0
// (never the note), the agent waits, takes it with no threads and no pr, and finishes it.
func TestAskAttackBeforeThePR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	const note = "秘密の一言 token=ghp_secret"
	for _, by := range []actor.Actor{pubMCP, pubAgent, actor.UserWeb} {
		if _, err := f.review.Request(ctx, by, RequestInput{Change: f.change, Kind: "ask", Note: note}); err == nil {
			t.Errorf("%s asked", by)
		}
	}
	if askEvents(f.allEvents(t)) != 0 {
		t.Fatal("a refused ask left an event")
	}
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: note})
	if err != nil {
		t.Fatalf("ask before the PR: %v", err)
	}
	if req.Kind != review.RequestAsk || req.State != review.RequestQueued || len(req.Threads) != 0 {
		t.Fatalf("request = %+v", req)
	}
	es := f.allEvents(t)
	if len(es) != 1 || es[0].Kind != review.EventAgentRequest || es[0].RequestKind != review.RequestAsk ||
		es[0].Count != 0 || es[0].Request != req.ID || es[0].By != "user" {
		t.Fatalf("events = %+v", es)
	}
	f.noText(t, "ghp_secret")
	f.noText(t, "秘密")
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "もう一つ"}); !errors.Is(err, review.ErrRequestKindOpen) {
		t.Errorf("the same kind twice: %v", err)
	}
	if askEvents(f.allEvents(t)) != 1 {
		t.Error("the refused second ask left an event")
	}
	// Replies stay refused before a pull request, and a fix with no threads.
	for _, k := range []string{"reply", "fix"} {
		if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: k, Note: "x"}); err == nil {
			t.Errorf("%s before the PR", k)
		}
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, MinWait)
	if err != nil || w.Status != "queued" || len(w.Requests) != 1 || w.Requests[0].ID != req.ID ||
		w.Requests[0].Kind != "ask" || w.Requests[0].PR != 0 || w.Requests[0].Note.String() != note {
		t.Fatalf("wait = %+v %v", w, err)
	}
	if res, err := f.query.Wait(ctx, pubMCP, f.change, MinWait, WaitOptions{}); err != nil || res.Requests != 1 {
		t.Errorf("wait_for_review requests = %d %v", res.Requests, err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, actor.AgentMCP("other"), req.ID); !errors.Is(err, review.ErrRequestTaken) {
		t.Errorf("the second take: %v", err)
	}
	got, err := f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil || got.Request.Kind != "ask" || got.Request.PR != 0 || len(got.Threads) != 0 || got.Threads == nil {
		t.Fatalf("taken = %+v %v", got, err)
	}
	if strings.Contains(jsonOf(t, got), `"pr"`) {
		t.Errorf("pr is not left out: %s", jsonOf(t, got))
	}
	// The conversation keeps it as the user's message.
	ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil || len(ms.Messages) == 0 || ms.Messages[0].Kind != "request" || ms.Messages[0].Request != req.ID {
		t.Errorf("messages: %+v %v", ms.Messages, err)
	}
	if _, err := f.review.Finish(ctx, actor.AgentMCP("other"), FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("another agent finished it: %v", err)
	}
	done, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Note: "やった"})
	if err != nil || done.State != review.RequestDone {
		t.Fatalf("finish: %+v %v", done, err)
	}
	// Ended: the same kind may be asked again.
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "次"}); err != nil {
		t.Errorf("ask again after it ended: %v", err)
	}
}

// The note's edges: needed, not blank, 2 KiB of UTF-8; no threads, even none that exist.
func TestAskAttackNoteAndThreads(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	ask := func(in RequestInput) error {
		in.Change, in.Kind = f.change, "ask"
		_, err := f.review.Request(ctx, pubUser, in)
		return err
	}
	for _, n := range []string{"", " ", "\n\t \n", "　"} {
		if err := ask(RequestInput{Note: n}); !errors.Is(err, review.ErrRequestAskNote) {
			t.Errorf("note %q: %v", n, err)
		}
	}
	if err := ask(RequestInput{Note: strings.Repeat("a", review.MaxRequestNoteBytes+1)}); !errors.Is(err, review.ErrRequestNote) {
		t.Errorf("2 KiB + 1: %v", err)
	}
	if err := ask(RequestInput{Note: "\xff\xfe"}); err == nil {
		t.Error("not UTF-8")
	}
	// 2049 bytes by 3-byte letters: counted in bytes.
	if err := ask(RequestInput{Note: strings.Repeat("あ", 683)}); !errors.Is(err, review.ErrRequestNote) {
		t.Errorf("683 x 3 bytes: %v", err)
	}
	if err := ask(RequestInput{Threads: []string{"th_x"}, Note: "x"}); err == nil {
		t.Error("a thread that is not there")
	}
	if es := f.allEvents(t); len(es) != 0 {
		t.Fatalf("refusals left events: %+v", es)
	}
	if err := ask(RequestInput{Note: strings.Repeat("a", review.MaxRequestNoteBytes)}); err != nil {
		t.Errorf("exactly 2 KiB: %v", err)
	}
}

// One's own pull request takes a request in one line besides the answers and the fix, with
// no threads even when threads wait; another person's pull request takes it besides the review.
func TestAskAttackOnPullRequests(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Threads: []string{line.ID}, Note: "x"}); !errors.Is(err, review.ErrRequestAskThreads) {
		t.Errorf("an ask with a thread: %v", err)
	}
	if f.thread(t, line.ID).NeedsAgent != true {
		t.Error("a refused ask handed the thread")
	}
	ask, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "CI を見て"})
	if err != nil {
		t.Fatalf("ask on a pull request: %v", err)
	}
	// The kinds are separate: a reply and the ask are open together.
	reply, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatalf("a reply beside the ask: %v", err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "二つ目"}); !errors.Is(err, review.ErrRequestKindOpen) {
		t.Errorf("a second ask: %v", err)
	}
	got, err := f.query.RequestTaken(ctx, pubMCP, ask.ID)
	if err != nil || got.Request.PR != 1 || len(got.Threads) != 0 {
		t.Errorf("taken ask on a PR = %+v %v", got, err)
	}
	// The ask held the thread's hand-off to nobody: only the reply's threads are handed.
	if _, err := f.review.Take(ctx, pubMCP, ask.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Cancel(ctx, pubUser, ask.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: ask.ID, Result: "done"}); !errors.Is(err, review.ErrRequestCanceled) {
		t.Errorf("finish after the cancel: %v", err)
	}
	_ = reply
}

func TestAskAttackOnTheirs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 3)
	if _, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "ask", Threads: []string{"th_x"}, Note: "x"}); err == nil {
		t.Error("an ask with threads on another person's pull request")
	}
	if _, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "ask"}); !errors.Is(err, review.ErrRequestAskNote) {
		t.Errorf("an ask with no note: %v", err)
	}
	for _, by := range []actor.Actor{pubMCP, actor.UserWeb} {
		if _, err := w.review.Request(ctx, by, RequestInput{Change: id, Kind: "ask", Note: "x"}); err == nil {
			t.Errorf("%s asked", by)
		}
	}
	ask, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "ask", Note: "この PR の意図は?"})
	if err != nil {
		t.Fatalf("ask on theirs: %v", err)
	}
	// An ask and a review are open together.
	if _, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "review", Note: "見て"}); err != nil {
		t.Errorf("a review beside the ask: %v", err)
	}
	if _, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "ask", Note: "again"}); !errors.Is(err, review.ErrRequestKindOpen) {
		t.Errorf("a second ask: %v", err)
	}
	if _, err := w.review.Take(ctx, pubMCP, ask.ID); err != nil {
		t.Fatal(err)
	}
	got, err := w.query.RequestTaken(ctx, pubMCP, ask.ID)
	if err != nil || got.Request.Kind != "ask" || got.Request.PR != 2 || len(got.Threads) != 0 {
		t.Errorf("taken = %+v %v", got, err)
	}
	// A proposal of a review is not tied to an ask.
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: "x", Request: ask.ID}); err == nil {
		t.Log("a review proposal was tied to an ask request")
	}
}

// A closed change takes no ask.
func TestAskAttackClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.updateStore(t, func(tx Tx) error {
		c, err := tx.Change(review.ChangeID(f.change))
		if err != nil {
			return err
		}
		c.State = review.StateClosed
		return tx.UpdateChange(c)
	})
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "x"}); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("an ask on a closed change: %v", err)
	}
	if askEvents(f.allEvents(t)) != 0 {
		t.Error("an event was left")
	}
}

// What the agent reads of the request is a readmodel.Request with no pr before a pull request.
func TestAskAttackRequestsList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "ask", Note: "x"}); err != nil {
		t.Fatal(err)
	}
	rs, err := f.query.Requests(ctx, pubMCP, f.change)
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("requests = %+v %v", rs, err)
	}
	var r readmodel.Request = rs.Requests[0]
	if r.Kind != "ask" || r.PR != 0 || r.Threads == nil || len(r.Threads) != 0 {
		t.Errorf("request = %+v", r)
	}
	if strings.Contains(jsonOf(t, r), `"pr"`) {
		t.Errorf("pr in %s", jsonOf(t, r))
	}
}
