package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The attack side of the narrowed wait and the release (openspec/changes/archive/2026-12-22-agent-watch
// design-wait.md 3.4・4.5, #242): other changes' requests, what a release is refused after,
// races with take/cancel/draft, rows written to the store's file, and control characters.

// otherChange makes a second change (branch feat/y) and returns its id.
func (f *sendFix) otherChange(t *testing.T) string {
	t.Helper()
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "other")
	c2, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Head: "feat/y", Title: "別の変更"})
	if err != nil {
		t.Fatal(err)
	}
	return string(c2.ID)
}

// seedQueued writes a queued request of change id (as the user's TUI would) and returns its id.
func (f *sendFix) seedQueued(t *testing.T, n int, change string, extra string) string {
	t.Helper()
	if _, err := f.sqlDB(t).Exec(`INSERT INTO agent_requests (id, change_id, kind, head_oid, state, created_by, created_at, updated_at`+extra+`)
VALUES (?, ?, 'reply','x','queued','user:tui','2031-05-05T12:00:00.000000000Z','2031-05-05T12:00:00.000000000Z')`, reqID(n), change); err != nil {
		t.Fatal(err)
	}
	return reqID(n)
}

func TestAttackWaitNarrowedIgnoresOtherChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req1, _ := f.askReply(t)
	c2 := f.otherChange(t)
	id2 := f.seedQueued(t, 2, c2, "")
	ids := func(rf RequestFilter) map[string]bool {
		w, err := f.query.WaitRequests(ctx, pubMCP, rf, MinWait)
		if err != nil {
			t.Fatalf("%+v: %v", rf, err)
		}
		m := map[string]bool{}
		for _, r := range w.Requests {
			m[r.ID] = true
		}
		return m
	}
	if m := ids(RequestFilter{Change: f.change}); len(m) != 1 || !m[req1.ID] {
		t.Errorf("change 1: %v", m)
	}
	if m := ids(RequestFilter{Change: c2}); len(m) != 1 || !m[id2] {
		t.Errorf("change 2: %v", m)
	}
	if m := ids(RequestFilter{}); len(m) != 2 {
		t.Errorf("unnarrowed: %v", m)
	}
	// The other change's queued request does not wake a wait on this one: cancel ours, and
	// the wait on ours times out although the other change has one queued.
	if _, err := f.review.Cancel(ctx, pubUser, req1.ID); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait)
	if err != nil || w.Status != "timeout" || len(w.Requests) != 0 {
		t.Errorf("woken by another change: %+v %v", w, err)
	}
	if time.Since(start) < MinWait/2 {
		t.Errorf("returned at once (%v)", time.Since(start))
	}
	// Lanes: only the change that has the lane.
	f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(c2), "prj-b") })
	if m := ids(RequestFilter{Lane: "prj-b"}); len(m) != 1 || !m[id2] {
		t.Errorf("lane of change 2: %v", m)
	}
	if m := ids(RequestFilter{Lane: "prj-b", Change: f.change}); len(m) != 0 {
		t.Errorf("change 1 with change 2's lane: %v", m)
	}
}

// A request released on one change is not returned to a narrowed wait on another.
func TestAttackReleasedOnlyToItsChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	c2 := f.otherChange(t)
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x"}); err != nil {
		t.Fatal(err)
	}
	w, err := f.query.WaitRequests(ctx, actor.AgentMCP("b"), RequestFilter{Change: c2}, MinWait)
	if err != nil || len(w.Requests) != 0 {
		t.Errorf("a released request of change 1 on a wait for change 2: %+v %v", w, err)
	}
}

// A proposal with no body tied to the request moves it too: the release is refused after
// it. So is a proposal with a body, and a draft.
func TestAttackReleaseAfterProposal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, in := range map[string]ProposeReviewInput{
		"no body":   {Event: "COMMENT"},
		"with body": {Event: "COMMENT", Body: "全体として良いです"},
		"body only": {Body: "全体として良いです"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTheirsFix(t)
			f.change = f.start(t)
			f.give(t, f.change)
			req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "review"})
			if err != nil {
				t.Fatalf("ask a review: %v", err)
			}
			if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
				t.Fatal(err)
			}
			f.later(time.Second)
			in.Request = req.ID
			if _, err := f.review.ProposeReview(ctx, pubMCP, "", f.change, in); err != nil {
				t.Fatalf("propose: %v", err)
			}
			f.later(time.Second)
			if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x"}); !errors.Is(err, review.ErrRequestReleaseMade) {
				t.Errorf("released after a proposal (%s): %v", name, err)
			}
			got, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Note: "ok"})
			if err != nil || got.State != review.RequestDone {
				t.Errorf("done after the refused release: %+v %v", got, err)
			}
		})
	}
}

// Rows written to the store's file: a taken row with no taken_at, a queued one with a
// taker, one taken by someone else, one with updated_at after taken_at.
func TestAttackReleaseBadRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	rel := func(by actor.Actor, id string) (review.Request, error) {
		return f.review.Finish(ctx, by, FinishInput{Request: id, Result: "release", Note: "x"})
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := f.sqlDB(t).Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// taken, taken_at NULL.
	id1 := f.seedQueued(t, 1, f.change, "")
	exec(`UPDATE agent_requests SET state='taken', taken_by=? WHERE id=?`, string(pubMCP), id1)
	if got, err := rel(pubMCP, id1); err == nil {
		t.Errorf("released a taken row with no taken_at: %+v", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM agent_requests WHERE id=? AND state='taken'`, id1); n != 1 {
		t.Errorf("the row moved (%d)", n)
	}
	// queued with a taker (already released): not yours again.
	id2 := f.seedQueued(t, 2, f.change, "")
	exec(`UPDATE agent_requests SET taken_by=? WHERE id=?`, string(pubMCP), id2)
	if _, err := rel(pubMCP, id2); err == nil {
		t.Error("released a queued request")
	}
	// taken by another.
	id3 := f.seedQueued(t, 3, f.change, "")
	exec(`UPDATE agent_requests SET state='taken', taken_by=?, taken_at=updated_at WHERE id=?`, string(pubMCP), id3)
	if _, err := rel(actor.AgentMCP("other"), id3); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("another's: %v", err)
	}
	// updated_at after taken_at (a draft was tied).
	id4 := f.seedQueued(t, 4, f.change, "")
	exec(`UPDATE agent_requests SET state='taken', taken_by=?, taken_at='2031-05-05T12:00:00.000000000Z', updated_at='2031-05-05T12:00:01.000000000Z' WHERE id=?`, string(pubMCP), id4)
	if _, err := rel(pubMCP, id4); !errors.Is(err, review.ErrRequestReleaseMade) {
		t.Errorf("made: %v", err)
	}
	// updated_at before taken_at (a clock set back): released.
	id5 := f.seedQueued(t, 5, f.change, "")
	exec(`UPDATE agent_requests SET state='taken', taken_by=?, taken_at='2031-05-05T12:00:01.000000000Z', updated_at='2031-05-05T12:00:00.000000000Z' WHERE id=?`, string(pubMCP), id5)
	got, err := rel(pubMCP, id5)
	if err != nil || got.State != review.RequestQueued || !got.TakenAt.IsZero() {
		t.Errorf("a clock set back: %+v %v", got, err)
	}
	// every other state refuses.
	for _, st := range []string{"done", "failed", "withdrawn", "canceled"} {
		id := f.seedQueued(t, 10, f.change, "")
		exec(`UPDATE agent_requests SET state=?, taken_by=?, taken_at=updated_at WHERE id=?`, st, string(pubMCP), id)
		if _, err := rel(pubMCP, id); err == nil {
			t.Errorf("released a %s request", st)
		}
		exec(`DELETE FROM agent_requests WHERE id=?`, id)
	}
	// A request that is not there, and the user (not a writer of it).
	if _, err := rel(pubMCP, reqID(99)); err == nil {
		t.Error("released a request not there")
	}
	if _, err := rel(pubUser, id5); err == nil {
		t.Error("the user released")
	}
}

// Release and cancel at once: one of them wins, and the row is in one state only.
func TestAttackReleaseVsCancel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		f := publishedReviewed(t, false)
		req, _ := f.askReply(t)
		if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
			t.Fatal(err)
		}
		f.later(time.Second)
		var wg sync.WaitGroup
		var relErr, canErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, relErr = f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x"})
		}()
		go func() {
			defer wg.Done()
			_, canErr = f.review.Cancel(ctx, pubUser, req.ID)
		}()
		wg.Wait()
		var state string
		if err := f.sqlDB(t).QueryRow(`SELECT state FROM agent_requests WHERE id=?`, req.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		switch state {
		case "canceled":
			// Cancel won, or cancel came after the release: both are fine, but cancel itself did not fail.
			if canErr != nil {
				t.Errorf("canceled, but cancel failed: %v", canErr)
			}
		case "queued":
			// Release won and cancel after a release... cancel of a queued is allowed, so it must not fail silently.
			if relErr != nil {
				t.Errorf("queued, but release failed: %v", relErr)
			}
			if canErr == nil {
				t.Errorf("both release and cancel took effect and the state is queued")
			}
		default:
			t.Errorf("state %s (release %v, cancel %v)", state, relErr, canErr)
		}
	}
}

// Two releases at once: exactly one wins. Release and a second take: the taken_by is
// the latest taker's, and the state is never queued with a taken_at.
func TestAttackReleaseTwiceAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	f.later(time.Second)
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x"}); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Errorf("%d releases won", wins)
	}
}

// A release and a draft tied to the request at once: never a queued request with a draft.
func TestAttackReleaseVsDraft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := 0; i < 8; i++ {
		f := publishedReviewed(t, false)
		req, line := f.askReply(t)
		if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
			t.Fatal(err)
		}
		f.later(time.Second)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x"})
		}()
		go func() {
			defer wg.Done()
			_, _ = f.review.DraftReplyFor(ctx, pubMCP, line, "下書き", "", req.ID)
		}()
		wg.Wait()
		var state string
		if err := f.sqlDB(t).QueryRow(`SELECT state FROM agent_requests WHERE id=?`, req.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if n := f.countRows(t, `SELECT count(*) FROM gh_replies WHERE request_id = ?`, req.ID); n > 0 && state != "taken" {
			t.Errorf("a draft is tied to a request that is %s", state)
		}
	}
}

// Release and a take of the same request by another agent at once: after the release, the
// request is the second taker's or still queued; never taken by the releaser.
func TestAttackReleaseThenTakeRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	b := actor.AgentMCP("b")
	for i := 0; i < 4; i++ {
		if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
			t.Fatalf("round %d take: %v", i, err)
		}
		f.later(time.Second)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "x"})
		}()
		go func() {
			defer wg.Done()
			_, _ = f.review.Take(ctx, b, req.ID)
		}()
		wg.Wait()
		var state, by string
		var at *string
		if err := f.sqlDB(t).QueryRow(`SELECT state, coalesce(taken_by,''), taken_at FROM agent_requests WHERE id=?`, req.ID).Scan(&state, &by, &at); err != nil {
			t.Fatal(err)
		}
		if state == "queued" && at != nil {
			t.Errorf("queued with taken_at %s", *at)
		}
		if state == "taken" && (at == nil || by == "") {
			t.Errorf("taken with no taker/at: %q %v", by, at)
		}
		if state == "taken" {
			// b took it: b puts it back so the next round starts from queued.
			f.later(time.Second)
			if _, err := f.review.Finish(ctx, b, FinishInput{Request: req.ID, Result: "release", Note: "y"}); err != nil {
				t.Fatalf("b's release: %v", err)
			}
		}
		f.later(time.Second)
	}
}

// A_and_B waiting without narrowing, releasing in turn: the wait ends in a timeout at
// once (no ping-pong), and a request put by the user again is returned to both.
func TestAttackUnnarrowedWaitsAfterRelease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	a, b := pubMCP, actor.AgentMCP("b")
	for i, by := range []actor.Actor{a, b} {
		if _, err := f.review.Take(ctx, by, req.ID); err != nil {
			t.Fatalf("take %d: %v", i, err)
		}
		f.later(time.Second)
		if _, err := f.review.Finish(ctx, by, FinishInput{Request: req.ID, Result: "release", Note: "no"}); err != nil {
			t.Fatalf("release %d: %v", i, err)
		}
		f.later(time.Second)
		for _, w := range []actor.Actor{a, b} {
			got, err := f.query.WaitRequests(ctx, w, RequestFilter{}, MinWait)
			if err != nil || len(got.Requests) != 0 {
				t.Errorf("round %d: %s got %+v %v", i, w, got, err)
			}
		}
	}
	rs, err := f.query.Requests(ctx, a, "")
	if err != nil || len(rs.Requests) != 1 || rs.Requests[0].ReleasedBy.String() != string(b) {
		t.Errorf("released_by after two releases: %+v %v", rs, err)
	}
}

// Control characters in who released and the note, written to the store's file or sent.
func TestAttackReleaseTermsafe(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	id := f.seedQueued(t, 1, f.change, "")
	if _, err := f.sqlDB(t).Exec(`UPDATE agent_requests SET taken_by=?, result_note=? WHERE id=?`,
		"agent:mcp:\x1b[31mevil\x07‮", "\x1b]0;title\x07note‮⁦", id); err != nil {
		t.Fatal(err)
	}
	bad := "\x1b\x07‮⁦"
	rs, err := f.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("%+v %v", rs, err)
	}
	r := rs.Requests[0]
	if strings.ContainsAny(r.ReleasedBy.String(), bad) || strings.ContainsAny(r.ResultNote.String(), bad) || r.TakenBy != "" {
		t.Errorf("not clean: %q %q taken_by %q", r.ReleasedBy.String(), r.ResultNote.String(), r.TakenBy.String())
	}
	if r.ReleasedBy == "" {
		t.Error("released_by is empty")
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, MinWait)
	if err != nil || len(w.Requests) != 1 || strings.ContainsAny(w.Requests[0].ReleasedBy.String(), bad) {
		t.Errorf("wait: %+v %v", w, err)
	}
	// A note typed by the agent in a release is cleaned too.
	f2 := publishedReviewed(t, false)
	req, _ := f2.askReply(t)
	if _, err := f2.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	f2.later(time.Second)
	if _, err := f2.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "release", Note: "\x1b[2Jwipe‮"}); err != nil {
		t.Logf("a note with control characters is refused: %v", err)
		return
	}
	rs, err = f2.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 || strings.ContainsAny(rs.Requests[0].ResultNote.String(), bad+"\x1b") {
		t.Errorf("the note shown: %+v %v", rs, err)
	}
}

// The wait's bounds still hold with a filter, and a lane of 33+ characters / with
// control characters is refused before any wait.
func TestAttackWaitFilterBounds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.askReply(t)
	var ie *InputError
	for _, d := range []time.Duration{0, MinWait - 1, MaxRequestWait + 1} {
		if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: f.change}, d); !errors.As(err, &ie) || ie.Field != "timeout" {
			t.Errorf("timeout %v: %v", d, err)
		}
	}
	for _, l := range []review.Lane{review.Lane(strings.Repeat("a", 200)), "a b", "a\x00b", "a\nb", "ＡＢ", "a/b"} {
		if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Lane: l}, MaxRequestWait); !errors.As(err, &ie) || ie.Field != "lane" {
			t.Errorf("lane %q: %v", l, err)
		}
	}
	for _, c := range []string{"pr:0", "pr:-1", "nope", "\x1b[31m", strings.Repeat("x", 5000)} {
		if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{Change: c}, MaxRequestWait); err == nil {
			t.Errorf("change %q was taken", c)
		}
	}
}

// A request from the TUI with a lane: a change with a lane keeps it, even when the same
// request is asked twice at once; a bad lane makes no request.
func TestAttackRequestLaneKeepsAgentLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), "agent-lane") })
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Lane: "tui-lane"}); err != nil {
		t.Fatal(err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM changes WHERE lane = 'agent-lane'`); n != 1 {
		t.Errorf("the agent's lane was changed (%d)", n)
	}
	if n := f.countRows(t, `SELECT count(*) FROM changes WHERE lane = 'tui-lane'`); n != 0 {
		t.Errorf("the TUI's lane was put over it (%d)", n)
	}
	f2 := publishedReviewed(t, false)
	line2 := f2.lineThread(t)
	for _, l := range []review.Lane{"-bad", "A B", review.Lane(strings.Repeat("a", 100))} {
		if _, err := f2.review.Request(ctx, pubUser, RequestInput{Change: f2.change, Kind: "reply", Threads: []string{line2.ID}, Lane: l}); err == nil {
			t.Errorf("lane %q taken", l)
		}
	}
	if n := f2.countRows(t, `SELECT count(*) FROM agent_requests`); n != 0 {
		t.Errorf("%d requests made by refused asks", n)
	}
	if n := f2.countRows(t, `SELECT count(*) FROM changes WHERE lane IS NOT NULL AND lane <> ''`); n != 0 {
		t.Errorf("a lane was put by a refused ask")
	}
}
