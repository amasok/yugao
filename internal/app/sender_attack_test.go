package app

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the sending side as it was before it was split from Publish (Issue #142): the
// same sends, collations, target checks and finishes, whatever table they go through. These
// use the use cases and the fakes only, so they hold of the code before the split as well.

// senderRow is an outbox row as the store has it.
type senderRow struct {
	approval, kind, state string
	attempts              int
	first                 bool
}

func (f *sendFix) senderRows(t *testing.T) []senderRow {
	t.Helper()
	rs, err := f.db(t).QueryContext(context.Background(),
		`SELECT approval_kind, kind, state, attempts, coalesce(first_sent_at, '') <> '' FROM outbox ORDER BY created_at, seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []senderRow
	for rs.Next() {
		var r senderRow
		if err := rs.Scan(&r.approval, &r.kind, &r.state, &r.attempts, &r.first); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rs.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// senderFirst are the kinds whose first sending is recorded (a look for them after a lost
// answer needs when): respond: reply, comment, review body; review: all but the pending
// review and the resolve; create; merge.
var senderFirst = []string{"create_pr", "reply_thread", "comment_pr", "review_body", "submit_review", "review_thread", "merge_pr"}

// Whatever approval it is of, an operation that was sent has its first sending recorded
// exactly when its kind is one that is looked for.
func TestSenderAttackFirstSentPerKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scenarios := map[string]func(t *testing.T) *sendFix{
		"publish with a request": func(t *testing.T) *sendFix {
			f := newSendFix(t)
			f.approveAsking(t, "octocat")
			return f
		},
		"respond": func(t *testing.T) *sendFix {
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			return f
		},
		"respond with a comment": func(t *testing.T) *sendFix {
			f, _, _ := fixed(t)
			conv := f.convThread(t)
			if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "全体へのお返事"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
				t.Fatal(err)
			}
			f.approveRespond(t, false)
			return f
		},
		"respond pending": func(t *testing.T) *sendFix {
			f, _, _ := fixed(t)
			conv := f.convThread(t)
			if _, err := f.review.DraftReply(ctx, pubUser, conv.ID, "全体へのお返事"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.PickReply(ctx, pubUser, conv.ID, true); err != nil {
				t.Fatal(err)
			}
			f.approvePending(t, false)
			return f
		},
		"merge": func(t *testing.T) *sendFix {
			f := mergeable(t)
			f.approveMerge(t, "")
			return f
		},
		"review submit": func(t *testing.T) *sendFix {
			w, id, _ := drafted(t)
			w.approveLine(t, id, "")
			return w.sendFix
		},
		"review pending": func(t *testing.T) *sendFix {
			w, id, _ := drafted(t)
			w.approveLine(t, id, readmodel.SendPending)
			return w.sendFix
		},
		"review threads": func(t *testing.T) *sendFix {
			w := newThreadsFix(t)
			w.approvedRespond(t, "")
			return w.sendFix
		},
		"review threads pending": func(t *testing.T) *sendFix {
			w := newThreadsFix(t)
			w.approvedRespond(t, readmodel.SendPending)
			return w.sendFix
		},
	}
	for name, setup := range scenarios {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := setup(t)
			f.send(t)
			rows := f.senderRows(t)
			sent := 0
			for _, r := range rows {
				if r.state != "done" || r.kind == "review_body" {
					continue
				}
				sent++
				want := slices.Contains(senderFirst, r.kind)
				if r.first != want {
					t.Errorf("%s/%s: first sending recorded = %v, want %v (%+v)", r.approval, r.kind, r.first, want, rows)
				}
			}
			if sent == 0 {
				t.Errorf("nothing was sent: %+v", rows)
			}
		})
	}
}

// A thread resolved on GitHub already is done without a resolve written, in an approval to
// respond; and in the same approval the reply before it was sent, and the request after it.
func TestSenderAttackRespondResolveAlreadyResolved(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.editThread(1, "PRRT_1", func(th *hubThread) { th.resolved = true })
	res := f.send(t)
	if n := f.hub.wrote("ResolveThread"); n != 0 {
		t.Errorf("resolve written %d times", n)
	}
	if got := f.hub.opsOf(); got != "AddThreadReply,RequestReviews" {
		t.Errorf("writes = %s", got)
	}
	if len(res.Responded) != 1 || res.Stopped != "" {
		t.Errorf("send = %+v (%s)", res, f.states(t))
	}
	for _, r := range f.senderRows(t) {
		if r.state != "done" {
			t.Errorf("row = %+v", r)
		}
		if r.kind == "resolve_thread" && (r.first || r.attempts != 0) {
			t.Errorf("a resolve found resolved was begun: %+v", r)
		}
	}
}

// The approval to publish with a review request: the create revokes the push's and its own
// parts but not the approval, which the request does when it is done. A request GitHub
// refuses leaves the approval standing.
func TestSenderAttackPublishRevokes(t *testing.T) {
	t.Parallel()
	for _, refuse := range []bool{false, true} {
		name := "asked"
		if refuse {
			name = "refused"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSendFix(t)
			f.approveAsking(t, "octocat")
			ap := f.pending(t)[0].ApprovalID
			if refuse {
				f.hub.refuseRequests("できません")
			}
			res := f.send(t)
			if res.PRNumber != 1 || res.PRURL == "" {
				t.Fatalf("send = %+v", res)
			}
			revoked, _ := f.signer.Revoked(ap)
			first, _ := f.signer.Revoked(outbox.RevokeID(ap, 1))
			second, _ := f.signer.Revoked(outbox.RevokeID(ap, 2))
			if !first || !second {
				t.Errorf("the push's and the create's revoked = %v, %v", first, second)
			}
			if revoked == refuse {
				t.Errorf("approval revoked = %v with the request refused = %v (%s)", revoked, refuse, f.states(t))
			}
			if refuse {
				if got := f.states(t); got != "done,done,failed" && got != "done,done,held" {
					t.Errorf("states = %s", got)
				}
				if again := f.send(t); again.Sent != 0 || len(again.Responded)+len(again.Merged)+len(again.Reviewed) != 0 {
					t.Errorf("a second send = %+v", again)
				}
			}
		})
	}
}

// A create with no request revokes the approval at once, and tells the pull request.
func TestSenderAttackPublishWithoutRequestRevokesTheApproval(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.approve(t)
	ap := f.pending(t)[0].ApprovalID
	res := f.send(t)
	if res.PRNumber != 1 || res.Sent != 2 {
		t.Fatalf("send = %+v", res)
	}
	if revoked, _ := f.signer.Revoked(ap); !revoked {
		t.Error("the approval stands")
	}
}

// A pending review of the viewer's that appears after an approval to review in pending
// mode holds nothing: only a submit_review is held by it, a thread is added to the one
// there.
func TestSenderAttackPendingAppearingDoesNotHoldAThread(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.approveLine(t, id, readmodel.SendPending)
	w.hub.edit(2, func(p *hubPR) { p.pending = &hubPending{id: "PRR_browser", commit: w.head} })
	res := w.send(t)
	if got := w.hub.opsOf("SubmitReview", "AddReviewThread"); got != "AddReviewThread" {
		t.Fatalf("review writes = %s (%+v)", got, w.reviewOps(t, id))
	}
	if len(res.Reviewed) != 1 || res.Stopped != "" {
		t.Errorf("send = %+v", res)
	}
}

// An approval to review with only replies and resolves is told as replies sent; its
// approval is revoked, and nothing of a review is told.
func TestSenderAttackReviewOfOnlyRepliesIsToldAsResponded(t *testing.T) {
	t.Parallel()
	w := newThreadsFix(t)
	w.approvedRespond(t, "")
	ap := ""
	for _, o := range w.pending(t) {
		ap = o.ApprovalID
	}
	res := w.send(t)
	if len(res.Responded) != 1 || len(res.Reviewed) != 0 || len(res.Merged) != 0 || res.Stopped != "" {
		t.Fatalf("send = %+v (%+v)", res, w.reviewOps(t, w.id))
	}
	if revoked, _ := w.signer.Revoked(ap); !revoked {
		t.Error("the approval stands")
	}
	if got := w.hub.opsOf(); !strings.Contains(got, "AddThreadReply") || !strings.Contains(got, "ResolveThread") {
		t.Errorf("writes = %s", got)
	}
}

// An earlier approval's reply that GitHub has is found by the next approval's look and
// recorded as sent: its row done and its draft posted, so that it is not a draft left.
func TestSenderAttackRespondFoundOtherIsRecorded(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.approveRespond(t, false)
	f.hub.cutAfter("AddThreadReply", 1)
	f.send(t)
	f.exec(t, `UPDATE outbox SET state = 'held' WHERE kind = 'reply_thread'`)
	f.approveRespond(t, true)
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Fatalf("replied %d times", n)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE kind = 'reply_thread' AND state <> 'done'`); n != 0 {
		t.Errorf("%d replies not done: %s", n, f.rows(t))
	}
	if got := f.thread(t, line.ID); got.ReplyDraft != nil {
		t.Errorf("draft = %+v", got.ReplyDraft)
	}
}

// The store's rows written while yugao waits for GitHub (on the viewer's query: on every
// one, or on the push's or the create's): what reaches the Remote is the signed row as
// approved, or nothing; never the values written meanwhile (wire's
// TestAttackRowRewrittenWhileSendingMore, #156; wire keeps the push URL, which needs the
// real git).
func TestSenderAttackRowRewrittenWhileSending(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		call int // 0: every query; 1: the push's; 2: the create's
		sql  string
	}{
		{"create title during the push", 1, `UPDATE outbox SET payload = json_set(payload, '$.title', 'evil') WHERE kind = 'create_pr'`},
		{"create body on every query", 0, `UPDATE outbox SET payload = json_set(payload, '$.body', 'evil') WHERE kind = 'create_pr'`},
		{"signature", 2, `UPDATE outbox SET signature = '` + strings.Repeat("0", 64) + `' WHERE kind = 'create_pr'`},
		{"marker", 2, `UPDATE outbox SET marker = 'AAAAAAAAAAAAAAAAAAAAAA' WHERE kind = 'create_pr'`},
		{"viewer", 2, `UPDATE outbox SET viewer_id = 'U_other', viewer_login = 'other' WHERE kind = 'create_pr'`},
		{"approval id", 2, `UPDATE outbox SET approval_id = 'other' WHERE kind = 'create_pr'`},
		{"seq", 2, `UPDATE outbox SET seq = seq + 5 WHERE kind = 'create_pr'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.approve(t)
			var push, create outbox.Op
			for _, o := range f.pending(t) {
				switch o.Kind {
				case outbox.KindPush:
					push = o
				case outbox.KindCreatePR:
					create = o
				}
			}
			if push.Push == nil || create.Create == nil {
				t.Fatalf("approved = %+v, %+v", push, create)
			}
			var mu sync.Mutex
			n, wrote := 0, 0
			f.remote.setOnViewer(func() {
				mu.Lock()
				defer mu.Unlock()
				n++
				if tc.call != 0 && n != tc.call {
					return
				}
				f.exec(t, tc.sql)
				wrote++
			})
			f.publish.Send(context.Background())
			f.remote.setOnViewer(nil)
			if wrote == 0 {
				t.Fatalf("nothing was written while sending (%d queries)", n)
			}
			for _, p := range f.remote.pushed() {
				if p != *push.Push {
					t.Errorf("pushed %+v, approved %+v", p, *push.Push)
				}
			}
			for _, o := range f.remote.createOps() {
				if o.Create == nil || *o.Create != *create.Create || o.Create.Title == "evil" || o.Create.Body == "evil" ||
					o.Marker != create.Marker || o.Viewer != create.Viewer || o.ApprovalID != create.ApprovalID ||
					o.Seq != create.Seq || o.Signature != create.Signature {
					t.Errorf("made %+v, approved %+v", o, create)
				}
			}
			// Written after the create was verified: the last look at the row (begin) stops it.
			if tc.call == 2 && len(f.remote.createOps()) != 0 {
				t.Errorf("made though its row was written since: %+v", f.remote.createOps())
			}
		})
	}
}

// The merge is told as merged, revoked, and the viewer asked first: a viewer that is not the
// approved one holds it with nothing written.
func TestSenderAttackMergeViewerChanged(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.approveMerge(t, "")
	f.remote.setViewer("U_other", "other")
	res := f.send(t)
	if n := len(f.hub.mergesOf()); n != 0 || len(res.Merged) != 0 {
		t.Errorf("merged: %+v %+v", f.hub.mergesOf(), res)
	}
	for _, r := range f.senderRows(t) {
		if r.kind == "merge_pr" && (r.state == "done" || r.first) {
			t.Errorf("merge row = %+v", r)
		}
	}
}
