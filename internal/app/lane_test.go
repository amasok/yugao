package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// The lane of an approval waiting (#221, openspec/changes/archive/2026-12-19-approval-lane design.md 4.2).

func (f *pubFix) lane(t *testing.T) review.Lane {
	t.Helper()
	var c review.Change
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		c, err = tx.Change(review.ChangeID(f.change))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return c.Lane
}

// handAgain gives the turn to the agent (a thread handed), for another request.
func (f *pubFix) handAgain(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := f.review.TakeBack(ctx, pubUser, f.change); err != nil && !errors.Is(err, review.ErrUserTurn) {
		t.Fatal(err)
	}
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "直して"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
}

// An agent's request puts its lane; one without a lane keeps it; another lane replaces it
// (design.md 9 章 の 1, 案 A).
func TestRequestReviewPutsTheLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	f.handAgain(t)
	c, _, err := f.review.RequestReview(ctx, pubMCP, "prj-a", f.change, "直しました")
	if err != nil {
		t.Fatal(err)
	}
	if c.Lane != "prj-a" || f.lane(t) != "prj-a" {
		t.Fatalf("lane = %q, stored %q", c.Lane, f.lane(t))
	}
	f.handAgain(t)
	if c, _, err = f.review.RequestReview(ctx, pubMCP, "", f.change, "直しました"); err != nil {
		t.Fatal(err)
	}
	if c.Lane != "prj-a" || f.lane(t) != "prj-a" {
		t.Fatalf("without a lane: %q, stored %q", c.Lane, f.lane(t))
	}
	f.handAgain(t)
	if _, _, err = f.review.RequestReview(ctx, pubMCP, "prj-b", f.change, "直しました"); err != nil {
		t.Fatal(err)
	}
	if f.lane(t) != "prj-b" {
		t.Fatalf("another lane: stored %q", f.lane(t))
	}
}

// A lane not of its form is the argument's error, and nothing is written: the turn stays
// the agent's (design.md 9 章 の 2).
func TestRequestReviewRefusesABadLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	f.handAgain(t)
	for _, bad := range []review.Lane{"a b", "-x", "_x", ".", "..", "a/b", " prj", "\x1b[31m", "ｐｒｊ",
		review.Lane(string(make([]byte, 65)))} {
		_, _, err := f.review.RequestReview(ctx, pubMCP, bad, f.change, "直しました")
		var ie *InputError
		if !errors.As(err, &ie) || ie.Field != "lane" || !errors.Is(err, review.ErrBadLane) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
	var c review.Change
	if err := f.st.View(ctx, func(tx *store.Tx) error {
		var err error
		c, err = tx.Change(review.ChangeID(f.change))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if c.Turn != review.TurnAgent || c.Lane != "" {
		t.Errorf("after the refusals: turn %s, lane %q", c.Turn, c.Lane)
	}
}

// The user's call puts its lane only on a change without one; an agent's replaces it
// (design.md 3.4).
func TestApprovalQueuedUserKeepsTheAgentsLane(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	id := review.ChangeID(f.change)
	queue := func(by actor.Actor, lane review.Lane) {
		t.Helper()
		if err := f.st.Update(ctx, func(tx *store.Tx) error {
			return approvalQueued(tx, by, lane, time.Now(), id, review.EventPublishPR)
		}); err != nil {
			t.Fatal(err)
		}
	}
	queue(actor.UserTUI, "tui-a")
	if f.lane(t) != "tui-a" {
		t.Fatalf("the user's on none: %q", f.lane(t))
	}
	queue(pubMCP, "prj-b")
	if f.lane(t) != "prj-b" {
		t.Fatalf("the agent's: %q", f.lane(t))
	}
	queue(actor.UserTUI, "tui-a")
	queue(actor.UserWeb, "")
	if f.lane(t) != "prj-b" {
		t.Fatalf("the user's over the agent's: %q", f.lane(t))
	}
}
