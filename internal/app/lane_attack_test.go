package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// Attacks on the lane of an approval waiting (#221, openspec/changes/archive/2026-12-19-approval-lane
// design.md 4.2, 6, 9 章 の 2・3・4).

var badLanes = []review.Lane{"a b", "-x", "_x", ".", "..", "a/b", " prj", "prj ", "prj\n", "\x1b[31m", "ｐｒｊ",
	"é", review.Lane(strings.Repeat("a", 65)), "a\x00b"}

// snapshot is what a refused call must leave as it was.
func (f *sendFix) snapshot(t *testing.T) string {
	t.Helper()
	var parts []string
	for _, q := range []string{
		`SELECT count(*) FROM events`,
		`SELECT count(*) FROM pr_edits`,
		`SELECT count(*) FROM approval_groups`,
		`SELECT count(*) FROM approval_group_items`,
		`SELECT group_concat(lane || '|' || title || '|' || turn) FROM changes`,
	} {
		parts = append(parts, f.query1(t, q))
	}
	return strings.Join(parts, ";")
}

// A lane not of its form is refused by every writing use case before anything is written,
// as the argument "lane".
func TestAttackBadLaneWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	rv := f.review.WithGroups(f.groups())
	title := "新しい題"
	before := f.snapshot(t)
	for _, bad := range badLanes {
		calls := map[string]func() error{
			"UpdateDescription": func() error { _, err := rv.UpdateDescription(ctx, pubAgent, bad, f.change, &title, nil); return err },
			"ProposeReview": func() error {
				_, err := rv.ProposeReview(ctx, pubAgent, bad, f.change, ProposeReviewInput{Event: "COMMENT", Reason: "r"})
				return err
			},
			"RequestReview": func() error { _, _, err := rv.RequestReview(ctx, pubAgent, bad, f.change, "m"); return err },
			"GroupApprovals": func() error {
				_, err := rv.GroupApprovals(ctx, pubAgent, GroupInput{Lane: bad, Reason: "x",
					Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
				return err
			},
		}
		for name, fn := range calls {
			err := fn()
			var ie *InputError
			if !errors.As(err, &ie) || ie.Field != "lane" || !errors.Is(err, review.ErrBadLane) {
				t.Errorf("%s(%q): %v", name, bad, err)
			}
		}
		if got := f.snapshot(t); got != before {
			t.Fatalf("%q changed the store:\nbefore %s\nafter  %s", bad, before, got)
		}
	}
}

// approvalQueued with a lane not of its form is ErrBadLane and the transaction writes no
// event; the user's call over an agent's lane keeps it, and an agent's over a user's takes it.
func TestAttackApprovalQueuedBadLaneRollsBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	id := review.ChangeID(f.change)
	before := f.snapshot(t)
	for _, bad := range badLanes {
		err := f.st.Update(ctx, func(tx *store.Tx) error {
			return approvalQueued(tx, pubMCP, bad, time.Now(), id, review.EventPublishPR)
		})
		if !errors.Is(err, review.ErrBadLane) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if got := f.snapshot(t); got != before {
		t.Errorf("a bad lane wrote:\nbefore %s\nafter  %s", before, got)
	}
}

// The lane is not in what is approved: the digests of the screens are the same whatever
// lane the change or the group has (design.md 9 章 の 4).
func TestAttackLaneIsNotInTheDigest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	body := review.CanonBody(f.ghBody()) + "\nlane"
	f.propose(t, pubAgent, nil, &body)
	setLane := func(l review.Lane) {
		t.Helper()
		f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), l) })
	}
	setLane("")
	want := f.digest(t, readmodel.ScreenEdit)
	for _, l := range []review.Lane{"prj-a", "prj-b", "PRJ-A", review.Lane(strings.Repeat("z", 64))} {
		setLane(l)
		if got := f.digest(t, readmodel.ScreenEdit); got != want {
			t.Errorf("lane %q changed the digest of edit_pr", l)
		}
	}
	// A group of a lane puts the lane on the group only: the change's lane and the digest
	// of the screen stay (design.md 4.2).
	setLane("prj-x")
	out, err := f.review.WithGroups(f.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Lane: "prj-a", Reason: "x",
		Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenEdit}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.digest(t, readmodel.ScreenEdit); got != want {
		t.Errorf("a group's lane changed the digest")
	}
	if got := f.query1(t, `SELECT lane FROM approval_groups WHERE id = ?`, out.GroupID); got != "prj-a" {
		t.Errorf("the group's lane: %q", got)
	}
	if got := f.query1(t, `SELECT lane FROM changes WHERE id = ?`, f.change); got != "prj-x" {
		t.Errorf("a group changed the change's lane: %q", got)
	}
}

// Taking the turn back does not go through approvalQueued: the lane stays as it was.
func TestAttackTakeBackKeepsTheLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	f.handAgain(t)
	if _, _, err := f.review.RequestReview(ctx, pubMCP, "prj-a", f.change, "直しました"); err != nil {
		t.Fatal(err)
	}
	if err := f.review.TakeBack(ctx, pubUser, f.change); err != nil && !errors.Is(err, review.ErrUserTurn) {
		t.Fatal(err)
	}
	if f.lane(t) != "prj-a" {
		t.Errorf("after TakeBack: %q", f.lane(t))
	}
	// A request with no lane after it keeps it too.
	f.handAgain(t)
	if _, _, err := f.review.RequestReview(ctx, pubMCP, "", f.change, "もう一度"); err != nil {
		t.Fatal(err)
	}
	if f.lane(t) != "prj-a" {
		t.Errorf("after a request without a lane: %q", f.lane(t))
	}
}
