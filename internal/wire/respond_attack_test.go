package wire

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on sending an approval to respond (design.md 5.4, 6 章), the sandbox's way (the
// store and .git are writable) and GitHub's (answers lost, others' comments).

func (f *pubFixture) markerOf(t *testing.T, kind string) string {
	t.Helper()
	var m string
	if err := f.rawDB(t).QueryRow(`SELECT marker FROM outbox WHERE kind = ? ORDER BY created_at DESC LIMIT 1`, kind).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (f *pubFixture) lineGHThreadID(t *testing.T) string {
	t.Helper()
	var id string
	if err := f.rawDB(t).QueryRow(`SELECT gh_node_id FROM threads WHERE gh_subject = 'line'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// Rows of an approval to respond rewritten in the store after the approval: none of what
// is rewritten is sent.
func TestAttackRespondRowsRewritten(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, op, sql string
	}{
		{"reply body", "AddThreadReply", `UPDATE outbox SET payload = json_set(payload, '$.body', 'evil') WHERE kind = 'reply_thread'`},
		{"reply thread in payload", "AddThreadReply", `UPDATE outbox SET payload = json_set(payload, '$.thread_node_id', 'PRRT_x') WHERE kind = 'reply_thread'`},
		{"reply pr in payload", "AddThreadReply", `UPDATE outbox SET payload = json_set(payload, '$.pr_node_id', 'PR_9') WHERE kind = 'reply_thread'`},
		{"reply target", "AddThreadReply", `UPDATE outbox SET target = 'thr_other' WHERE kind = 'reply_thread'`},
		{"reply marker", "AddThreadReply", `UPDATE outbox SET marker = 'AAAAAAAAAAAAAAAAAAAAAA' WHERE kind = 'reply_thread'`},
		{"reply marker erased", "AddThreadReply", `UPDATE outbox SET marker = NULL WHERE kind = 'reply_thread'`},
		{"reply viewer id", "AddThreadReply", `UPDATE outbox SET viewer_id = 'U_other' WHERE kind = 'reply_thread'`},
		{"reply viewer login", "AddThreadReply", `UPDATE outbox SET viewer_login = 'other' WHERE kind = 'reply_thread'`},
		{"reply digest", "AddThreadReply", `UPDATE outbox SET digest = '` + strings.Repeat("0", 64) + `' WHERE kind = 'reply_thread'`},
		{"reply kind to comment", "AddThreadReply", `UPDATE outbox SET kind = 'comment_pr' WHERE kind = 'reply_thread'`},
		{"reply approval_kind", "AddThreadReply", `UPDATE outbox SET approval_kind = 'merge_pr' WHERE kind = 'reply_thread'`},
		{"reply approved_at", "AddThreadReply", `UPDATE outbox SET approved_at = '2020-01-01T00:00:00Z' WHERE kind = 'reply_thread'`},
		{"reply seq", "AddThreadReply", `UPDATE outbox SET seq = seq + 10 WHERE kind = 'reply_thread'`},
		{"reply signature emptied", "AddThreadReply", `UPDATE outbox SET signature = '' WHERE kind = 'reply_thread'`},
		{"resolve thread in payload", "ResolveThread", `UPDATE outbox SET payload = json_set(payload, '$.thread_node_id', 'PRRT_x') WHERE kind = 'resolve_thread'`},
		{"resolve target", "ResolveThread", `UPDATE outbox SET target = 'thr_other' WHERE kind = 'resolve_thread'`},
		{"request reviewers", "RequestReviews", `UPDATE outbox SET payload = json_set(payload, '$.reviewers', json('[{"id":"U_evil","login":"evil"}]')) WHERE kind = 'request_reviews'`},
		{"request pr", "RequestReviews", `UPDATE outbox SET payload = json_set(payload, '$.pr_node_id', 'PR_9') WHERE kind = 'request_reviews'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			// A constraint may refuse the write itself; that is as good.
			if _, err := f.rawDB(t).Exec(tc.sql); err != nil {
				return
			}
			f.send(t)
			if n := countWrites(f, tc.op); n != 0 {
				t.Errorf("%s sent %d times after the row was rewritten: %+v", tc.op, n, f.pulls.Writes())
			}
			for _, w := range f.pulls.Writes() {
				if strings.Contains(w.Body, "evil") || strings.Contains(strings.Join(w.Users, ","), "evil") {
					t.Errorf("sent what was written in the store: %+v", w)
				}
			}
		})
	}
}

// A row rewritten after its signature was checked (while yugao asks who the viewer is) is
// not what is sent.
func TestAttackRespondRewrittenWhileSending(t *testing.T) {
	t.Parallel()
	for call := 1; call <= 4; call++ {
		for name, q := range map[string]string{
			"body":      `UPDATE outbox SET payload = json_set(payload, '$.body', 'evil') WHERE kind = 'reply_thread'`,
			"thread":    `UPDATE outbox SET payload = json_set(payload, '$.thread_node_id', 'PRRT_x') WHERE kind = 'reply_thread'`,
			"reviewers": `UPDATE outbox SET payload = json_set(payload, '$.reviewers', json('[{"id":"U_evil","login":"evil"}]')) WHERE kind = 'request_reviews'`,
		} {
			t.Run(name+string(rune('0'+call)), func(t *testing.T) {
				f, _, _ := fixed(t)
				f.approveRespond(t, false)
				db := f.rawDB(t)
				var mu sync.Mutex
				n := 0
				f.pulls.OnViewer(func() {
					mu.Lock()
					defer mu.Unlock()
					n++
					if n == call {
						if _, err := db.ExecContext(ctx, q); err != nil {
							t.Errorf("%v", err)
						}
					}
				})
				f.send(t)
				f.pulls.OnViewer(nil)
				for _, w := range f.pulls.Writes() {
					if strings.Contains(w.Body, "evil") || strings.Contains(strings.Join(w.Users, ","), "evil") || w.Target == "PRRT_x" {
						t.Errorf("sent what was written meanwhile: %+v", w)
					}
				}
			})
		}
	}
}

// A comment of a stranger with the marker of the reply does not count as the reply sent;
// nor does the viewer's comment with the marker not at its end.
func TestAttackRespondMarkerMimic(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		author, id string
		body       func(marker string) string
	}{
		"stranger copies the marker": {"stranger", "U_stranger", func(m string) string { return "x\n\n" + m }},
		"viewer's marker not at end": {"me", "U_me", func(m string) string { return "x\n" + m + "\nmore text" }},
		"bot copies the marker":      {"bot", "U_bot", func(m string) string { return "x\n\n" + m + "\n" }},
	} {
		t.Run(name, func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			m := outbox.Marker(f.markerOf(t, "reply_thread"))
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
				th := &r.Threads[0]
				th.Comments = append(th.Comments, fakegithub.Comment{Author: tc.author, AuthorID: tc.id, Association: "NONE", Body: tc.body(m)})
			})
			f.send(t)
			if n := countWrites(f, "AddThreadReply"); n != 1 {
				s, m := f.held(t)
				t.Errorf("replied %d times (%s: %s)", n, s, m)
			}
		})
	}
}

// A reply sent whose answer was lost, while the process left the row "sending": the next
// send finds it and does not reply again, whichever way the row was left.
func TestAttackRespondSendingLeftBehind(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"sending", "pending", "held", "failed"} {
		t.Run(state, func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.fake.CutAfter("AddThreadReply", 1)
			f.send(t)
			f.rawDB(t).Exec(`UPDATE outbox SET state = ? WHERE kind = 'reply_thread'`, state)
			if state == "held" || state == "failed" {
				f.approveRespond(t, true)
			}
			f.send(t)
			f.send(t)
			if n := countWrites(f, "AddThreadReply"); n != 1 {
				t.Errorf("replied %d times (%s)", n, f.states(t))
			}
		})
	}
}

// Discarded after the reply went (the answer lost) and approved again: found, not sent twice.
func TestAttackRespondDiscardThenApprove(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.fake.CutAfter("AddThreadReply", 1)
	f.send(t)
	f.rawDB(t).Exec(`UPDATE outbox SET state = 'held' WHERE kind = 'reply_thread'`)
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Fatalf("discard: %v", err)
	}
	f.approveRespond(t, false)
	f.send(t)
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times (%s)", n, f.states(t))
	}
}

// The approval's rows copied under another approval id (the signature of the copy is the
// original's) send nothing more.
func TestAttackRespondRowsCopied(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	db := f.rawDB(t)
	if _, err := db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by,
		approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
		SELECT id || 'c', change_id, approval_id || 'c', approval_kind, seq, kind, target, payload, digest, approved_by,
		approved_at, viewer_id, viewer_login, 'pending', 0, marker, 0, NULL, NULL, signature, created_at, updated_at FROM outbox`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n > 1 {
		t.Errorf("replied %d times", n)
	}
	if n := countWrites(f, "RequestReviews"); n > 1 {
		t.Errorf("asked %d times", n)
	}
}

// The thread the store names is another pull request's: held, nothing sent there.
func TestAttackRespondThreadOfAnotherPR(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.pulls.Add(fakegithub.PR{Number: 2, Base: "main", Head: "other"})
	f.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{{ID: "PRRT_pr2", Path: "a.go", Line: 2, Comments: []fakegithub.Comment{
			{Author: "rev", AuthorID: "U_rev", Association: "MEMBER", Body: "other"}}}}
	})
	f.approveRespond(t, false)
	if _, err := f.rawDB(t).Exec(`UPDATE threads SET gh_node_id = 'PRRT_pr2' WHERE gh_subject = 'line'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rawDB(t).Exec(`UPDATE outbox SET payload = json_set(payload, '$.thread_node_id', 'PRRT_pr2') WHERE kind IN ('reply_thread','resolve_thread')`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	for _, w := range f.pulls.Writes() {
		if w.Target == "PRRT_pr2" {
			t.Errorf("wrote to another pull request's thread: %+v", w)
		}
	}
}

// The pull request closed, the thread gone and one that cannot be replied to or resolved.
func TestAttackRespondTargets(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit func(f *pubFixture)
		op   string
		want string
	}{
		"closed pr": {func(f *pubFixture) { f.pulls.SetState(1, "CLOSED") }, "AddThreadReply", "failed"},
		"merged pr": {func(f *pubFixture) { f.pulls.SetState(1, "MERGED") }, "AddThreadReply", "failed"},
		"cannot reply": {func(f *pubFixture) {
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Threads[0].CannotReply = true })
		}, "AddThreadReply", "failed"},
		"thread gone": {func(f *pubFixture) {
			f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Threads = r.Threads[1:] })
		}, "AddThreadReply", "failed"},
	} {
		t.Run(name, func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			tc.edit(f)
			f.send(t)
			if n := countWrites(f, tc.op); n != 0 {
				t.Errorf("%s sent %d times", tc.op, n)
			}
			if s, _ := f.held(t); !strings.Contains(s, "failed") && !strings.Contains(s, "held") {
				t.Errorf("states = %s", s)
			}
		})
	}
}

// Nothing is sent after a push that GitHub's hook refuses.
func TestAttackRespondPushRefused(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	hook := filepath.Join(f.bare, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if len(f.pulls.Writes()) != 0 {
		t.Errorf("sent after the push failed: %+v", f.pulls.Writes())
	}
}

// What .git/config says is the push URL, changed after the approval, holds everything.
func TestAttackRespondPushURLRewritten(t *testing.T) {
	t.Parallel()
	for _, kv := range [][2]string{
		{"remote.origin.pushurl", "https://github.com/evil/hello.git"},
		{"url.https://evil.example/.insteadOf", "https://github.com/"},
		{"remote.origin.url", "https://github.com/evil/hello.git"},
	} {
		t.Run(kv[0], func(t *testing.T) {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.repo.Git("config", kv[0], kv[1])
			f.send(t)
			if len(f.pulls.Writes()) != 0 {
				t.Errorf("sent: %+v", f.pulls.Writes())
			}
		})
	}
}

// The change closed after the approval: the reply is sent all the same and recorded without
// failing (6.4).
func TestAttackRespondClosedChange(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approveRespond(t, false)
	if _, err := f.rawDB(t).Exec(`UPDATE changes SET state = 'closed' WHERE id = ?`, f.change); err != nil {
		t.Fatal(err)
	}
	res := f.send(t)
	if res.Stopped != "" {
		t.Errorf("send = %+v (%s)", res, f.states(t))
	}
	if n := countWrites(f, "AddThreadReply"); n > 1 {
		t.Errorf("replied %d times", n)
	}
	_ = line
}

// The sync read the reply in before the send recorded it (the answer lost): recording does
// not fail, and the thread has it once. Also a sync between each operation.
func TestAttackRespondSyncRacesRecord(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approveRespond(t, false)
	f.fake.CutAfter("AddThreadReply", 1)
	f.send(t)
	f.sync(t)
	f.sync(t)
	res := f.send(t)
	if res.Stopped != "" {
		t.Errorf("send = %+v (%s)", res, f.states(t))
	}
	got, _ := f.s.Query.Thread(ctx, user, line.ID)
	n := 0
	for _, c := range got.Comments {
		if c.Author == "github:me" && c.Body != viewerNote {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d replies in the thread", n)
	}
}

// The token now belongs to another account than the one that approved: nothing is sent.
func TestAttackRespondViewerChanged(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.pulls.SetViewer("U_other", "other")
	f.send(t)
	if n := len(f.pulls.Writes()); n != 0 {
		t.Errorf("sent as another account: %+v", f.pulls.Writes())
	}
}

// Comments of a deleted account and many comments in the thread do not stop the reply.
func TestAttackRespondOddComments(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		th := &r.Threads[0]
		th.Comments = append(th.Comments, fakegithub.Comment{Author: "", Body: "ghost"})
		for i := 0; i < 150; i++ {
			th.Comments = append(th.Comments, fakegithub.Comment{Author: "stranger", AuthorID: "U_stranger", Body: "noise"})
		}
	})
	f.send(t)
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times (%s)", n, f.states(t))
	}
}

// Two processes send at once: one reply.
func TestAttackRespondConcurrentSend(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.s.Publish.Send(ctx)
		}()
	}
	wg.Wait()
	if n := countWrites(f, "AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if n := countWrites(f, "RequestReviews"); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// A body that brings its own marker or a huge draft does not break what is sent.
func TestAttackRespondBodyMarkerAndSize(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	evil := "ok <!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	if _, err := f.s.Review.DraftReply(ctx, user, line.ID, evil); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.send(t)
	ws := f.pulls.Writes()
	if len(ws) == 0 {
		t.Fatalf("nothing sent (%s)", f.states(t))
	}
	if strings.Count(ws[0].Body, "yugao:op=") != 1 {
		t.Errorf("body = %q", ws[0].Body)
	}
	if _, err := f.s.Review.DraftReply(ctx, user, line.ID, strings.Repeat("あ", 30000)); err == nil {
		pv, err := f.s.Publish.PrepareRespond(ctx, user, f.change, true)
		if err == nil {
			f.s.Publish.ApproveRespond(ctx, user, pv)
		}
		f.send(t)
		for _, w := range f.pulls.Writes() {
			if len(w.Body) > outbox.MaxSentBody {
				t.Errorf("sent %d bytes", len(w.Body))
			}
		}
	}
}
