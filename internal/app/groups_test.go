package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// An agent's groups of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups design-store.md
// 2・3 章, design-approve.md 1・3 章) on the real store and the hub's fake GitHub.

// groups are the groups on f's store, git and clock.
func (f *sendFix) groups() *Groups { return NewGroups(testStore{f.st}, f.hgit, f.clock) }

// digest is change f.change's contents' digest of kind.
func (f *sendFix) digest(t *testing.T, kind string) string {
	t.Helper()
	var d string
	err := testStore{f.st}.View(context.Background(), func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(f.change))
		if err != nil {
			return err
		}
		d, err = GroupDigest(context.Background(), tx, f.hgit, c, kind)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// groupOne makes a group of change f.change's screen kind as by.
func (f *sendFix) groupOne(t *testing.T, kind, label string) readmodel.GroupCreated {
	t.Helper()
	out, err := f.review.WithGroups(f.groups()).GroupApprovals(context.Background(), pubAgent,
		GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: kind, Label: label}}, Reason: "why‮"})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	return out
}

func (f *sendFix) screen(t *testing.T, id string) readmodel.GroupScreen {
	t.Helper()
	s, err := f.groups().Screen(context.Background(), id)
	if err != nil {
		t.Fatalf("screen: %v", err)
	}
	return s
}

// The digest of edit_pr: the same contents give the same digest; each material changes it;
// the time, a sync of GitHub and the viewer alone do not.
func TestGroupDigestEdit(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	d0 := f.digest(t, readmodel.ScreenEdit)
	if d0 != f.digest(t, readmodel.ScreenEdit) || len(d0) != 64 {
		t.Fatalf("digest %q not stable", d0)
	}
	f.clock.add(time.Hour)
	f.remote.setViewer("U_2", "someone")
	f.syncPR(t)
	if d := f.digest(t, readmodel.ScreenEdit); d != d0 {
		t.Errorf("the time, the viewer or a sync changed the digest")
	}
	f.propose(t, pubAgent, ptr("newer title"), nil)
	d1 := f.digest(t, readmodel.ScreenEdit)
	if d1 == d0 {
		t.Errorf("the title proposed did not change the digest")
	}
	f.propose(t, pubAgent, ptr("newer title"), ptr("a body"))
	d2 := f.digest(t, readmodel.ScreenEdit)
	if d2 == d1 {
		t.Errorf("the body proposed did not change the digest")
	}
	f.git.commit("feat/x", "three")
	if d := f.digest(t, readmodel.ScreenEdit); d == d2 {
		t.Errorf("the head branch moved and the digest stayed")
	}
	// Another kind is another digest.
	if f.digest(t, readmodel.ScreenMerge) == f.digest(t, readmodel.ScreenEdit) {
		t.Errorf("merge_pr and edit_pr have one digest")
	}
}

// publish_pr's digest: the change's title and body and the reviewers proposed.
func TestGroupDigestPublish(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	d0 := f.digest(t, readmodel.ScreenPublish)
	if _, err := f.review.UpdateDescription(context.Background(), pubAgent, "", f.change, ptr("another"), nil); err != nil {
		t.Fatal(err)
	}
	d1 := f.digest(t, readmodel.ScreenPublish)
	if d1 == d0 {
		t.Errorf("the title did not change the digest")
	}
	if _, err := f.review.ProposeReviewers(context.Background(), pubAgent, f.change, []string{"octocat"}); err != nil {
		t.Fatal(err)
	}
	if d := f.digest(t, readmodel.ScreenPublish); d == d1 {
		t.Errorf("the reviewers proposed did not change the digest")
	}
}

// A group is made of a screen that opens, its rationale kept in its visible form; the
// same contents may not wait in a second group; the screen judges it waiting.
func TestGroupCreate(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "req-7")
	if !review.ValidGroupID(out.GroupID) || !out.ReasonKept || len(out.Items) != 1 || out.Items[0].Group != "req-7" ||
		out.Items[0].N != 1 || out.Items[0].ChangeID != f.change {
		t.Fatalf("created = %+v", out)
	}
	if r := f.query1(t, `SELECT reason FROM approval_groups`); r != "why⟨U+202E⟩" {
		t.Errorf("reason stored %q", r)
	}
	_, err := f.review.GroupApprovals(context.Background(), pubAgent,
		GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
	if !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), out.GroupID) {
		t.Errorf("the same contents again: %v", err)
	}
	s := f.screen(t, out.GroupID)
	if len(s.Items) != 1 || s.Items[0].State != string(review.GroupWaiting) || len(s.Approvable) != 1 || s.Rev != 0 {
		t.Errorf("screen = %+v", s)
	}
	// The contents changed: changed, not approvable; a group of the new contents may be made.
	f.propose(t, pubAgent, ptr("newer title"), nil)
	s = f.screen(t, out.GroupID)
	if s.Items[0].State != string(review.GroupChanged) || len(s.Approvable) != 0 {
		t.Errorf("screen after the change = %+v", s)
	}
	f.groupOne(t, readmodel.ScreenEdit, "")
}

// The input's form is refused, naming the field, and nothing is written; a screen that
// does not open is refused too; the user may not make a group.
func TestGroupCreateRefused(t *testing.T) {
	t.Parallel()
	f := editable(t)
	rv := f.review.WithGroups(f.groups())
	item := review.GroupItemIn{Change: f.change, Kind: readmodel.ScreenEdit}
	many := make([]review.GroupItemIn, review.MaxGroupItems+1)
	for name, c := range map[string]struct {
		in    GroupInput
		field string
	}{
		"none":        {GroupInput{}, "items"},
		"too many":    {GroupInput{Items: many}, "items"},
		"kind":        {GroupInput{Items: []review.GroupItemIn{item, {Change: f.change, Kind: "push"}}}, "items[1].kind"},
		"label":       {GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit, Label: "a b"}}}, "items[0].group"},
		"reason":      {GroupInput{Items: []review.GroupItemIn{item}, Reason: "a\x1bb"}, "reason"},
		"twice":       {GroupInput{Items: []review.GroupItemIn{item, {Change: f.change, Kind: readmodel.ScreenMerge}}}, "items[1].change"},
		"no change":   {GroupInput{Items: []review.GroupItemIn{{Change: "chg_nope", Kind: readmodel.ScreenEdit}}}, "items[0].change"},
		"not opening": {GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenPublish}}}, "items[0].kind"},
	} {
		_, err := rv.GroupApprovals(context.Background(), pubAgent, c.in)
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != c.field {
			t.Errorf("%s: %v, want the field %s", name, err, c.field)
		}
	}
	if _, err := rv.GroupApprovals(context.Background(), pubUser, GroupInput{Items: []review.GroupItemIn{item}}); !errors.Is(err, actor.ErrAgentOnly) {
		t.Errorf("the user made a group: %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "0" {
		t.Errorf("%s groups written", n)
	}
}

// Excluding and restoring take the items of the same label and move the rev; a rev that
// is not the group's does nothing; an agent may not.
func TestGroupExcludeRestore(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	ctx := context.Background()
	f.git.setBranch("feat/y", f.git.oid("main"))
	f.git.commit("feat/y", "y")
	other, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Title: "y", Body: "y"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := f.review.WithGroups(f.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenEdit, Label: "a"}, {Change: string(other.ID), Kind: readmodel.ScreenPublish, Label: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	g := f.groups()
	if err := g.Exclude(ctx, pubAgent, out.GroupID, 0, 1); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent excluded: %v", err)
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 0, 1); err != nil {
		t.Fatal(err)
	}
	s := f.screen(t, out.GroupID)
	for _, it := range s.Items {
		if it.State != string(review.GroupExcluded) {
			t.Errorf("item %d is %s", it.N, it.State)
		}
	}
	if s.Rev != 1 {
		t.Errorf("rev %d", s.Rev)
	}
	if err := g.Restore(ctx, pubUser, out.GroupID, 0, 1); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("an old rev: %v", err)
	}
	if err := g.Restore(ctx, actor.UserWeb, out.GroupID, 1, 1); err != nil {
		t.Fatal(err)
	}
	if s := f.screen(t, out.GroupID); s.Items[0].State != string(review.GroupWaiting) || s.Rev != 2 {
		t.Errorf("restored: %+v", s)
	}
	if err := g.Exclude(ctx, pubUser, out.GroupID, 2, 9); err == nil {
		t.Errorf("item 9 excluded")
	}
}

// Discarding throws away the proposals of the items that wait, and only those: a proposal
// replaced since stays. A rev that is not the group's does nothing.
func TestGroupDiscard(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	out := f.groupOne(t, readmodel.ScreenEdit, "")
	g := f.groups()
	ctx := context.Background()
	if err := g.Discard(ctx, pubAgent, out.GroupID, 0); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent discarded: %v", err)
	}
	if err := g.Discard(ctx, pubUser, out.GroupID, 1); !errors.Is(err, review.ErrGroupChanged) {
		t.Errorf("an old rev: %v", err)
	}
	if f.proposals(t) != "1" {
		t.Fatal("the proposal went with a refused discard")
	}
	if err := g.Discard(ctx, pubUser, out.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	if f.proposals(t) != "0" {
		t.Errorf("the waiting proposal stays")
	}
	if f.query1(t, `SELECT count(*) FROM approval_groups WHERE discarded_at IS NOT NULL AND discarded_by = 'user:tui'`) != "1" {
		t.Errorf("the group is not discarded")
	}
	// A proposal changed since the group was made is not thrown away.
	f.propose(t, pubAgent, ptr("one"), nil)
	out = f.groupOne(t, readmodel.ScreenEdit, "")
	f.propose(t, pubAgent, ptr("two"), nil)
	if err := g.Discard(ctx, pubUser, out.GroupID, 0); err != nil {
		t.Fatal(err)
	}
	if f.proposals(t) != "1" {
		t.Errorf("the changed proposal was thrown away")
	}
}

// review_pr's proposal put again with the same values is another proposal: when it was
// put decides whether the screen uses it (proposalView's SentAfter), so the digest moves.
func TestGroupDigestReviewProposedAgain(t *testing.T) {
	t.Parallel()
	w, id, _ := drafted(t)
	w.change = id
	in := ProposeReviewInput{Event: review.EventRequestChanges, Reason: "r"}
	w.propose(t, id, in)
	d0 := w.digest(t, readmodel.ScreenReview)
	w.clock.add(time.Minute)
	w.propose(t, id, in)
	if w.digest(t, readmodel.ScreenReview) == d0 {
		t.Errorf("the proposal put again kept the digest")
	}
}
