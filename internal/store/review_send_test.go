package store

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 9 (openspec/changes/archive/2026-12-06-review-others design-review.md 3.4) copies every outbox row
// as it is, lets the kinds of review_pr in, and still refuses them elsewhere.
func TestMigration9KeepsOutbox(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 9 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:8])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	if _, err := s.db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, state, title, pr_number,
  pr_node_id, pr_url, created_by, created_at, updated_at) VALUES ('` + chg1 + `', 'mine', 'main', 'feat/x', '` + oid("a") + `', '` +
		oid("b") + `', '` + oid("a") + `', 'user', 'published', '題', 1, 'PR_1', 'https://github.com/octocat/hello/pull/1',
  'agent:cli', '` + ts + `', '` + ts + `')`); err != nil {
		t.Fatal(err)
	}
	for i, r := range [][4]string{
		{"op_p1", "publish_pr", "push_branch", "done"}, {"op_r1", "respond_pr", "pending_review", "held"},
		{"op_r2", "respond_pr", "review_body", "failed"}, {"op_m1", "merge_pr", "merge_pr", "sending"},
	} {
		if _, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest,
  approved_by, approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at)
  VALUES (?,?,?,?,?,?,?,?,?, 'user:tui', ?, 'U_me', 'me', ?, 1, 'mk', 2, ?, '{"r":1}', 'sig', ?, ?)`,
			r[0], chg1, "apv_"+r[1], r[1], i+1, r[2], "thr", fmt.Sprintf(`{"p":%d}`, i), fmt.Sprintf("dg%d", i), ts, r[3], ts, ts, ts); err != nil {
			t.Fatalf("%s: %v", r[0], err)
		}
	}
	before := rowsOf(t, s.db, `SELECT * FROM outbox ORDER BY id`)
	idx := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='outbox' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	without25(t, s)
	if after := rowsOf(t, s.db, `SELECT * FROM outbox ORDER BY id`); !reflect.DeepEqual(before, after) {
		t.Errorf("rows changed:\n%v\n%v", before, after)
	}
	if got := rowsOf(t, s.db, `SELECT name FROM sqlite_master WHERE type='index' AND tbl_name='outbox' AND name NOT LIKE 'sqlite_%' ORDER BY name`); !reflect.DeepEqual(idx, got) {
		t.Errorf("indexes = %v, was %v", got, idx)
	}
	ins := func(id, apk, kind string) error {
		_, err := s.db.Exec(`INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES (?, ?, ?, ?, 1, ?, '{}', 'd', 'user:tui', ?, 'U', 'u', 'pending', ?, ?)`,
			id, chg1, "apv_new_"+id, apk, kind, ts, ts, ts)
		return err
	}
	for _, k := range []string{"submit_review", "pending_review", "review_thread", "review_body", "reply_thread", "resolve_thread"} {
		if err := ins("ok_"+k, "review_pr", k); err != nil {
			t.Errorf("review_pr %s: %v", k, err)
		}
	}
	for _, c := range [][2]string{{"review_pr", "push_branch"}, {"review_pr", "comment_pr"}, {"review_pr", "merge_pr"},
		{"review_pr", "request_reviews"}, {"respond_pr", "submit_review"}, {"respond_pr", "review_thread"}, {"publish_pr", "submit_review"}} {
		if err := ins("bad"+c[0]+c[1], c[0], c[1]); err == nil {
			t.Errorf("(%s, %s) accepted", c[0], c[1])
		}
	}
	if _, err := s.db.Exec(`UPDATE outbox SET approved_by = 'agent:cli' WHERE id = 'ok_submit_review'`); err == nil {
		t.Error("an agent's approval accepted")
	}
}

// An operation to review is written and read back with its payload; a local thread with no
// comment (a line draft's) is too.
func TestReviewOpAndDraftThreadRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := review.Change{ID: chg1, Role: review.RoleTheirs, BaseBranch: "main", HeadBranch: "pr/1", StartOID: oid("a"), BaseOID: oid("b"),
		HeadOID: oid("a"), Turn: review.TurnUser, State: review.StateOpen, Title: "t", PRNumber: 1, PRNodeID: "PR_1",
		CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
	th := review.NewLineDraftThread(th1, c, anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 1, Line: 2}, actor.AgentCLI, t0)
	ops, err := outbox.NewReviewApproval(outbox.ReviewApproval{ChangeID: chg1, ApprovalID: "apv_1", By: actor.UserTUI, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"}, Event: outbox.EventRequestChanges,
		Whole: outbox.ReviewPayload{Owner: "o", Name: "n", Number: 1, PRNodeID: "PR_1", HeadOID: oid("a"), Mode: outbox.ModeSubmit},
		Lines: []outbox.ReviewLine{{ThreadID: th1, ReplyID: "rpl_1", Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 2, Body: "直して"}},
		OpIDs: []string{"op_1", "op_2", "op_3"}, Tokens: []string{strings.Repeat("A", 22), strings.Repeat("B", 22)}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		return tx.InsertOp(ops[0])
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		got, err := tx.Op("op_1")
		if err != nil {
			return err
		}
		if got.Review == nil || !reflect.DeepEqual(*got.Review, *ops[0].Review) || got.Respond != nil {
			t.Errorf("op = %+v", got.Review)
		}
		ths, err := tx.Threads(chg1)
		if err != nil {
			return err
		}
		cms, err := tx.Comments(th1)
		if err != nil {
			return err
		}
		if len(ths) != 1 || ths[0].Anchor == nil || ths[0].Anchor.Line != 2 || ths[0].Current == nil || len(cms) != 0 {
			t.Errorf("thread = %+v, %d comments", ths, len(cms))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
