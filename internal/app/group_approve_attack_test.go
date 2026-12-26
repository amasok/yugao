package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the group's approval (#213 1c, openspec/changes/archive/2026-12-19-approval-groups
// design-approve.md 2〜4 章): what a refusal in the middle leaves behind, the writers, and
// approving again what a group approved.

// dumpDB is every row of every table of f's store, in a stable order.
func (f *sendFix) dumpDB(t *testing.T) string {
	t.Helper()
	db := f.db(t)
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	var out strings.Builder
	for _, tb := range tables {
		r, err := db.Query(`SELECT * FROM "` + tb + `"`)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := r.Columns()
		var lines []string
		for r.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := r.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			var parts []string
			for _, v := range vals {
				parts = append(parts, v.String)
			}
			lines = append(lines, strings.Join(parts, "|"))
		}
		r.Close()
		sort.Strings(lines)
		fmt.Fprintf(&out, "%s:\n%s\n", tb, strings.Join(lines, "\n"))
	}
	return out.String()
}

var errSignInjected = errors.New("sign injected")

// flakySigner signs as the fixture's signer but refuses the messages failOn says.
type flakySigner struct {
	*fakeSigner
	failOn func(msg []byte) bool
}

func (s flakySigner) Sign(msg []byte) (string, error) {
	if s.failOn != nil && s.failOn(msg) {
		return "", errSignInjected
	}
	return s.fakeSigner.Sign(msg)
}

// failing makes w's Publish sign as before, but refuse messages containing sub.
func (w *theirsFix) failing(sub string) {
	fs := flakySigner{fakeSigner: w.signer, failOn: func(msg []byte) bool { return bytes.Contains(msg, []byte(sub)) }}
	w.publish = NewPublish(testStore{w.st}, w.hgit, w.clock, w.hub, w.hub, w.lock, fs).WithLinkSigner(fakeLinks{}).WithResponding(w.sync).
		WithReviewers(w.reviewers).WithSendMode(w.sendMode)
}

// The second item refused inside the transaction (its signature fails) after the first
// was made: nothing of the first stays (its drafts' settling, the rows, the revoked
// approvals), and the group can still be approved afterwards.
func TestAttackGroupRollbackLeavesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	before := w.dumpDB(t)
	revoked0 := len(w.signer.revoked)
	w.failing(`update_pr`)
	_, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{rpv, epv})
	if !errors.Is(err, errSignInjected) {
		t.Fatalf("approve: %v", err)
	}
	if after := w.dumpDB(t); after != before {
		t.Errorf("the refused approval left rows:\nbefore %s\nafter  %s", before, after)
	}
	if len(w.signer.revoked) != revoked0 {
		t.Errorf("revoked: %v", w.signer.revoked)
	}
	// The same group goes through with a signer that works.
	w.reopen(t)
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{rpv, epv}); err != nil {
		t.Fatalf("approve again: %v", err)
	}
}

// An approval given before and not sent yet is not lost by a group's approval that is
// refused in the middle: the key revokes outside the transaction, so a rolled-back
// transaction must not have revoked it.
func TestAttackGroupRefusesScreenWithPendingApproval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.published(t)
	w.syncPR(t)
	w.approveLine(t, id, "") // pending: an approval of the review not sent yet
	const q = `SELECT coalesce(group_concat(state), '') FROM outbox WHERE kind = 'submit_review'`
	if s := w.query1(t, q); s != "pending" {
		t.Fatalf("review state = %q", s)
	}
	w.sendFix.propose(t, pubAgent, ptr("second title"), nil)
	// A screen that has an approval not sent does not open, so no group takes it: a group's
	// approval never revokes an earlier pending approval (the key's Revoke is outside the
	// transaction and would outlive a rollback).
	_, err := w.review.WithGroups(w.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: id, Kind: readmodel.ScreenReview}, {Change: w.change, Kind: readmodel.ScreenEdit}}})
	if err == nil {
		t.Fatalf("a group was made of a screen with an approval not sent")
	}
	if s := w.query1(t, q); s != "pending" {
		t.Errorf("the earlier approval's state = %q", s)
	}
}

// Writers: only the user's TUI approves a group here; an agent or a made-up user is refused
// before anything is read or written.
func TestAttackApproveGroupWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	before := w.dumpDB(t)
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.AgentMCP("claude"), actor.UserWeb, "user:root", "github:me", "user:tui ", "USER:TUI", ""} {
		if _, err := w.publish.approveGroupPlain(ctx, by, gid, 0, []readmodel.Screen{rpv, epv}); err == nil {
			t.Errorf("%q approved a group", by)
		}
	}
	// ApproveVerifiedGroup is the browser's only.
	for _, by := range []actor.Actor{pubUser, pubAgent, actor.AgentCLI, "user:web2", ""} {
		if _, err := w.publish.ApproveVerifiedGroup(ctx, by, gid, 0, []readmodel.Screen{rpv, epv}, nil); err == nil {
			t.Errorf("%q approved a group verified", by)
		}
	}
	if _, err := w.publish.ApproveVerifiedGroup(ctx, actor.UserWeb, gid, 0, []readmodel.Screen{rpv, epv}, nil); !errors.Is(err, ErrWebProof) {
		t.Errorf("no proof: %v", err)
	}
	if after := w.dumpDB(t); after != before {
		t.Errorf("a refused writer wrote")
	}
}

// A group row the user did not make through Create (an agent with the store's file): a
// group of more items than the limit, or the digest of another, or one of an unknown kind
// is not approved.
func TestAttackApproveGroupForgedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	// A digest of a screen the contents of which differ: the item is changed, not taken.
	w.exec(t, `UPDATE approval_group_items SET digest = '`+strings.Repeat("0", 64)+`' WHERE group_id = '`+gid+`' AND n = 2`)
	before := w.dumpDB(t)
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{rpv, epv}); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("forged digest: %v", err)
	}
	// A group that is not there, a malformed id.
	for _, g := range []string{"grp_aaaaaaaaaaaaaaaaaaaa", "", "x", gid + "x"} {
		if _, err := w.publish.approveGroupPlain(ctx, pubUser, g, 0, []readmodel.Screen{rpv, epv}); err == nil {
			t.Errorf("group %q approved", g)
		}
	}
	// Past the limit.
	many := make([]readmodel.Screen, review.MaxGroupItems+1)
	for i := range many {
		many[i] = epv
	}
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, many); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("too many: %v", err)
	}
	if after := w.dumpDB(t); after != before {
		t.Errorf("a refused approval wrote")
	}
}

// A discarded group approves nothing.
func TestAttackApproveGroupDiscarded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	if err := w.groups().Discard(ctx, pubUser, gid, 0); err != nil {
		t.Fatal(err)
	}
	before := w.dumpDB(t)
	for _, rev := range []int{0, 1} {
		if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, rev, []readmodel.Screen{rpv, epv}); err == nil {
			t.Errorf("a discarded group approved at rev %d", rev)
		}
	}
	if after := w.dumpDB(t); after != before {
		t.Errorf("a refused approval wrote")
	}
	// The edit's proposal went with the group (design-approve.md 3 章).
	if pv, err := w.publish.PrepareEdit(ctx, pubUser, w.change); err == nil && !pv.Unchanged {
		t.Errorf("the edit's proposal is still there after the discard: %+v", pv)
	}
}

// What a group approved and could not send (held, failed) is approved again alone: the
// item points at the new approval, and it is sent. Discarding the stuck one makes it gone.
func TestAttackGroupReapproveAfterHeld(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "Refs: x")
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	if _, err := f.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{f.prepareEdit(t)}); err != nil {
		t.Fatal(err)
	}
	old := f.query1(t, `SELECT approval_id FROM approval_group_items WHERE group_id = ?`, out.GroupID)
	f.exec(t, `UPDATE outbox SET payload = replace(payload, 'Refs: x', 'Refs: y') WHERE kind = 'update_pr'`)
	f.send(t)
	if f.editState(t) != "held" {
		t.Fatalf("state %s", f.editState(t))
	}
	if st := f.screen(t, out.GroupID).Items[0].State; st != string(review.GroupHeld) {
		t.Fatalf("item = %s", st)
	}
	// The user approves it again alone (GitHub's body is read again).
	pv, err := f.publish.PrepareEdit(ctx, pubUser, f.change)
	if err != nil {
		t.Fatalf("prepare edit: %v", err)
	}
	ops, err := f.publish.ApproveEdit(ctx, pubUser, pv)
	if err != nil {
		t.Fatalf("approve again: %v", err)
	}
	got := f.query1(t, `SELECT approval_id FROM approval_group_items WHERE group_id = ?`, out.GroupID)
	if got != ops[0].ApprovalID || got == old {
		t.Errorf("item approval = %s, old %s, new %s", got, old, ops[0].ApprovalID)
	}
	if st := f.screen(t, out.GroupID).Items[0].State; st != string(review.GroupSending) {
		t.Errorf("item after approving again = %s", st)
	}
	f.send(t)
	if st := f.screen(t, out.GroupID).Items[0].State; st != string(review.GroupSent) {
		t.Errorf("item after the send = %s (ops %s)", st, f.rows(t))
	}
}

// A stuck approval of a group discarded by the user: the item is gone and the group is
// not listed.
func TestAttackGroupItemGoneAfterDiscard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "Refs: x")
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	if _, err := f.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{f.prepareEdit(t)}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE outbox SET payload = replace(payload, 'Refs: x', 'Refs: y') WHERE kind = 'update_pr'`)
	f.send(t)
	if err := f.publish.Discard(ctx, pubUser, f.change); err != nil {
		t.Fatalf("discard: %v", err)
	}
	s := f.screen(t, out.GroupID)
	if s.Items[0].State != string(review.GroupGone) {
		t.Errorf("item = %s", s.Items[0].State)
	}
}
