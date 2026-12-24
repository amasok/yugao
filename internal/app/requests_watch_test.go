package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The wait for a request narrowed by the change and the lane, and a request put back in
// the queue (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 3・4 章, #242).

func (f *sendFix) later(d time.Duration) {
	f.clock.mu.Lock()
	f.clock.now = f.clock.now.Add(d)
	f.clock.mu.Unlock()
}

func (f *sendFix) eventCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.sqlDB(t).QueryRow(`SELECT count(*) FROM events`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWaitRequestsNarrowed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	wait := func(rf RequestFilter) (int, error) {
		w, err := f.query.WaitRequests(ctx, pubMCP, rf, MinWait)
		return len(w.Requests), err
	}
	if n, err := wait(RequestFilter{Change: f.change}); err != nil || n != 1 {
		t.Errorf("narrowed to its change: %d %v", n, err)
	}
	// The change has no lane: a wait on a lane does not get it.
	if n, err := wait(RequestFilter{Lane: "prj-a"}); err != nil || n != 0 {
		t.Errorf("a lane the change has not: %d %v", n, err)
	}
	f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), "prj-a") })
	if n, err := wait(RequestFilter{Lane: "prj-a"}); err != nil || n != 1 {
		t.Errorf("its lane: %d %v", n, err)
	}
	if n, err := wait(RequestFilter{Change: f.change, Lane: "prj-a"}); err != nil || n != 1 {
		t.Errorf("both: %d %v", n, err)
	}
	for _, l := range []review.Lane{"prj", "PRJ-A", "prj-a2"} {
		if n, err := wait(RequestFilter{Lane: l}); err != nil || n != 0 {
			t.Errorf("lane %q is not exactly the change's: %d %v", l, n, err)
		}
	}
	// A change not there and a lane not of its form are refused at once, with no wait.
	start := time.Now()
	var ie *InputError
	if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: "pr:999"}, MaxRequestWait); !errors.As(err, &ie) || ie.Field != "change" {
		t.Errorf("a change not there: %v", err)
	}
	if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: "-bad"}, MaxRequestWait); !errors.As(err, &ie) || ie.Field != "lane" {
		t.Errorf("a lane not of its form: %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the refusals waited %v", d)
	}
	_ = req
}

func TestRequestRelease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	other := actor.AgentMCP("other")
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
	events := f.eventCount(t)
	rel := FinishInput{Request: req.ID, Result: "release", Note: "prj-b の担当です"}
	var ie *InputError
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release"}); !errors.As(err, &ie) || ie.Field != "note" {
		t.Errorf("release with no note: %v", err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x", Commit: "0123456789abcdef0123456789abcdef01234567"}); !errors.As(err, &ie) || ie.Field != "commit" {
		t.Errorf("release with a commit: %v", err)
	}
	if _, err := f.review.Finish(ctx, other, rel); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("released by an agent that did not take it: %v", err)
	}
	got, err := f.review.Finish(ctx, pubMCP, rel)
	if err != nil || got.State != review.RequestQueued || got.TakenBy != pubMCP || !got.TakenAt.IsZero() || got.ResultNote != rel.Note {
		t.Fatalf("release: %+v %v", got, err)
	}
	if n := f.eventCount(t); n != events {
		t.Errorf("release wrote events: %d → %d", events, n)
	}
	rs, err := f.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 || rs.Requests[0].TakenBy != "" || rs.Requests[0].ReleasedBy.String() != string(pubMCP) || rs.Requests[0].ResultNote.String() != rel.Note {
		t.Errorf("as shown: %+v %v", rs, err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, rel); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("released twice: %v", err)
	}
	// Not returned to a wait that does not narrow; returned to one that does.
	if w, err := f.query.WaitRequests(ctx, other, RequestFilter{}, MinWait); err != nil || w.Status != "timeout" || len(w.Requests) != 0 {
		t.Errorf("a released request to a wait not narrowed: %+v %v", w, err)
	}
	if w, err := f.query.WaitRequests(ctx, other, RequestFilter{Change: f.change}, MinWait); err != nil || len(w.Requests) != 1 {
		t.Errorf("a released request to a narrowed wait: %+v %v", w, err)
	}
	// Another agent takes it by its id and finishes it.
	f.later(time.Second)
	if got, err := f.review.Take(ctx, other, req.ID); err != nil || got.TakenBy != other {
		t.Fatalf("take a released request: %+v %v", got, err)
	}
	if got, err := f.review.Finish(ctx, other, FinishInput{Request: req.ID, Result: "done", Note: "済み"}); err != nil || got.State != review.RequestDone || got.ResultNote != "済み" {
		t.Errorf("finish after release: %+v %v", got, err)
	}
}

// A request something was tied to after it was taken is not released; nor a canceled one.
func TestRequestReleaseRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, line := f.askReply(t)
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "下書き", "", req.ID); err != nil {
		t.Fatal(err)
	}
	rel := FinishInput{Request: req.ID, Result: "release", Note: "担当外"}
	if _, err := f.review.Finish(ctx, pubMCP, rel); !errors.Is(err, review.ErrRequestReleaseMade) {
		t.Errorf("released after a draft: %v", err)
	}
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, rel); !errors.Is(err, review.ErrRequestCanceled) {
		t.Errorf("released after canceling: %v", err)
	}
}

// Two agents that wait without narrowing and release what they take: after one release,
// neither gets it again.
func TestRequestReleaseNoPingPong(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	a, b := pubMCP, actor.AgentMCP("other")
	w, err := f.query.WaitRequests(ctx, a, RequestFilter{}, MinWait)
	if err != nil || len(w.Requests) != 1 {
		t.Fatalf("wait: %+v %v", w, err)
	}
	if _, err := f.review.Take(ctx, a, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, a, FinishInput{Request: req.ID, Result: "release", Note: "担当外"}); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{a, b} {
		if w, err := f.query.WaitRequests(ctx, by, RequestFilter{}, MinWait); err != nil || len(w.Requests) != 0 {
			t.Errorf("%s got the released request again: %+v %v", by, w, err)
		}
	}
}

// A released request: returned to a wait narrowed by its lane; the next taker does not
// carry the releaser's word; canceled after the release, the releaser is not shown as its
// taker. A draft tied at the very time it was taken (the clock not moved) still keeps it
// from being released.
func TestRequestReleaseAfterwards(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, line := f.askReply(t)
	f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), "prj-a") })
	other := actor.AgentMCP("other")
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "担当外"}); err != nil {
		t.Fatal(err)
	}
	if w, err := f.query.WaitRequests(ctx, other, RequestFilter{Lane: "prj-a"}, MinWait); err != nil || len(w.Requests) != 1 {
		t.Errorf("a released request to a wait narrowed by its lane: %+v %v", w, err)
	}
	f.later(time.Second)
	got, err := f.review.Take(ctx, other, req.ID)
	if err != nil || got.ResultNote != "" {
		t.Errorf("the next taker carries the releaser's word: %+v %v", got, err)
	}
	// Tied at the time it was taken (the clock stands still): not released.
	if _, err := f.review.DraftReplyFor(ctx, other, line, "下書き", "", req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, other, FinishInput{Request: req.ID, Result: "release", Note: "x"}); !errors.Is(err, review.ErrRequestReleaseMade) {
		t.Errorf("released after a draft at the same time: %v", err)
	}

	// Another request, released and then canceled by the user.
	g := publishedReviewed(t, false)
	req2, _ := g.askReply(t)
	if _, err := g.review.Take(ctx, pubMCP, req2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := g.review.Finish(ctx, pubMCP, FinishInput{Request: req2.ID, Result: "release", Note: "担当外"}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.review.Cancel(ctx, pubUser, req2.ID); err != nil {
		t.Fatal(err)
	}
	rs, err := g.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 || rs.Requests[0].TakenBy != "" || rs.Requests[0].ReleasedBy.String() != string(pubMCP) {
		t.Errorf("canceled after release: %+v %v", rs, err)
	}
}

// A wait that is waiting picks up a request released meanwhile (narrowed).
func TestRequestReleasePickedUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	w := startWait(t, f.query, f.st, func(q *Query) (readmodel.RequestWait, error) {
		return q.WaitRequests(ctx, actor.AgentMCP("other"), RequestFilter{Change: f.change}, 20*time.Second)
	})
	if !w.running() {
		t.Fatalf("the wait ended before the release: %+v %v", w.res, w.err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "担当外"}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.end(t).res.Requests); w.err != nil || n != 1 {
		t.Errorf("the wait did not pick up the released request: %d, %v", n, w.err)
	}
}

// The user's request from a lane TUI puts the lane on a change with none, and leaves an
// agent's lane alone (design-wait.md 3.3, Q5).
func TestRequestPutsLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Lane: "-bad"}); err == nil {
		t.Error("a lane not of its form was taken")
	}
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Lane: "prj-a"})
	if err != nil {
		t.Fatal(err)
	}
	if w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: "prj-a"}, MinWait); err != nil || len(w.Requests) != 1 {
		t.Errorf("the TUI's lane was not put: %+v %v", w, err)
	}
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	// The change has a lane now (as an agent's would be): another lane does not change it.
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Lane: "prj-b"}); err != nil {
		t.Fatal(err)
	}
	if w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: "prj-a"}, MinWait); err != nil || len(w.Requests) != 1 {
		t.Errorf("the lane was changed: %+v %v", w, err)
	}
}
