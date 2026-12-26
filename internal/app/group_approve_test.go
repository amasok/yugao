package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Approving an agent's group at once (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-approve.md 2・4 章) and what the user's exclude and restore refuse (3 章).

// grouped2 is a fixture with a group of two items: [1] review_pr of another person's
// change, [2] edit_pr of the user's published change. It gives the fixture, the other
// person's change and the group's id.
func grouped2(t *testing.T) (*theirsFix, string, string) {
	t.Helper()
	w, id, _ := drafted(t)
	w.published(t)
	w.syncPR(t)
	w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
	out, err := w.review.WithGroups(w.groups()).GroupApprovals(context.Background(), pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: id, Kind: readmodel.ScreenReview}, {Change: w.change, Kind: readmodel.ScreenEdit}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	return w, id, out.GroupID
}

// reviewPicked is the review screen of change id with its first line picked (the user's
// choice: picks change what is sent, not the group's contents).
func (w *theirsFix) reviewPicked(t *testing.T, id string) readmodel.ReviewPreview {
	t.Helper()
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	return pv
}

// approvedItems is "n:approval" of the group's items, in order ("-" for none).
func (f *sendFix) approvedItems(t *testing.T, gid string) string {
	t.Helper()
	return f.query1(t, `SELECT group_concat(n || ':' || coalesce(approval_id, '-'), ' ') FROM
  (SELECT n, approval_id FROM approval_group_items WHERE group_id = ? ORDER BY n)`, gid)
}

func (f *sendFix) groupRev(t *testing.T, gid string) string {
	t.Helper()
	return f.query1(t, `SELECT rev FROM approval_groups WHERE id = ?`, gid)
}

// Both items approved in one transaction: their operations queued, the items written with
// their approvals, the rev raised; the screen shows them sending.
func TestApproveGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	ops, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{epv, rpv})
	if err != nil {
		t.Fatalf("approve group: %v", err)
	}
	kinds := map[string]bool{}
	for _, o := range ops {
		kinds[o.ChangeID] = true
	}
	if !kinds[id] || !kinds[w.change] {
		t.Errorf("ops of %v", kinds)
	}
	items := w.approvedItems(t, gid)
	if strings.Contains(items, "-") || w.groupRev(t, gid) != "1" {
		t.Errorf("items %q, rev %s", items, w.groupRev(t, gid))
	}
	s := w.screen(t, gid)
	for _, it := range s.Items {
		if it.State != string(review.GroupSending) {
			t.Errorf("item %d is %s", it.N, it.State)
		}
	}
	if len(s.Approvable) != 0 {
		t.Errorf("still approvable: %v", s.Approvable)
	}
	// Approved again: refused (the rev moved, and nothing is taken).
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{epv, rpv}); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("again: %v", err)
	}
}

// The second item refused: the first is not approved either (all or none).
func TestApproveGroupAllOrNone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	epv.Number = 2 // not the store's: the edit's build refuses it
	before := w.rows(t)
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{rpv, epv}); err == nil || !strings.Contains(err.Error(), "2") {
		t.Fatalf("approved: %v", err)
	}
	if w.rows(t) != before {
		t.Errorf("ops queued: %s", w.rows(t))
	}
	if items := w.approvedItems(t, gid); items != "1:- 2:-" || w.groupRev(t, gid) != "0" {
		t.Errorf("items %q, rev %s", items, w.groupRev(t, gid))
	}
}

// The rev and the set of items: an old rev, one item fewer, one more (of another kind),
// or one twice is refused and approves nothing.
func TestApproveGroupSetAndRev(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv, epv := w.reviewPicked(t, id), w.prepareEdit(t)
	mpv := w.prepareMerge(t)
	for name, tc := range map[string]struct {
		rev      int
		previews []readmodel.Screen
		want     error
	}{
		"rev":   {1, []readmodel.Screen{rpv, epv}, review.ErrGroupChanged},
		"fewer": {0, []readmodel.Screen{rpv}, review.ErrGroupChanged},
		"more":  {0, []readmodel.Screen{rpv, epv, mpv}, review.ErrGroupChanged},
		"twice": {0, []readmodel.Screen{rpv, rpv}, review.ErrGroupChanged},
		"none":  {0, nil, review.ErrGroupNothing},
	} {
		if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, tc.rev, tc.previews); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if items := w.approvedItems(t, gid); items != "1:- 2:-" {
		t.Errorf("items %q", items)
	}
	// Excluded, an item is no longer taken: the group is approved without it.
	if err := w.groups().Exclude(ctx, pubUser, gid, 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 1, []readmodel.Screen{rpv, epv}); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("an excluded item given: %v", err)
	}
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 1, []readmodel.Screen{epv}); err != nil {
		t.Fatalf("without the excluded item: %v", err)
	}
}

// An item whose contents changed is not taken, nor the items of its label.
func TestApproveGroupChangedItem(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.published(t)
	w.syncPR(t)
	w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
	out, err := w.review.WithGroups(w.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: id, Kind: readmodel.ScreenReview, Label: "x"}, {Change: w.change, Kind: readmodel.ScreenEdit, Label: "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	rpv := w.reviewPicked(t, id)
	w.sendFix.propose(t, pubAgent, ptr("newer title"), nil)
	epv := w.prepareEdit(t)
	_, err = w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{rpv, epv})
	if !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("a changed item: %v", err)
	}
	// Its label's other item is held back too: nothing is approvable.
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{rpv}); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("the label's other item: %v", err)
	}
}

// The user's choices on a screen do not take an item out of its group: an edit screen
// whose title the user turned off is still approved with the group.
func TestApproveGroupChoicesStay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := grouped2(t)
	rpv := w.reviewPicked(t, id)
	rpv.SendMode = review.SendModePending
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, gid, 0, []readmodel.Screen{rpv, w.prepareEdit(t)}); err != nil {
		t.Fatalf("with the user's choice: %v", err)
	}
}

// Approving a screen alone while it waits in a group is refused (ErrInGroup, naming the
// group); once excluded, or changed, it is approved alone.
func TestApproveAloneInGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	pv := f.prepareEdit(t)
	if _, err := f.publish.ApproveEdit(ctx, pubUser, pv); !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), out.GroupID) {
		t.Fatalf("alone in a group: %v", err)
	}
	if f.editState(t) != "" {
		t.Errorf("queued: %s", f.editState(t))
	}
	if err := f.groups().Exclude(ctx, pubUser, out.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	f.approveEdit(t)

	g := editable(t)
	g.propose(t, pubAgent, ptr("new title"), nil)
	g.groupOne(t, readmodel.ScreenEdit, "")
	g.propose(t, pubAgent, ptr("newer title"), nil)
	g.approveEdit(t) // changed: not held back
}

// An item whose change has a held approval, and a later item refused: the group's
// transaction rolls back and the held approval is not revoked (the key's revocations are
// made only once every item passed); approved, it is.
func TestApproveGroupRevokesOnlyWhenAllPass(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	w.published(t)
	w.syncPR(t)
	w.proposeAdding(t, pubAgent, "Refs: x")
	w.approveEdit(t)
	held := w.query1(t, `SELECT approval_id FROM outbox WHERE kind = 'update_pr'`)
	w.pubFix.exec(t, `UPDATE outbox SET payload = replace(payload, 'Refs: x', 'Refs: y') WHERE kind = 'update_pr'`)
	w.send(t)
	if w.editState(t) != "held" {
		t.Fatalf("state %s", w.editState(t))
	}
	out, err := w.review.WithGroups(w.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: w.change, Kind: readmodel.ScreenEdit}, {Change: id, Kind: readmodel.ScreenReview}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	epv, rpv := w.prepareEdit(t), w.reviewPicked(t, id)
	bad := rpv
	bad.Number++ // not the link's: the review's build refuses it in the transaction
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{epv, bad}); err == nil {
		t.Fatal("approved")
	}
	if r, _ := w.signer.Revoked(held); r {
		t.Fatal("the held approval was revoked by a group's approval that rolled back")
	}
	if w.editState(t) != "held" {
		t.Errorf("state %s", w.editState(t))
	}
	if _, err := w.publish.approveGroupPlain(ctx, pubUser, out.GroupID, 0, []readmodel.Screen{epv, rpv}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if r, _ := w.signer.Revoked(held); !r {
		t.Error("the held approval was not revoked when the group was approved")
	}
}

// Excluding an excluded item and restoring a restored one do nothing (the rev stays).
func TestGroupExcludeTwiceKeepsRev(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	g := f.groups()
	if err := g.Restore(ctx, pubUser, out.GroupID, 0, 1); err != nil || f.groupRev(t, out.GroupID) != "0" {
		t.Fatalf("restore a restored item: %v, rev %s", err, f.groupRev(t, out.GroupID))
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 1, 1); err != nil || f.groupRev(t, out.GroupID) != "1" {
		t.Fatalf("exclude an excluded item: %v, rev %s", err, f.groupRev(t, out.GroupID))
	}
}

// Restoring an item whose contents wait in another group is refused (ErrInGroup), and so
// is one that would make more than review.MaxLiveGroups groups live (ErrGroupFull); both
// write nothing.
func TestGroupRestoreRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("in another group", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.propose(t, pubAgent, ptr("new title"), nil)
		a := f.groupOne(t, readmodel.ScreenEdit, "")
		g := f.groups()
		if err := g.Exclude(ctx, pubUser, a.GroupID, 0, 1); err != nil {
			t.Fatal(err)
		}
		b := f.groupOne(t, readmodel.ScreenEdit, "")
		err := g.Restore(ctx, pubUser, a.GroupID, 1, 1)
		if !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), b.GroupID) {
			t.Fatalf("restore: %v", err)
		}
		if f.groupRev(t, a.GroupID) != "1" || f.query1(t, `SELECT excluded_at IS NOT NULL FROM approval_group_items WHERE group_id = ?`, a.GroupID) != "1" {
			t.Errorf("the refused restore wrote")
		}
	})
	t.Run("full", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.propose(t, pubAgent, ptr("first"), nil)
		a := f.groupOne(t, readmodel.ScreenEdit, "")
		g := f.groups()
		if err := g.Exclude(ctx, pubUser, a.GroupID, 0, 1); err != nil {
			t.Fatal(err)
		}
		f.fillGroups(t, review.MaxLiveGroups)
		if err := g.Restore(ctx, pubUser, a.GroupID, 1, 1); !errors.Is(err, review.ErrGroupFull) {
			t.Fatalf("restore: %v", err)
		}
		if f.groupRev(t, a.GroupID) != "1" {
			t.Errorf("the refused restore wrote")
		}
	})
}
