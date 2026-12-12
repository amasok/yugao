package app

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on sending an approval to respond (design.md 5.4, 6 章), the sandbox's way (the
// store is writable) and GitHub's (answers lost, others' comments), on the ports' fakes.
// What git itself refuses (a push a hook stops, a push URL rewritten in .git/config) and
// what ghsync reads of GitHub's comments (a deleted account, many pages) are in wire.

func (f *sendFix) markerOf(t *testing.T, kind string) string {
	t.Helper()
	return f.query1(t, `SELECT marker FROM outbox WHERE kind = ? ORDER BY created_at DESC LIMIT 1`, kind)
}

// sentEvil reports a write that carries what was written in the store.
func (f *sendFix) sentEvil(t *testing.T) {
	t.Helper()
	for _, w := range f.hub.writesOf() {
		if strings.Contains(w.body, "evil") || strings.Contains(strings.Join(w.users, ","), "evil") || w.target == "PRRT_x" {
			t.Errorf("sent what was written in the store: %+v", w)
		}
	}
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
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			// A constraint may refuse the write itself; that is as good.
			if _, err := f.db(t).Exec(tc.sql); err != nil {
				return
			}
			f.send(t)
			if n := f.hub.wrote(tc.op); n != 0 {
				t.Errorf("%s sent %d times after the row was rewritten: %+v", tc.op, n, f.hub.writesOf())
			}
			f.sentEvil(t)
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
				t.Parallel()
				f, _, _ := fixed(t)
				f.approveRespond(t, false)
				db := f.db(t)
				var mu sync.Mutex
				n := 0
				f.hub.setOnViewer(func() {
					mu.Lock()
					defer mu.Unlock()
					n++
					if n == call {
						if _, err := db.Exec(q); err != nil {
							t.Errorf("%v", err)
						}
					}
				})
				f.send(t)
				f.hub.setOnViewer(nil)
				if n < call {
					t.Fatalf("the viewer was asked %d times", n)
				}
				f.sentEvil(t)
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
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			m := outbox.Marker(f.markerOf(t, "reply_thread"))
			now := f.clock.Now()
			f.hub.edit(1, func(p *hubPR) {
				th := p.threads[0]
				th.comments = append(th.comments, hubComment{id: "PRRC_mimic", body: tc.body(m), login: tc.author, userID: tc.id,
					association: "NONE", at: now})
			})
			f.send(t)
			if n := f.hub.wrote("AddThreadReply"); n != 1 {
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
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.hub.cutAfter("AddThreadReply", 1)
			f.send(t)
			f.exec(t, `UPDATE outbox SET state = '`+state+`' WHERE kind = 'reply_thread'`)
			if state == "held" || state == "failed" {
				f.approveRespond(t, true)
			}
			f.send(t)
			f.send(t)
			if n := f.hub.wrote("AddThreadReply"); n != 1 {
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
	f.hub.cutAfter("AddThreadReply", 1)
	f.send(t)
	f.exec(t, `UPDATE outbox SET state = 'held' WHERE kind = 'reply_thread'`)
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatalf("discard: %v", err)
	}
	f.approveRespond(t, false)
	f.send(t)
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times (%s)", n, f.states(t))
	}
}

// The approval's rows copied under another approval id (the signature of the copy is the
// original's) send nothing more.
func TestAttackRespondRowsCopied(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.exec(t, `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by,
		approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
		SELECT id || 'c', change_id, approval_id || 'c', approval_kind, seq, kind, target, payload, digest, approved_by,
		approved_at, viewer_id, viewer_login, 'pending', 0, marker, 0, NULL, NULL, signature, created_at, updated_at FROM outbox`)
	f.send(t)
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n > 1 {
		t.Errorf("replied %d times", n)
	}
	if n := f.hub.wrote("RequestReviews"); n > 1 {
		t.Errorf("asked %d times", n)
	}
}

// The thread the store names is another pull request's: held, nothing sent there.
func TestAttackRespondThreadOfAnotherPR(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.hub.add(&hubPR{number: 2, head: "other", base: "main", threads: []*hubThread{{id: "PRRT_pr2", path: "a.go", line: 2,
		comments: []hubComment{{id: "PRRC_pr2", body: "other", login: "rev", userID: "U_rev", association: "MEMBER", at: f.clock.Now()}}}}})
	f.approveRespond(t, false)
	f.exec(t, `UPDATE threads SET gh_node_id = 'PRRT_pr2' WHERE gh_subject = 'line'`)
	f.exec(t, `UPDATE outbox SET payload = json_set(payload, '$.thread_node_id', 'PRRT_pr2') WHERE kind IN ('reply_thread','resolve_thread')`)
	f.send(t)
	for _, w := range f.hub.writesOf() {
		if w.target == "PRRT_pr2" {
			t.Errorf("wrote to another pull request's thread: %+v", w)
		}
	}
}

// The pull request closed, the thread gone and one that cannot be replied to.
func TestAttackRespondTargets(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(p *hubPR){
		"closed pr":    func(p *hubPR) { p.state = review.PRClosed },
		"merged pr":    func(p *hubPR) { p.state = review.PRMerged },
		"cannot reply": func(p *hubPR) { p.threads[0].cannotReply = true },
		"thread gone":  func(p *hubPR) { p.threads = p.threads[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			f.hub.edit(1, edit)
			f.send(t)
			if n := f.hub.wrote("AddThreadReply"); n != 0 {
				t.Errorf("replied %d times", n)
			}
			if s, _ := f.held(t); !strings.Contains(s, "failed") && !strings.Contains(s, "held") {
				t.Errorf("states = %s", s)
			}
		})
	}
}

// Nothing is sent after a push the remote refuses (wire: a hook of the remote's).
func TestAttackRespondPushRefused(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) {
		return outbox.Report{Outcome: outbox.Refused, Message: "pre-receive hook declined"}, true
	})
	f.send(t)
	if ws := f.hub.writesOf(); len(ws) != 0 {
		t.Errorf("sent after the push failed: %+v", ws)
	}
}

// The push URL git gives, changed after the approval, holds everything (wire: the ways
// .git/config changes it).
func TestAttackRespondPushURLRewritten(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	before := len(f.remote.pushed()) // the publish's
	f.git.setPushURL("https://github.com/evil/hello.git", nil)
	f.send(t)
	if ws, n := f.hub.writesOf(), len(f.remote.pushed())-before; len(ws) != 0 || n != 0 {
		t.Errorf("sent: %+v, pushes %d", ws, n)
	}
	if s, _ := f.held(t); !strings.HasPrefix(s, "held") {
		t.Errorf("states = %s", s)
	}
}

// The change closed after the approval: the reply is sent all the same and recorded without
// failing (6.4).
func TestAttackRespondClosedChange(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.exec(t, `UPDATE changes SET state = 'closed' WHERE id = '`+f.change+`'`)
	res := f.send(t)
	if res.Stopped != "" {
		t.Errorf("send = %+v (%s)", res, f.states(t))
	}
	if n := f.hub.wrote("AddThreadReply"); n > 1 {
		t.Errorf("replied %d times", n)
	}
}

// The sync read the reply in before the send recorded it (the answer lost): recording does
// not fail, and the thread has it once. Also a sync between each operation.
func TestAttackRespondSyncRacesRecord(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.cutAfter("AddThreadReply", 1)
	f.send(t)
	f.syncPR(t)
	f.syncPR(t)
	res := f.send(t)
	if res.Stopped != "" {
		t.Errorf("send = %+v (%s)", res, f.states(t))
	}
	got, _ := f.query.Thread(context.Background(), pubUser, line.ID)
	if n := mineIn(got); n != 1 {
		t.Errorf("%d replies in the thread", n)
	}
}

// The token now belongs to another account than the one that approved: nothing is sent.
func TestAttackRespondViewerChanged(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.remote.setViewer("U_other", "other")
	f.send(t)
	if ws := f.hub.writesOf(); len(ws) != 0 {
		t.Errorf("sent as another account: %+v", ws)
	}
}

// Two sends at once: one reply.
func TestAttackRespondConcurrentSend(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f.publish.Send(context.Background())
		}()
	}
	wg.Wait()
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if n := f.hub.wrote("RequestReviews"); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

// A body that brings its own marker or a huge draft does not break what is sent.
func TestAttackRespondBodyMarkerAndSize(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, _ := fixed(t)
	evil := "ok <!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, evil); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	f.send(t)
	ws := f.hub.writesOf()
	if len(ws) == 0 {
		t.Fatalf("nothing sent (%s)", f.states(t))
	}
	if strings.Count(ws[0].body, "yugao:op=") != 1 {
		t.Errorf("body = %q", ws[0].body)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, strings.Repeat("あ", 30000)); err == nil {
		pv, err := f.publish.PrepareRespond(ctx, pubUser, f.change, true)
		if err == nil {
			f.publish.ApproveRespond(ctx, pubUser, pv)
		}
		f.send(t)
		for _, w := range f.hub.writesOf() {
			if len(w.body) > outbox.MaxSentBody {
				t.Errorf("sent %d bytes", len(w.body))
			}
		}
	}
}
