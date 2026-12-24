package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// A head that moved and came back is the head the draft was written at: nothing to withdraw.
func TestWithdrawAttackHeadCameBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	first := w.head
	req := w.again(t, id)
	if err := w.exec(t, `UPDATE changes SET head_oid = ? WHERE id = ?`, first, id); err != nil {
		t.Fatal(err)
	}
	before := w.rows(t)
	if err := w.withdraw(pubAgent, thread, req); !errors.Is(err, review.ErrWithdrawSameHead) {
		t.Errorf("err = %v", err)
	}
	if got := w.rows(t); got != before {
		t.Errorf("written:\n%s\n%s", before, got)
	}
	out, err := w.query.RequestTaken(ctx, pubAgent, req)
	if err != nil || len(out.OldDrafts) != 0 {
		t.Errorf("told %+v, %v", out.OldDrafts, err)
	}
}

// Every draft a taker is told it may withdraw can be withdrawn, after the user wrote on its
// thread too (design.md 7.3: the same conditions).
func TestWithdrawAttackToldIsWithdrawable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread := drafted(t)
	if _, err := w.review.Say(ctx, pubUser, SayInput{Change: id, Thread: thread, Body: "これは本当?"}); err != nil {
		t.Fatal(err)
	}
	req := w.again(t, id)
	out, err := w.query.RequestTaken(ctx, pubAgent, req)
	if err != nil || len(out.OldDrafts) != 1 {
		t.Fatalf("told %+v, %v", out.OldDrafts, err)
	}
	if err := w.withdraw(pubAgent, out.OldDrafts[0].Thread, req); err != nil {
		t.Errorf("told, yet refused: %v", err)
	}
}

// The reason at its edges, and the longest body, go and come back whole.
func TestWithdrawAttackReasonAndBodyEdges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name, reason string
		ok           bool
	}{
		{"1024 bytes of 3", strings.Repeat("あ", 341) + "x", true},
		{"1025 bytes of 3", strings.Repeat("あ", 341) + "xx", false},
		{"one byte", "x", true},
		{"white only", " \t\r\n　", false},
		{"not seen only", "\u200b\u202e\u2066\ufeff\U000E0041", false},
		{"controls only", "\x01\x1b\x7f\u0085", false},
		{"a NUL", "x\x00y", false},
		{"not UTF-8", "x\xff", false},
		{"cut rune", "あ"[:2], false},
		{"1024 bytes with controls", "\x1b[2J\u202e" + strings.Repeat("x", 1017), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := strings.Repeat("y", review.MaxReplyBytes)
			w, id, thread := draftedBody(t, body)
			req := w.again(t, id)
			reply := w.replyID(t, thread)
			before := w.rows(t)
			_, err := w.review.WithdrawDraft(ctx, pubAgent, WithdrawInput{Thread: thread, Reason: tc.reason, Request: req})
			if !tc.ok {
				if !errors.Is(err, review.ErrWithdrawReason) || w.rows(t) != before {
					t.Errorf("err = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ws, err := w.query.WithdrawnDrafts(ctx, pubUser, id)
			if err != nil || len(ws.Drafts) != 1 || ws.Total != 1 {
				t.Fatalf("withdrawn = %d of %d, %v", len(ws.Drafts), ws.Total, err)
			}
			got := ws.Drafts[0].Reason.String()
			if !utf8.ValidString(got) || strings.ContainsAny(got, "\x1b\u202e") || got == "" {
				t.Errorf("the reason as shown = %q", got)
			}
			if ws.Drafts[0].Body.String() != body {
				t.Errorf("the body is cut: %d bytes", len(ws.Drafts[0].Body.String()))
			}
			r, err := w.review.RestoreDraft(ctx, pubUser, reply)
			if err != nil || r.Body != body {
				t.Errorf("restore: %d bytes, %v", len(r.Body), err)
			}
		})
	}
}

// Against the user's approval of the review, and a rewrite or a putting back against a
// restore, a draft is never in both places, nor withdrawn and sent.
func TestWithdrawAttackRaces(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("approve", func(t *testing.T) {
		t.Parallel()
		for range 5 {
			w, id, thread := drafted(t)
			req := w.again(t, id)
			reply := w.replyID(t, thread)
			pv := w.prepareReview(t, id)
			pv.Lines[0].Selected = true
			var wg sync.WaitGroup
			var withdrew, approved error
			start := make(chan struct{})
			wg.Go(func() { <-start; withdrew = w.withdraw(pubAgent, thread, req) })
			wg.Go(func() { <-start; _, approved = w.publish.ApproveReview(ctx, pubUser, pv) })
			close(start)
			wg.Wait()
			if (withdrew == nil) == (approved == nil) {
				t.Errorf("withdrew %v, approved %v", withdrew, approved)
			}
			w.send(t)
			kept := w.query1(t, `SELECT count(*) FROM withdrawn_drafts WHERE reply_id = ?`, reply)
			sent := len(w.hub.reviewWrites())
			if (kept == "1") == (sent > 0) {
				t.Errorf("withdrawn %s, writes %d (%v, %v)", kept, sent, withdrew, approved)
			}
		}
	})
	t.Run("restore and rewrite", func(t *testing.T) {
		t.Parallel()
		for range 5 {
			w, _, thread, reply, _ := withdrawnFix(t)
			var wg sync.WaitGroup
			var restored, drafted error
			start := make(chan struct{})
			wg.Go(func() { <-start; _, restored = w.review.RestoreDraft(ctx, pubUser, reply) })
			wg.Go(func() { <-start; _, drafted = w.review.DraftReply(ctx, pubAgent, thread, "新しい案") })
			close(start)
			wg.Wait()
			if drafted != nil {
				t.Errorf("draft: %v", drafted)
			}
			if restored != nil && !errors.Is(restored, review.ErrRestoreHasDraft) {
				t.Errorf("restore: %v", restored)
			}
			if n := w.query1(t, `SELECT count(*) FROM gh_replies WHERE thread_id = ? AND state = 'draft'`, thread); n != "1" {
				t.Errorf("%s drafts", n)
			}
			// Refused, it stays to be read; put back, it is rewritten into the next version.
			left := w.query1(t, `SELECT count(*) FROM withdrawn_drafts WHERE restored_at IS NULL`)
			if (restored == nil) != (left == "0") {
				t.Errorf("restore %v, left %s", restored, left)
			}
		}
	})
	t.Run("restore twice", func(t *testing.T) {
		t.Parallel()
		for range 5 {
			w, _, thread, reply, _ := withdrawnFix(t)
			errs := make([]error, 2)
			var wg sync.WaitGroup
			for i := range errs {
				wg.Go(func() { _, errs[i] = w.review.RestoreDraft(ctx, pubUser, reply) })
			}
			wg.Wait()
			if (errs[0] == nil) == (errs[1] == nil) {
				t.Errorf("%v, %v", errs[0], errs[1])
			}
			if n := w.query1(t, `SELECT count(*) FROM gh_replies WHERE thread_id = ?`, thread); n != "1" {
				t.Errorf("%s drafts", n)
			}
		}
	})
}

// Once the thread's next draft was sent, the withdrawn one is not put back on it: it would
// be sent a second time there, or wait where nobody sees it.
func TestWithdrawAttackRestoreAfterTheNextWasSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, mode := range []string{readmodel.SendSubmit, readmodel.SendPending} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			w, id, thread, reply, _ := withdrawnFix(t)
			if _, err := w.review.DraftReply(ctx, pubUser, thread, "自分で書いた指摘"); err != nil {
				t.Fatal(err)
			}
			w.approveLine(t, id, mode)
			refused := func(step string) {
				t.Helper()
				before := w.rows(t)
				if _, err := w.review.RestoreDraft(ctx, pubUser, reply); err == nil {
					t.Errorf("put back %s (thread %s)", step, w.query1(t, `SELECT state FROM threads WHERE id = ?`, thread))
				}
				if got := w.rows(t); got != before {
					t.Errorf("%s, written:\n%s\n%s", step, before, got)
				}
			}
			refused("while the next is being sent")
			w.send(t)
			refused("after the next was sent")
		})
	}
}

// A row written from outside that names another change's thread is put back on neither.
func TestWithdrawAttackRowOfAnotherChange(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, reply, _ := withdrawnFix(t)
	other := "chg_01J00000000000000000000777"
	// The row says it is of this change, its thread is this change's conversation.
	conv := w.convOf(t, id).ID
	if err := w.exec(t, `UPDATE withdrawn_drafts SET thread_id = ?`, conv); err != nil {
		t.Fatal(err)
	}
	before := w.rows(t)
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); !errors.Is(err, review.ErrNoWithdrawn) {
		t.Errorf("onto the conversation: %v", err)
	}
	if got := w.rows(t); got != before {
		t.Errorf("written:\n%s\n%s", before, got)
	}
	// Its change and its thread's differ.
	if err := w.exec(t, `PRAGMA foreign_keys = OFF; UPDATE withdrawn_drafts SET thread_id = '`+thread+`', change_id = '`+other+`'`); err != nil {
		t.Fatal(err)
	}
	before = w.rows(t)
	if _, err := w.review.RestoreDraft(ctx, pubUser, reply); !errors.Is(err, review.ErrNoWithdrawn) {
		t.Errorf("of another change: %v", err)
	}
	if got := w.rows(t); got != before {
		t.Errorf("written:\n%s\n%s", before, got)
	}
	ov, err := w.query.Overview(ctx, pubUser, id)
	if err != nil || ov.Withdrawn != 0 {
		t.Errorf("the overview: %d, %v", ov.Withdrawn, err)
	}
}

// The answer of taking a request after the withdrawing, and the events, have neither the
// text nor the reason.
func TestWithdrawAttackNoLeak(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _, _, req := withdrawnFix(t)
	leaks := func(name string, v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); strings.Contains(s, "名前が分かりにくい") || strings.Contains(s, wdReason) {
			t.Errorf("%s has it: %s", name, s)
		}
	}
	taken, err := w.query.RequestTaken(ctx, pubAgent, req)
	if err != nil {
		t.Fatal(err)
	}
	leaks("taken", taken)
	done, err := w.review.Finish(ctx, pubAgent, FinishInput{Request: req, Result: "done"})
	if err != nil {
		t.Fatal(err)
	}
	leaks("finished", done)
	next := w.again(t, id)
	taken, err = w.query.RequestTaken(ctx, pubAgent, next)
	if err != nil || len(taken.OldDrafts) != 0 {
		t.Fatalf("taken again = %+v, %v", taken.OldDrafts, err)
	}
	leaks("taken again", taken)
}
