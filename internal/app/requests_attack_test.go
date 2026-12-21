package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The attack side of the requests (tui-redesign stage 10a): limits, the writers, the race
// of two takes, a canceled request, what the agent is shown, and rows written to the
// store's file by whoever can write it.

func (f *sendFix) askReply(t *testing.T) (review.Request, string) {
	t.Helper()
	line := f.lineThread(t)
	req, err := f.review.Request(context.Background(), pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return req, line.ID
}

func (f *sendFix) sqlDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func reqID(n int) string { return fmt.Sprintf("req_01J%023d", n) }

func TestRequestAttackInputLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	ask := func(in RequestInput) error {
		in.Change = f.change
		_, err := f.review.Request(ctx, pubUser, in)
		return err
	}
	if err := ask(RequestInput{Kind: "reply", Threads: []string{line.ID}, Note: strings.Repeat("a", review.MaxRequestNoteBytes+1)}); !errors.Is(err, review.ErrRequestNote) {
		t.Errorf("a note of 2 KiB + 1: %v", err)
	}
	if err := ask(RequestInput{Kind: "reply", Threads: []string{line.ID}, Note: "\xff\xfe"}); !errors.Is(err, review.ErrRequestNote) {
		t.Errorf("a note that is not UTF-8: %v", err)
	}
	for _, k := range []string{"", "REPLY", "fix ", "reply\n", "@r"} {
		if err := ask(RequestInput{Kind: k, Threads: []string{line.ID}}); err == nil {
			t.Errorf("kind %q was taken", k)
		}
	}
	// A fix is asked only with a worktree made (stage 11): without git for it, none.
	if err := ask(RequestInput{Kind: "fix", Threads: []string{line.ID}}); !errors.Is(err, errFixNoGit) {
		t.Errorf("a fix with no worktree: %v", err)
	}
	many := make([]string, review.MaxRequestThreads+1)
	for i := range many {
		many[i] = line.ID
	}
	if err := ask(RequestInput{Kind: "reply", Threads: many}); !errors.Is(err, review.ErrRequestThreads) {
		t.Errorf("51 threads: %v", err)
	}
	for _, bad := range []string{"", "thr_x", "../etc", line.ID + "x", "t_01J00000000000000000000000"} {
		if err := ask(RequestInput{Kind: "reply", Threads: []string{bad}}); err == nil {
			t.Errorf("thread %q was taken", bad)
		}
	}
	if err := ask(RequestInput{Kind: "review", Threads: []string{line.ID}}); err == nil {
		t.Error("a review with threads")
	}
	if got := f.countRows(t, `SELECT count(*) FROM agent_requests`); got != 0 {
		t.Fatalf("%d requests were written by refused asks", got)
	}
	// Exactly 2 KiB, and the same thread named twice, is taken once.
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID, line.ID},
		Note: strings.Repeat("あ", review.MaxRequestNoteBytes/3) + "aa"})
	if err != nil {
		t.Fatalf("a note of exactly 2 KiB: %v", err)
	}
	if len(req.Threads) != 1 {
		t.Errorf("threads = %v, want deduplicated", req.Threads)
	}
	// An unknown change.
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: "chg_01J00000000000000000000000", Kind: "reply", Threads: []string{line.ID}}); err == nil {
		t.Error("a request on no change")
	}
}

func TestRequestAttackHeldAndNotGitHubThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.SetHold(ctx, pubUser, line.ID, review.HoldHold); err != nil {
		t.Fatalf("hold: %v", err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err == nil {
		t.Fatal("a held thread was handed through a request")
	}
	if f.countRows(t, `SELECT count(*) FROM agent_requests`) != 0 || f.countRows(t, `SELECT count(*) FROM agent_messages WHERE kind='request'`) != 0 {
		t.Error("a refused request left a row or a message")
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "x"); err == nil {
		t.Error("the agent reached the held thread")
	}
}

// Stale is exactly 30 minutes after the last move, and only for a taken request.
func TestRequestAttackStaleExact(t *testing.T) {
	t.Parallel()
	at := time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC)
	r := review.Request{State: review.RequestTaken, UpdatedAt: at}
	if !r.Stale(at.Add(review.RequestStaleAfter)) || r.Stale(at.Add(review.RequestStaleAfter-time.Nanosecond)) {
		t.Error("the stale boundary is not 30 minutes exactly")
	}
	for _, s := range []review.RequestState{review.RequestQueued, review.RequestDone, review.RequestCanceled} {
		if (review.Request{State: s, UpdatedAt: at}).Stale(at.Add(48 * time.Hour)) {
			t.Errorf("a %s request is stale", s)
		}
	}
}

// A local thread (not GitHub's) cannot be asked about.
func TestRequestAttackLocalThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "ローカル", Path: "a.go", Line: 1})
	if err != nil {
		t.Fatalf("local thread: %v", err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{string(th.ID)}}); err == nil {
		t.Error("a local thread was asked about")
	}
}

func TestRequestAttackOpenLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, line := f.askReply(t)
	cid := req.ChangeID
	// Another kind open (written to the file) and a third: a fourth is refused by the count.
	db := f.sqlDB(t)
	for i, k := range []string{"fix", "review"} {
		if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,?,?, 'queued','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, reqID(i+1), string(cid), k, req.HeadOID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	// 2 open now: a reply is allowed (3), then a fourth of the same kind is refused anyway.
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line}}); err != nil {
		t.Fatalf("the third open: %v", err)
	}
	if _, err := db.Exec(`UPDATE agent_requests SET state='canceled' WHERE id = ?`, reqID(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,'fix',?, 'taken','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z'), (?,?,'fix',?, 'queued','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`,
		reqID(7), string(cid), req.HeadOID, reqID(8), string(cid), req.HeadOID); err != nil {
		t.Fatal(err)
	}
	// Open: review, reply, fix, fix = 4 in the file. Asking a review again: same kind.
	if _, err := db.Exec(`UPDATE agent_requests SET state='canceled' WHERE kind='reply'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line}}); !errors.Is(err, review.ErrTooManyRequests) {
		t.Errorf("a request past the limits: %v", err)
	}
}

// Past 200 requests the oldest ended go; those open stay, and so do the newest.
func TestRequestAttackPruneKeepsOpen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, line := f.askReply(t) // the oldest row, and open
	db := f.sqlDB(t)
	cid := string(req.ChangeID)
	// A taken fix row too, open and older than every ended one that follows.
	if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, head_oid, state, taken_by, created_by, created_at, updated_at)
VALUES (?,?,'fix',?, 'taken','agent:mcp:x','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, reqID(5), cid, req.HeadOID); err != nil {
		t.Fatal(err)
	}
	for i := 10; i < 10+review.MaxRequests+20; i++ {
		if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,'review',?, 'done','user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, reqID(i), cid, req.HeadOID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	newer, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line}})
	if err != nil {
		t.Fatal(err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM agent_requests`); n != review.MaxRequests {
		t.Errorf("%d rows, want %d", n, review.MaxRequests)
	}
	if f.countRows(t, `SELECT count(*) FROM agent_requests WHERE id = ?`, reqID(5)) != 1 {
		t.Error("an open request was swept")
	}
	if f.countRows(t, `SELECT count(*) FROM agent_requests WHERE id = ?`, newer.ID) != 1 {
		t.Error("the newest request was swept")
	}
	if f.countRows(t, `SELECT count(*) FROM agent_requests WHERE state IN ('queued','taken')`) != 2 {
		t.Error("the open ones were not both kept")
	}
}

func TestRequestAttackWritersAndOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	for _, by := range []actor.Actor{pubUser, actor.UserWeb, pubAgent} {
		if by == pubAgent {
			continue
		}
		if _, err := f.review.Take(ctx, by, req.ID); err == nil {
			t.Errorf("%s took a request", by)
		}
		if _, err := f.review.Finish(ctx, by, FinishInput{Request: req.ID, Result: "done"}); err == nil {
			t.Errorf("%s finished a request", by)
		}
	}
	for _, by := range []actor.Actor{pubMCP, pubAgent, actor.UserWeb, actor.AgentMCP("x")} {
		if _, err := f.review.Cancel(ctx, by, req.ID); err == nil {
			t.Errorf("%s canceled", by)
		}
	}
	// Finishing before taking is not the agent's; so is a bad id.
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); !errors.Is(err, review.ErrRequestNotYours) {
		t.Errorf("finish of a queued request: %v", err)
	}
	for _, id := range []string{"", "x", "req_", req.ID + "0", strings.ToLower(req.ID[:4]) + "zzz", "thr_" + req.ID[4:], reqID(999)} {
		if _, err := f.review.Take(ctx, pubMCP, id); err == nil {
			t.Errorf("take %q", id)
		}
		if _, err := f.review.Cancel(ctx, pubUser, id); err == nil {
			t.Errorf("cancel %q", id)
		}
		if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: id, Result: "done"}); err == nil {
			t.Errorf("finish %q", id)
		}
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	// Taking again is refused, by the same writer too (two sessions of one client are one
	// writer); so is another.
	if _, err := f.review.Take(ctx, pubMCP, req.ID); !errors.Is(err, review.ErrRequestTaken) {
		t.Errorf("take again: %v", err)
	}
	if _, err := f.review.Take(ctx, actor.AgentMCP("other"), req.ID); !errors.Is(err, review.ErrRequestTaken) {
		t.Errorf("take by another: %v", err)
	}
	// Result limits.
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Note: strings.Repeat("a", review.MaxRequestResultBytes+1)}); !errors.Is(err, review.ErrRequestResult) {
		t.Errorf("a result of 4 KiB + 1: %v", err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Note: "\xff"}); !errors.Is(err, review.ErrRequestResult) {
		t.Errorf("a result not UTF-8: %v", err)
	}
	for _, r := range []string{"", "DONE", "ok", "done ", "canceled", "taken"} {
		if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: r}); err == nil {
			t.Errorf("result %q", r)
		}
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Commit: "abc"}); err == nil {
		t.Error("a commit on a reply was taken")
	}
	if st := f.countRows(t, `SELECT count(*) FROM agent_requests WHERE state='taken'`); st != 1 {
		t.Fatalf("the refused finishes changed the state (%d taken)", st)
	}
	done, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done", Note: strings.Repeat("a", review.MaxRequestResultBytes)})
	if err != nil || len(done.ResultNote) != review.MaxRequestResultBytes {
		t.Fatalf("a result of exactly 4 KiB: %v", err)
	}
	// An ended request cannot be canceled, taken or finished again.
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); !errors.Is(err, review.ErrRequestNotOpen) {
		t.Errorf("cancel of a done request: %v", err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err == nil {
		t.Error("take of a done request")
	}
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err == nil {
		t.Error("cancel twice")
	}
}

// Two to eight agents take one request at once: one wins and the rest are told.
func TestRequestAttackManyTakes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, _ := f.askReply(t)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.review.Take(ctx, actor.AgentMCP(fmt.Sprintf("a%d", i)), req.ID)
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, review.ErrRequestTaken):
			t.Errorf("a loser got %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d agents took one request", won)
	}
}

// The user cancels while the agent finishes: either way the request ends once, and the
// agent is told what happened.
func TestRequestAttackCancelRacesFinish(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		f := publishedReviewed(t, false)
		req, _ := f.askReply(t)
		if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
			t.Fatal(err)
		}
		var cerr, ferr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, cerr = f.review.Cancel(ctx, pubUser, req.ID) }()
		go func() {
			defer wg.Done()
			_, ferr = f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"})
		}()
		wg.Wait()
		var state string
		if err := f.sqlDB(t).QueryRow(`SELECT state FROM agent_requests WHERE id = ?`, req.ID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		switch state {
		case "canceled":
			if cerr != nil || !errors.Is(ferr, review.ErrRequestCanceled) {
				t.Errorf("canceled: cancel %v, finish %v", cerr, ferr)
			}
		case "done":
			if ferr != nil || !errors.Is(cerr, review.ErrRequestNotOpen) {
				t.Errorf("done: cancel %v, finish %v", cerr, ferr)
			}
		default:
			t.Errorf("state %s", state)
		}
	}
}

// What the agent is shown comes through termsafe, and nothing of a thread the user did not
// hand over comes with the request.
func TestRequestAttackControlCharsAndLeaks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	evil := "\x1b[31mred\x1b]0;title\x07 ‮gnp.exe \x00 tail"
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}, Note: evil})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "failed", Note: evil}); err != nil {
		t.Fatal(err)
	}
	rs, err := f.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("requests: %+v %v", rs, err)
	}
	for _, s := range []string{rs.Requests[0].Note.String(), rs.Requests[0].ResultNote.String(), string(rs.Requests[0].TakenBy)} {
		if strings.ContainsAny(s, "\x1b\x07\x00‮") {
			t.Errorf("a control character reached the output: %q", s)
		}
	}
	got, err := f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil || strings.ContainsAny(got.Request.Note.String()+got.Request.ResultNote.String(), "\x1b\x07\x00‮") {
		t.Errorf("take's answer: %+v %v", got.Request, err)
	}
}

// A request row naming a thread that was never handed over does not show its comments.
func TestRequestAttackForgedRowLeaksNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t) // not handed: no request made
	db := f.sqlDB(t)
	var cid string
	if err := db.QueryRow(`SELECT id FROM changes`).Scan(&cid); err != nil {
		t.Fatal(err)
	}
	ins := func(id, threads, by string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO agent_requests (id, change_id, kind, threads, head_oid, state, created_by, created_at, updated_at)
VALUES (?,?,'reply',?, 'x','queued',?,'2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, id, cid, threads, by); err != nil {
			t.Fatal(err)
		}
	}
	ins(reqID(1), `["`+line.ID+`"]`, "user:tui")
	ins(reqID(2), `{not json`, "user:tui")
	ins(reqID(3), `[1, null, {"a":1}, "../../x", "`+line.ID+`"]`, "user:tui")
	big := make([]string, 120)
	for i := range big {
		big[i] = `"` + line.ID + `"`
	}
	ins(reqID(4), "["+strings.Join(big, ",")+"]", "user:tui")
	for i := 1; i <= 4; i++ {
		if _, err := f.review.Take(ctx, pubMCP, reqID(i)); err != nil {
			t.Fatalf("take %d: %v", i, err)
		}
		got, err := f.query.RequestTaken(ctx, pubMCP, reqID(i))
		if err != nil {
			t.Fatalf("taken %d: %v", i, err)
		}
		if len(got.Threads) != 0 {
			t.Errorf("row %d: a thread not handed over was shown to the agent: %+v", i, got.Threads)
		}
		if len(got.Request.Threads) > review.MaxRequestThreads {
			t.Errorf("row %d: %d threads shown", i, len(got.Request.Threads))
		}
	}
	// A draft on a thread not handed is not possible through a request either.
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line.ID, "x", "", reqID(1)); err == nil {
		t.Error("a draft on a thread not handed, through a forged request")
	}
	// The list does not break on the broken row.
	if rs, err := f.query.Requests(ctx, pubMCP, ""); err != nil || len(rs.Requests) != 4 {
		t.Errorf("requests: %d %v", len(rs.Requests), err)
	}
}

// A draft is tied only to a request of its own change, taken by the writer, still open.
func TestRequestAttackDraftLinks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, line := f.askReply(t)
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "未受領", "", req.ID); err == nil {
		t.Error("a draft tied to a queued request")
	}
	for _, bad := range []string{"x", "", reqID(404), "thr_" + req.ID[4:]} {
		if bad == "" {
			continue
		}
		if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "x", "", bad); err == nil {
			t.Errorf("a draft tied to %q", bad)
		}
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubUser, line, "x", "", req.ID); err == nil {
		t.Error("the user tied a draft to a request")
	}
	// A request of another change: the same writer took it, the thread is not its.
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "other")
	c2, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "別の変更"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.sqlDB(t).Exec(`INSERT INTO agent_requests (id, change_id, kind, head_oid, state, taken_by, created_by, created_at, updated_at)
VALUES (?, ?, 'reply','x','taken',?, 'user:tui','2031-05-05T12:00:00Z','2031-05-05T12:00:00Z')`, reqID(9), string(c2.ID), string(pubMCP)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "x", "", reqID(9)); err == nil {
		t.Error("a draft tied to a request of another change")
	}
	// A canceled one, and a finished one, take no draft; and no row is left tied.
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "取り消し後", "", req.ID); err == nil {
		t.Error("a draft after cancel")
	}
	if n := f.countRows(t, `SELECT count(*) FROM gh_replies WHERE request_id = ?`, req.ID); n != 0 {
		t.Errorf("%d drafts tied to a canceled request", n)
	}
	if n := f.countRows(t, `SELECT count(*) FROM gh_replies WHERE body = '取り消し後'`); n != 0 {
		t.Errorf("the refused draft was written (%d)", n)
	}
	// Another writer took a new one.
	req2, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line}})
	if err != nil {
		t.Fatal(err)
	}
	other := actor.AgentMCP("other")
	if _, err := f.review.Take(ctx, other, req2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "横取り", "", req2.ID); err == nil {
		t.Error("another writer's draft tied")
	}
	if _, err := f.review.DraftReplyFor(ctx, other, line, "ok", "", req2.ID); err != nil {
		t.Fatalf("the taker's draft: %v", err)
	}
	if _, err := f.review.Finish(ctx, other, FinishInput{Request: req2.ID, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReplyFor(ctx, other, line, "ok2", "", req2.ID); err == nil {
		t.Error("a draft tied to a finished request")
	}
}

// Stale: taken and 30 minutes without a move; a draft tied to it is a move.
func TestRequestAttackStaleBoundary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	req, line := f.askReply(t)
	stale := func() bool {
		rs, err := f.query.Requests(ctx, pubMCP, "")
		if err != nil || len(rs.Requests) != 1 {
			t.Fatalf("%+v %v", rs, err)
		}
		return rs.Requests[0].Stale
	}
	advance := func(d time.Duration) {
		f.clock.mu.Lock()
		f.clock.now = f.clock.now.Add(d)
		f.clock.mu.Unlock()
	}
	advance(24 * time.Hour)
	if stale() {
		t.Error("a queued request is shown as stale")
	}
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	advance(review.RequestStaleAfter - 2*time.Second)
	if stale() {
		t.Error("stale before 30 minutes")
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, line, "動いた", "", req.ID); err != nil {
		t.Fatal(err)
	}
	advance(review.RequestStaleAfter - 2*time.Second)
	if stale() {
		t.Error("a draft did not count as a move")
	}
	advance(5 * time.Second)
	if !stale() {
		t.Error("not stale after 30 minutes")
	}
	if _, err := f.review.Finish(ctx, pubMCP, FinishInput{Request: req.ID, Result: "done"}); err != nil {
		t.Fatal(err)
	}
	if stale() {
		t.Error("a done request is stale")
	}
}

// wait_for_request: the range, a canceled one is not waited for, and ctx stops it.
func TestRequestAttackWait(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	for _, d := range []time.Duration{0, -time.Second, MinWait - time.Millisecond, MaxRequestWait + time.Second} {
		if _, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, d); err == nil {
			t.Errorf("a wait of %v", d)
		}
	}
	req, _ := f.askReply(t)
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, MinWait)
	if err != nil || w.Status != "timeout" || len(w.Requests) != 0 {
		t.Errorf("a canceled request was returned: %+v %v", w, err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.query.WaitRequests(cctx, pubMCP, RequestFilter{}, MaxRequestWait); err == nil {
		t.Error("a wait did not stop with its context")
	}
}

// A review request on another person's pull request: only the review kind, and the body of
// the proposal is tied only by the taker.
func TestRequestAttackReviewOnTheirs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id := bigTheirs(t, 3)
	if _, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "reply", Threads: []string{"x"}}); err == nil {
		t.Error("a reply on another person's pull request")
	}
	req, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "review", Note: "見て"})
	if err != nil {
		t.Fatalf("review request: %v", err)
	}
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: "全体として良い", Request: req.ID}); err == nil {
		t.Error("a proposal tied to a request nobody took")
	}
	if _, err := w.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	other := actor.AgentMCP("other")
	if _, err := w.review.ProposeReview(ctx, other, "", id, ProposeReviewInput{Body: "横取り", Request: req.ID}); err == nil {
		t.Error("another writer tied a proposal")
	}
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Event: "COMMENT", Request: req.ID}); err != nil {
		t.Errorf("the taker's proposal: %v", err)
	}
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: "全体として良い", Request: "garbage"}); err == nil {
		t.Error("a request id of garbage")
	}
	if _, err := w.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: "取り消し後", Request: req.ID}); err == nil {
		t.Error("a proposal tied to a canceled request")
	}
	// A review request needs no threads and is kept in the conversation.
	if _, err := w.review.Request(ctx, pubUser, RequestInput{Change: id, Kind: "review", Threads: []string{"t_x"}}); err == nil {
		t.Error("a review with threads")
	}
}
