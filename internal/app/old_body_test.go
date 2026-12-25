package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The review's body drafted at an earlier head (openspec/changes/archive/2026-12-23-review-parity design.md
// 3.5, #278): an agent's proposal not taken is left out and noted; the user's text stays.

const oldBodyText = "全体に良さそうです。空の入力だけ直してください。"

// authorPushes makes the author push and syncs; it returns the first 7 of the head before.
func (w *theirsFix) authorPushes(t *testing.T, id string) string {
	t.Helper()
	old := w.head
	w.push(addedFile("b.go", 1))
	if _, err := w.sync.SyncPR(context.Background(), pubUser, id, SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	return old[:7]
}

func (w *theirsFix) headOf(t *testing.T, conv string) string {
	t.Helper()
	return w.query1(t, `SELECT ifnull(head_oid, 'NULL') FROM gh_replies WHERE thread_id = ? ORDER BY rowid DESC LIMIT 1`, conv)
}

func TestOldBodyOnTheReviewScreen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	unused := func(old string) string {
		return "前の head (" + old + ") への agent の案は使っていません。レビュー全体のコメントは 5 agent で (a / x)"
	}
	kept := func(old string) string {
		return "レビュー全体のコメントは前の head (" + old + ") のときの文です。今の版に合うか確かめてください"
	}
	none := func(string) string { return "" }
	take := func(t *testing.T, w *theirsFix, conv string) {
		t.Helper()
		if _, err := w.review.AcceptSeen(ctx, pubUser, conv, oldBodyText, 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name          string
		before, after func(t *testing.T, w *theirsFix, conv string)
		user          bool // the user wrote the body
		body, picked  bool
		old           readmodel.OldBody
		warn          func(string) string
	}{
		{name: "an agent's waiting", old: readmodel.OldBodyUnused, warn: unused},
		{name: "taken before the push", before: take, body: true, picked: true, old: readmodel.OldBodyKept, warn: kept},
		{name: "taken after the push", after: take, body: true, picked: true, old: readmodel.OldBodyKept, warn: kept},
		{name: "the user's", user: true, body: true, picked: true, old: readmodel.OldBodyKept, warn: kept},
		{name: "the user's put out", user: true, before: func(t *testing.T, w *theirsFix, conv string) {
			if _, err := w.review.PickReply(ctx, pubUser, conv, false); err != nil {
				t.Fatal(err)
			}
		}, body: true, old: readmodel.OldBodyKept, warn: kept},
		{name: "written again by the agent", after: func(t *testing.T, w *theirsFix, conv string) {
			if _, err := w.review.DraftReply(ctx, pubAgent, conv, "新しい版も良さそうです"); err != nil {
				t.Fatal(err)
			}
		}, body: true, warn: none},
		{name: "the same text again by the agent", after: func(t *testing.T, w *theirsFix, conv string) {
			if _, err := w.review.DraftReply(ctx, pubAgent, conv, oldBodyText); err != nil {
				t.Fatal(err)
			}
		}, body: true, warn: none},
		{name: "written over by the user", after: func(t *testing.T, w *theirsFix, conv string) {
			if _, err := w.review.EditAccept(ctx, pubUser, conv, "直しました", 1); err != nil {
				t.Fatal(err)
			}
		}, body: true, picked: true, warn: none},
		{name: "no head recorded", after: func(t *testing.T, w *theirsFix, conv string) {
			w.exec(t, `UPDATE gh_replies SET head_oid = NULL`)
		}, body: true, warn: none},
		{name: "a broken head", after: func(t *testing.T, w *theirsFix, conv string) {
			w.exec(t, `UPDATE gh_replies SET head_oid = 'こわれた'`)
		}, body: true, warn: none},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w, id, _ := drafted(t)
			conv := w.convOf(t, id).ID
			by := pubAgent
			if tc.user {
				by = pubUser
			}
			if _, err := w.review.DraftReply(ctx, by, conv, oldBodyText); err != nil {
				t.Fatal(err)
			}
			if got := w.headOf(t, conv); got != w.head {
				t.Fatalf("written at %s, want %s", got, w.head)
			}
			if tc.before != nil {
				first := w.head
				tc.before(t, w, conv)
				if got := w.headOf(t, conv); got != first {
					t.Errorf("the head moved to %s", got)
				}
			}
			if pv := w.prepareReview(t, id); pv.Body == nil || pv.OldBody != "" || len(pv.Warnings) != 0 {
				t.Fatalf("before the push: %+v %v", pv.Body, pv.Warnings)
			}
			old := w.authorPushes(t, id)
			if tc.after != nil {
				tc.after(t, w, conv)
			}
			pv := w.prepareReview(t, id)
			if (pv.Body != nil) != tc.body || (tc.body && pv.Body.Selected != tc.picked) || pv.OldBody != tc.old {
				t.Errorf("body = %+v, old = %q", pv.Body, pv.OldBody)
			}
			if got := strings.Join(strs(pv.Warnings), "\n"); got != tc.warn(old) {
				t.Errorf("warnings = %q, want %q", got, tc.warn(old))
			}
			// The line comment is as before, old head or not.
			if len(pv.Lines) != 1 {
				t.Errorf("lines = %+v", pv.Lines)
			}
		})
	}
}

// The proposal left out is not sent with the approval, does not become a memo and still
// waits; taken, it is on the screen again and goes.
func TestOldBodyLeftOutIsNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	conv := w.convOf(t, id).ID
	if _, err := w.review.DraftReply(ctx, pubAgent, conv, oldBodyText); err != nil {
		t.Fatal(err)
	}
	w.authorPushes(t, id)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	pv.Event = readmodel.ReviewApprove
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	ws := w.hub.reviewWrites()
	if len(ws) != 1 || ws[0].event != "APPROVE" || len(ws[0].lines) != 1 || strings.Contains(ws[0].body, "全体に良さそう") {
		t.Fatalf("writes = %+v", ws)
	}
	d := w.convOf(t, id).ReplyDraft
	if d == nil || d.State != string(review.ReplyDraft) || d.Memo || d.Picked || string(d.Body) != oldBodyText {
		t.Fatalf("the proposal = %+v", d)
	}
	if _, err := w.review.AcceptSeen(ctx, pubUser, conv, oldBodyText, 1); err != nil {
		t.Fatal(err)
	}
	pv = w.prepareReview(t, id)
	if pv.Body == nil || !pv.Body.Selected {
		t.Fatalf("taken: %+v", pv.Body)
	}
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	if ws = w.hub.reviewWrites(); len(ws) != 2 || !strings.Contains(ws[1].body, "全体に良さそう") {
		t.Errorf("writes = %+v", ws)
	}
}
