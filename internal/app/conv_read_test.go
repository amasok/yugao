package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// ReadConversation is the user's only (the TUI's: not an agent's, not the browser's), moves
// forward only, and the overview shows the marks: unread, the wait and where the user read
// (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.1・11.2).
func TestReadConversation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "見て"}); err != nil {
		t.Fatal(err)
	}
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Unread != 0 || ov.AwaitingSince == nil || !ov.ReadAt.IsZero() {
		t.Fatalf("after the user's say: unread %d awaiting %v read %v", ov.Unread, ov.AwaitingSince, ov.ReadAt)
	}
	m, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "見ました"})
	if err != nil {
		t.Fatal(err)
	}
	ov, err = f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Unread != 1 || ov.AwaitingSince != nil {
		t.Fatalf("after the agent's say: unread %d awaiting %v", ov.Unread, ov.AwaitingSince)
	}
	for by, want := range map[actor.Actor]error{pubMCP: actor.ErrUserOnly, pubAgent: actor.ErrUserOnly,
		actor.UserWeb: actor.ErrTUIOnly, "nobody": actor.ErrUserOnly} {
		if _, err := f.review.ReadConversation(ctx, by, f.change, m.CreatedAt); !errors.Is(err, want) {
			t.Errorf("%s marked it read: %v", by, err)
		}
	}
	if _, err := f.review.ReadConversation(ctx, pubUser, f.change, time.Time{}); err == nil {
		t.Error("a zero time was taken")
	}
	if moved, err := f.review.ReadConversation(ctx, pubUser, f.change, m.CreatedAt); err != nil || !moved {
		t.Fatalf("read: %v %v", moved, err)
	}
	if moved, err := f.review.ReadConversation(ctx, pubUser, f.change, m.CreatedAt.Add(-time.Second)); err != nil || moved {
		t.Fatalf("read back: %v %v", moved, err)
	}
	ov, err = f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Unread != 0 || !ov.ReadAt.Equal(m.CreatedAt) {
		t.Errorf("after reading: unread %d read %v (want %v)", ov.Unread, ov.ReadAt, m.CreatedAt)
	}
}
