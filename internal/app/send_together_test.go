package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What an agent asked for together in the list of what to send (openspec/changes/archive/2026-12-26-send-all
// design-approve.md 5 章), on the hub's fake GitHub and the real store.

// asked2 is a group of two changes: [1] review_pr of another person's (id), [2] edit_pr of
// the user's own. Everything was seen.
func asked2(t *testing.T, label string) (w *theirsFix, id, gid string) {
	t.Helper()
	w, id, _ = drafted(t)
	w.published(t)
	w.syncPR(t)
	w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
	out, err := w.review.WithGroups(w.groups()).GroupApprovals(context.Background(), pubAgent, GroupInput{Reason: "both, please",
		Items: []review.GroupItemIn{{Change: id, Kind: readmodel.ScreenReview, Label: label}, {Change: w.change, Kind: readmodel.ScreenEdit, Label: label}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	w.seeAll(t, id)
	w.seeAll(t, w.change)
	return w, id, out.GroupID
}

func (f *sendFix) sendTogether(t *testing.T, change, group string) readmodel.SendTogether {
	t.Helper()
	got, err := f.publish.SendTogether(context.Background(), pubUser, change, group)
	if err != nil {
		t.Fatalf("the lists: %v", err)
	}
	return got
}

// togetherRows writes the rows of each list (listRows).
func togetherRows(s readmodel.SendTogether) string {
	var out []string
	for _, l := range s.Lists {
		out = append(out, listRows(l))
	}
	return strings.Join(out, " | ")
}

func togetherSelection(s readmodel.SendTogether) SendSelection {
	sel := SendSelection{GroupID: s.Group.ID, GroupRev: s.Group.Rev}
	for _, l := range s.Lists {
		sel.Screens = append(sel.Screens, l.Screens()...)
	}
	return sel
}

// Opened at either change, both are listed in the group's order, with the reason. Of the
// other change only what was asked for is in: its other drafts wait to be put in.
func TestSendTogetherEitherWay(t *testing.T) {
	t.Parallel()
	w, id, gid := asked2(t, "")
	w.copyArts(t)
	w.proposeArt(t, pubAgent, "plan", "# plan")
	w.seeAll(t, w.change)
	for _, from := range []string{id, w.change} {
		got := w.sendTogether(t, from, "")
		if got.Group == nil || got.Group.ID != gid || got.Group.Rationale.String() != "both, please" || len(got.Lists) != 2 ||
			got.Lists[0].ChangeID != id || got.Lists[1].ChangeID != w.change {
			t.Fatalf("from %s: %+v", from, got)
		}
		art := rowOf(t, got.Lists[1], readmodel.SendRowArtifact)
		if mine := from == w.change; art.Picked != mine || art.Unasked == mine {
			t.Errorf("from %s: the artifact nobody asked for: picked %v, unasked %v", from, art.Picked, art.Unasked)
		}
		if e := rowOf(t, got.Lists[1], readmodel.SendRowEdit); !e.Picked {
			t.Errorf("from %s: the rewrite asked for is out: %s", from, togetherRows(got))
		}
	}
	// One y from the other change: the artifact stays proposed.
	ops, err := w.publish.ApproveAll(context.Background(), pubUser, togetherSelection(w.sendTogether(t, id, "")))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.Artifact != nil {
			t.Errorf("queued unasked: %+v", o)
		}
	}
}

// One of the two is approved: it alone is queued, its item is marked, and the other waits in
// the group, listed with the group's id though the first is approved.
func TestSendTogetherAPart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, gid := asked2(t, "")
	got := w.sendTogether(t, id, "")
	sel := togetherSelection(got)
	sel.Screens = got.Lists[1].Screens()
	ops, err := w.publish.ApproveAll(ctx, pubUser, sel)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ops {
		if o.ChangeID != w.change {
			t.Errorf("an operation of %s", o.ChangeID)
		}
	}
	if n := w.countRows(t, `SELECT count(*) FROM outbox WHERE change_id = ?`, id); n != 0 {
		t.Errorf("%d operations of the other change", n)
	}
	if got := w.approvedItems(t, gid); got != "1:- 2:"+ops[0].ApprovalID {
		t.Errorf("items %q", got)
	}
	// The approved one is on its way: with the group both stay on show.
	after := w.sendTogether(t, w.change, gid)
	if after.Group == nil || len(after.Lists) != 2 || !after.Lists[1].Sending.Active || len(after.Lists[0].Rows) == 0 {
		t.Errorf("after: %+v", after)
	}
	// The other is approved next, at the group's rev now; at the one before it is refused.
	if _, err := w.publish.ApproveAll(ctx, pubUser, SendSelection{Screens: got.Lists[0].Screens(), GroupID: gid}); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("at the rev before: %v", err)
	}
	if _, err := w.publish.ApproveAll(ctx, pubUser, SendSelection{Screens: after.Lists[0].Screens(), GroupID: gid, GroupRev: after.Group.Rev}); err != nil {
		t.Errorf("the rest: %v", err)
	}
}

// Of items asked for together, one with nothing that goes puts the other out; ApproveAll
// refuses one without the other whatever the list says.
func TestSendTogetherLabel(t *testing.T) {
	t.Parallel()
	w, id, gid := asked2(t, "pair")
	got := w.sendTogether(t, id, "")
	if s := togetherSelection(got); len(s.Screens) != 2 {
		t.Fatalf("both seen: %s", togetherRows(got))
	}
	w.sendFix.propose(t, pubAgent, ptr("another title"), nil) // not seen as it is now
	got = w.sendTogether(t, id, "")
	if s := togetherSelection(got); len(s.Screens) != 0 {
		t.Errorf("one was not seen: %s", togetherRows(got))
	}
	pv := w.reviewPicked(t, id)
	_, err := w.publish.ApproveAll(context.Background(), pubUser, SendSelection{Screens: []readmodel.Screen{pv}, GroupID: gid, GroupRev: got.Group.Rev})
	if !errors.Is(err, ErrLabelSplit) {
		t.Errorf("one of the two: %v", err)
	}
	if n := w.countRows(t, `SELECT count(*) FROM outbox WHERE state != 'done'`); n != 0 {
		t.Errorf("%d operations", n)
	}
}

// A merge asked for with others is approved by itself in the TUI, and its item is marked; the
// list has no row of it, and ApproveAll takes none.
func TestSendTogetherMerge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := mergeable(t)
	pv := f.prepareMerge(t)
	out := f.groupOne(t, readmodel.ScreenMerge, "ship")
	got := f.sendTogether(t, f.change, "")
	if got.Group == nil || got.Group.ID != out.GroupID || len(got.Lists[0].Screens()) != 0 {
		t.Fatalf("the list: %+v", got)
	}
	if _, err := f.publish.ApproveAll(ctx, pubUser, SendSelection{Screens: []readmodel.Screen{pv}, GroupID: out.GroupID}); err == nil {
		t.Error("ApproveAll took a merge")
	}
	ops, err := f.publish.ApproveMerge(ctx, pubUser, pv)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.approvedItems(t, out.GroupID); got != "1:"+ops[0].ApprovalID || f.groupRev(t, out.GroupID) != "1" {
		t.Errorf("items %q, rev %s", got, f.groupRev(t, out.GroupID))
	}
}

// What waits in another group is shown, and not picked: the groups are approved one by one.
func TestSendTogetherAnotherGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allSeenThree(t)
	gs := f.review.WithGroups(f.groups())
	for _, k := range []string{readmodel.ScreenRespond, readmodel.ScreenEdit} {
		if _, err := gs.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: k}}}); err != nil {
			t.Fatal(err)
		}
		f.clock.add(time.Second)
	}
	for range 2 {
		got := f.sendTogether(t, f.change, "")
		if got.Group == nil {
			t.Fatalf("no group: %s", togetherRows(got))
		}
		asked := got.Asked(got.Lists[0]).Kind
		for _, r := range got.Lists[0].Rows {
			if k := got.Lists[0].Kind(r); k != "" && (k != asked) != errors.Is(r.Why, ErrOtherGroup) {
				t.Errorf("asked for %s: row %s of %s: %v", asked, r.Key, k, r.Why)
			}
		}
		if _, err := f.publish.ApproveAll(ctx, pubUser, togetherSelection(got)); err != nil {
			t.Fatalf("%s: %v", asked, err)
		}
		f.send(t)
	}
	if got := f.sendTogether(t, f.change, ""); got.Group != nil || got.Lists[0].Group != "" {
		t.Errorf("a group is left: %+v", got)
	}
}

// A discarded group leaves the change on its own.
func TestSendTogetherDiscarded(t *testing.T) {
	t.Parallel()
	w, id, gid := asked2(t, "")
	if err := w.groups().Discard(context.Background(), pubUser, gid, 0); err != nil {
		t.Fatal(err)
	}
	got := w.sendTogether(t, id, gid)
	if got.Group != nil || len(got.Lists) != 1 || got.Lists[0].ChangeID != id {
		t.Errorf("discarded: %+v", got)
	}
	// (the rewrite was the agent's proposal: thrown away with the group)
	if l := w.listOf(t, w.change); strings.Contains(listRows(l), "edit") {
		t.Errorf("the rewrite stays: %s", listRows(l))
	}
}
