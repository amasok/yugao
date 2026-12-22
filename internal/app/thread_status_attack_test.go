package app

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads' states (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 3 章), attacked on
// the fakes and the real store: what an agent learns of a comment it was not handed, a
// bad --state, the marks of a store written from the sandbox, and the marks of a thread
// that goes away.

func statusOfThread(t *testing.T, f *sendFix, by actor.Actor, id string) readmodel.Thread {
	t.Helper()
	for _, th := range f.agentThreads(t, by, ThreadFilter{State: "all"}) {
		if th.ID == id {
			return th
		}
	}
	t.Fatalf("%s does not list %s", by, id)
	return readmodel.Thread{}
}

// A GitHub comment that came in after the hand-off is hidden from the agent until the next
// hand-off: it must not show in the agent's status (no new, no change of the turn), in its
// role, or in the counts of the change's summary; the user sees it.
func TestAttackStatusHiddenCommentDoesNotLeak(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	line := f.lineThread(t)
	// The user has looked at everything so far: nothing is new before the comment.
	if _, err := f.db(t).Exec(`UPDATE comments SET seen = 1`); err != nil {
		t.Fatal(err)
	}
	beforeAgent := statusOfThread(t, f, pubAgent, line.ID)
	if slices.Contains(beforeAgent.Status, "new") {
		t.Fatalf("new before the comment: %v", beforeAgent.Status)
	}
	beforeUser := statusOfThread(t, f, pubUser, line.ID)
	sumBefore, err := f.query.Summary(ctx, pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}

	f.clock.Now()
	f.comment("rev", "追加の指摘です")
	f.syncPR(t)

	afterUser := statusOfThread(t, f, pubUser, line.ID)
	if !slices.Contains(afterUser.Status, string(review.StatusNew)) {
		t.Fatalf("the user does not see the new reply: %v (before %v)", afterUser.Status, beforeUser.Status)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		got := statusOfThread(t, f, by, line.ID)
		if !slices.Equal(got.Status, beforeAgent.Status) || got.Role != beforeAgent.Role || got.Touched != beforeAgent.Touched {
			t.Errorf("%s: a comment not handed over changed the status: %v/%s -> %v/%s", by,
				beforeAgent.Status, beforeAgent.Role, got.Status, got.Role)
		}
		for _, c := range got.Comments {
			if strings.Contains(string(c.Body), "追加の指摘") {
				t.Errorf("%s reads the hidden comment", by)
			}
		}
	}
	sumAfter, err := f.query.Summary(ctx, pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if sumAfter.ThreadStates != sumBefore.ThreadStates {
		t.Errorf("thread_counts for the agent changed by a hidden comment: %+v -> %+v", sumBefore.ThreadStates, sumAfter.ThreadStates)
	}
}

// Before the hand-off a GitHub thread does not exist for the agent: no status of it in the
// list, the summary or the filter, whatever the user's marks are.
func TestAttackStatusUnhandedThreadsAreNotCounted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, true)
	f.addStranger(t)
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		for _, st := range []string{"all", "new,unreplied,waiting,fixed,resolved,others"} {
			if ths := f.agentThreads(t, by, ThreadFilter{State: st, Origin: "github"}); len(ths) != 0 {
				t.Errorf("%s --state %s lists %d threads before the hand-off", by, st, len(ths))
			}
		}
		sum, err := f.query.Summary(ctx, by, f.change)
		if err != nil {
			t.Fatal(err)
		}
		if sum.ThreadStates != (readmodel.ThreadStateCounts{}) {
			t.Errorf("%s: thread_counts %+v before the hand-off", by, sum.ThreadStates)
		}
	}
	// The user does see them.
	sum, err := f.query.Summary(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if sum.ThreadStates == (readmodel.ThreadStateCounts{}) {
		t.Errorf("the user's thread_counts are empty: %+v", sum.ThreadStates)
	}
}

// A user's draft is no word for the agent: it does not turn a thread the agent answered
// to "waiting" in the agent's reading, and the status is the same for the CLI's and the
// MCP's agent. Once handed off it is.
func TestAttackStatusLocalDraftIsNoWord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	th, err := f.review.AddComment(ctx, pubAgent, CommentInput{Change: f.change, Body: "ここを見てください"})
	if err != nil {
		t.Fatal(err)
	}
	status := func(by actor.Actor) []string {
		t.Helper()
		ths, err := f.query.Threads(ctx, by, f.change, ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range ths {
			if x.ID == string(th.ID) {
				return x.Status
			}
		}
		t.Fatalf("%s: no thread", by)
		return nil
	}
	// A local thread of one's own change has no turn of its own (no "unreplied",
	// openspec/changes/archive/2026-12-22-review-layout design-local.md 6.1): the agent spoke last, so it is open.
	if got := status(pubUser); slices.Contains(got, "unreplied") || slices.Contains(got, "waiting") {
		t.Fatalf("the agent spoke last: %v", got)
	}
	if _, err := f.review.Reply(ctx, pubUser, string(th.ID), "直してください"); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubUser, pubAgent, pubMCP} {
		if got := status(by); slices.Contains(got, "unreplied") || slices.Contains(got, "waiting") {
			t.Errorf("%s: a draft counted as a word: %v", by, got)
		}
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubUser, pubAgent, pubMCP} {
		if got := status(by); !slices.Contains(got, "waiting") || slices.Contains(got, "unreplied") {
			t.Errorf("%s: after the hand-off: %v", by, got)
		}
	}
}

// --state: a bad value, a long one, an empty element and a repeat. A list over 128 bytes
// is refused; a repeat and spaces around an element are not; nothing echoes the value raw.
func TestAttackStateList(t *testing.T) {
	t.Parallel()
	f := handedOff(t, true)
	ctx := context.Background()
	all := len(f.agentThreads(t, pubUser, ThreadFilter{State: "all"}))
	if all < 2 {
		t.Fatalf("only %d threads", all)
	}
	rep := func(n int, last string) string { return strings.Repeat("new,", n) + last }
	bad := []string{
		"bogus", "new,bogus", "new,", ",new", ",", ",,", "new,,waiting", "NEW", "New", "new waiting", "new;waiting",
		"new\x00", "\x1b[31mnew", "new,\x1b[2J", "open,new", "all,new", "new,all", "addressed,new", "resolved,open",
		"new‮,waiting", "newnew", "new, ,waiting", strings.Repeat("x", 5000), strings.Repeat("new,", 40) + "new",
		rep(30, "unreplied"), // 129 bytes
	}
	for _, s := range bad {
		for _, by := range []actor.Actor{pubUser, pubAgent, pubMCP} {
			_, err := f.query.Threads(ctx, by, f.change, ThreadFilter{State: s})
			if err == nil {
				t.Errorf("%s: --state %q was accepted", by, s)
				continue
			}
			if msg := err.Error(); strings.ContainsAny(msg, "\x1b\x00‮") || len(msg) > 400 {
				t.Errorf("%s: the error for %q is not safe or short: %q", by, s, msg)
			}
		}
	}
	good := []string{
		"new", "others", "new,new", " new , waiting ", "new,unreplied,waiting,fixed,resolved,others",
		rep(30, "resolved"), // exactly 128 bytes
		"resolved,new", "new\n",
	}
	for _, s := range good {
		if _, err := f.query.Threads(ctx, pubUser, f.change, ThreadFilter{State: s}); err != nil {
			t.Errorf("--state %q: %v", s, err)
		}
	}
	// A repeat changes nothing, and the order does not.
	ids := func(s string) []string {
		var out []string
		for _, th := range f.agentThreads(t, pubUser, ThreadFilter{State: s}) {
			out = append(out, th.ID)
		}
		return out
	}
	if a, b, c := ids("unreplied,others"), ids("others,unreplied,others"), ids(" others , unreplied"); !slices.Equal(a, b) || !slices.Equal(a, c) {
		t.Errorf("the same states, different threads: %v %v %v", a, b, c)
	}
	// Every state of the six, alone, lists exactly the threads that have it, and the six
	// together every thread that has any (a thread with none is in no list).
	listed := map[string]bool{}
	for _, m := range review.StatusMarks {
		got := f.agentThreads(t, pubUser, ThreadFilter{State: string(m)})
		for _, th := range got {
			if !slices.Contains(th.Status, string(m)) {
				t.Errorf("--state %s lists %s with status %v", m, th.ID, th.Status)
			}
			listed[th.ID] = true
		}
		for _, th := range f.agentThreads(t, pubUser, ThreadFilter{State: "all"}) {
			if slices.Contains(th.Status, string(m)) && !slices.ContainsFunc(got, func(x readmodel.Thread) bool { return x.ID == th.ID }) {
				// "resolved" alone keeps its old meaning: the thread's own state.
				t.Errorf("--state %s misses %s (status %v)", m, th.ID, th.Status)
			}
		}
	}
	every := f.agentThreads(t, pubUser, ThreadFilter{State: strings.Join(statusNames(), ",")})
	if len(every) != len(listed) {
		t.Errorf("the six together list %d threads, the six alone %d", len(every), len(listed))
	}
	// With the filter on the agent's need: both must hold.
	yes := true
	for _, th := range f.agentThreads(t, pubUser, ThreadFilter{State: "new,unreplied,waiting,fixed,resolved,others", NeedsAgent: &yes}) {
		if !th.NeedsAgent {
			t.Errorf("needs-agent was ignored for %s", th.ID)
		}
	}
}

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func statusNames() []string {
	var out []string
	for _, m := range review.StatusMarks {
		out = append(out, string(m))
	}
	return out
}

// A comment is new when it was copied after the user opened the thread, whatever GitHub's
// own time says (copied here by the sync's clock).
func TestAttackStatusNewByImportTime(t *testing.T) {
	t.Parallel()
	f := handedOff(t, true)
	line := f.lineThread(t)
	db := f.db(t)
	// The user opened the thread now; every comment so far was copied before.
	opened := f.clock.Now().UTC()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO thread_marks (thread_id, seen_at) VALUES (?, ?)
  ON CONFLICT (thread_id) DO UPDATE SET seen_at = excluded.seen_at`, line.ID, opened.Format("2006-01-02T15:04:05.000000000Z"))
	exec(`UPDATE comments SET seen = 0`) // the old flag says unseen; imported_at decides
	exec(`UPDATE comments SET imported_at = ?`, opened.Add(-time.Hour).Format("2006-01-02T15:04:05.000000000Z"))
	if got := statusOfThread(t, f, pubUser, line.ID); slices.Contains(got.Status, "new") {
		t.Fatalf("comments copied before the user looked are new: %v", got.Status)
	}
	// A comment written on GitHub before the user opened it, copied after: new.
	f.hub.edit(1, func(p *hubPR) {
		th := p.threads[0]
		th.comments = append(th.comments, hubComment{id: "PRRC_late", url: "https://github.com/octo/hello/pull/1#discussion_r8",
			body: "遅れて取り込まれた", login: "rev", userID: "U_rev", association: "MEMBER", at: opened.Add(-48 * time.Hour)})
	})
	f.syncPR(t)
	if got := statusOfThread(t, f, pubUser, line.ID); !slices.Contains(got.Status, "new") {
		t.Errorf("a comment copied after the look, written before it, is not new: %v", got.Status)
	}
	var imported string
	if err := db.QueryRow(`SELECT coalesce(imported_at, '') FROM comments WHERE gh_node_id = 'PRRC_late'`).Scan(&imported); err != nil || imported == "" {
		t.Errorf("imported_at of the new comment = %q, %v", imported, err)
	}
	var old int
	if err := db.QueryRow(`SELECT count(*) FROM comments WHERE gh_node_id <> 'PRRC_late' AND imported_at <> ?`,
		opened.Add(-time.Hour).Format("2006-01-02T15:04:05.000000000Z")).Scan(&old); err != nil || old != 0 {
		t.Errorf("%d unchanged comments had imported_at rewritten by a sync (%v)", old, err)
	}
}

// What the sandbox may write into thread_marks does not break the lists or the summary:
// a bad oid, a bad time, a type that is not the column's, a row for no thread. A touched
// commit on a resolved thread shows no fix.
func TestAttackStatusCorruptMarks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := handedOff(t, true)
	line := f.lineThread(t)
	db := f.db(t)
	cases := []struct {
		name  string
		stmts []string
		fixed bool
	}{
		{"touched_oid not hex", []string{`UPDATE thread_marks SET touched_oid = 'not-an-oid'`}, false},
		{"touched_oid with a control character", []string{`UPDATE thread_marks SET touched_oid = char(27) || '[2J' || '0123456789abcdef0123456789abcdef0123'`}, false},
		{"touched_oid a blob", []string{`UPDATE thread_marks SET touched_oid = randomblob(4000)`}, false},
		{"touched_oid long", []string{`UPDATE thread_marks SET touched_oid = printf('%.*c', 5000, 'a')`}, false},
		{"touched_oid upper case", []string{`UPDATE thread_marks SET touched_oid = upper(printf('%.*c', 40, 'a'))`}, false},
		{"touched_seen text", []string{`UPDATE thread_marks SET touched_seen = 'yes'`}, true},
		{"touched_seen huge", []string{`UPDATE thread_marks SET touched_seen = 9223372036854775807`}, true},
		{"seen_at text", []string{`UPDATE thread_marks SET seen_at = 'tomorrow'`}, true},
		{"seen_at blob", []string{`UPDATE thread_marks SET seen_at = randomblob(100)`}, true},
		{"seen_at number", []string{`UPDATE thread_marks SET seen_at = 12345`}, true},
		{"seen_at huge", []string{`UPDATE thread_marks SET seen_at = printf('%.*c', 100000, '9')`}, true},
		{"checked_oid garbage", []string{`UPDATE thread_marks SET checked_oid = 'zz'`}, true},
		{"thread_id of no thread", []string{`INSERT INTO thread_marks (thread_id, seen_at) VALUES ('th_not_there', 'x')`,
			`INSERT INTO thread_marks (thread_id, touched_oid) VALUES (x'00ff', '` + strings.Repeat("a", 40) + `')`}, true},
		{"thread_id null", []string{`INSERT INTO thread_marks (thread_id, seen_at) VALUES (NULL, 'x')`}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := f
			db := db
			_ = f
			stmts := append([]string{
				`DELETE FROM thread_marks`,
				`INSERT INTO thread_marks (thread_id, touched_oid, touched_seen, seen_at) VALUES ('` + line.ID + `', '` + strings.Repeat("c", 40) + `', 0, '2031-05-05T12:00:00.000000000Z')`,
			}, tc.stmts...)
			for _, s := range stmts {
				if _, err := db.Exec(s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			for _, by := range []actor.Actor{pubUser, pubAgent} {
				ths, err := f.query.Threads(ctx, by, f.change, ThreadFilter{State: "all"})
				if err != nil {
					t.Fatalf("%s: Threads: %v", by, err)
				}
				for _, th := range ths {
					if th.Touched != "" && !review.ValidOID(th.Touched) {
						t.Errorf("%s: touched_oid %q is not an oid", by, th.Touched)
					}
					for _, s := range th.Status {
						if !review.ValidStatusMark(s) {
							t.Errorf("%s: status %q", by, s)
						}
					}
				}
				if _, err := f.query.Summary(ctx, by, f.change); err != nil {
					t.Fatalf("%s: Summary: %v", by, err)
				}
				if _, err := f.query.Board(ctx, by); err != nil {
					t.Fatalf("%s: Board: %v", by, err)
				}
			}
		})
	}
	// A fix on a resolved thread is not shown.
	for _, s := range []string{
		`DELETE FROM thread_marks`,
		`INSERT INTO thread_marks (thread_id, touched_oid, touched_seen) VALUES ('` + line.ID + `', '` + strings.Repeat("c", 40) + `', 0)`,
		`UPDATE threads SET state = 'resolved' WHERE id = '` + line.ID + `'`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	got := statusOfThread(t, f, pubUser, line.ID)
	if slices.Contains(got.Status, "fixed") || got.Touched != "" {
		t.Errorf("a resolved thread shows a fix: %v %q", got.Status, got.Touched)
	}
}

// The last draft of a thread that has marks is deleted with the thread: the marks go with
// it (the foreign key would refuse the delete otherwise), and nothing else's.
func TestAttackStatusDeletingADraftOnlyThreadDeletesItsMarks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	th, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書きだけ"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.review.AddComment(ctx, pubAgent, CommentInput{Change: f.change, Body: "もう一つ"})
	if err != nil {
		t.Fatal(err)
	}
	db := openRaw(t, f.st.Path())
	for _, id := range []string{string(th.ID), string(other.ID)} {
		if _, err := db.Exec(`INSERT INTO thread_marks (thread_id, seen_at, touched_oid, checked_oid) VALUES (?, ?, ?, ?)`,
			id, "2031-05-05T12:00:00.000000000Z", strings.Repeat("a", 40), strings.Repeat("b", 40)); err != nil {
			t.Fatal(err)
		}
	}
	c, err := f.query.Thread(ctx, pubUser, string(th.ID))
	if err != nil || len(c.Comments) != 1 {
		t.Fatalf("thread: %+v, %v", c, err)
	}
	deleted, err := f.review.DeleteDraft(ctx, pubUser, c.Comments[0].ID)
	if err != nil || !deleted {
		t.Fatalf("DeleteDraft = %v, %v", deleted, err)
	}
	count := func(id string) int {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM thread_marks WHERE thread_id = ?`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(string(th.ID)) != 0 {
		t.Error("the marks of the deleted thread are left")
	}
	if count(string(other.ID)) != 1 {
		t.Error("the marks of another thread were deleted")
	}
	var fk int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&fk); err != nil || fk != 0 {
		t.Errorf("foreign_key_check = %d, %v", fk, err)
	}
}
