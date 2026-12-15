package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The others' pull requests of the TUI opened in a repository (openspec/changes/
// cross-repo-first design-inrepo.md 3 章): its own minute in the gap's file (entry
// tui-repo), shared by its processes, not with the status's.
func TestRepoReviewsOwnMinute(t *testing.T) {
	t.Parallel()
	folders, others, gate, clock := reviewsFixture(RegisteredRepo{Name: "api", GitHub: "acme/api"})
	repo := RegisteredRepo{Key: "/r/api", Name: "api", GitHub: "acme/api"}
	if _, err := NewRepoReviews(repo, others, gate, clock).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Another process within the minute: refused, GitHub not asked.
	var w *WaitError
	if _, err := NewRepoReviews(repo, others, gate, clock).Read(context.Background()); !errors.As(err, &w) || others.calls != 1 {
		t.Fatalf("again: %v, %d calls", err, others.calls)
	}
	// The status's minute is another one.
	if _, err := NewGatedOthers(folders, others, gate, clock).Read(context.Background()); err != nil || others.calls != 2 {
		t.Fatalf("status: %v, %d calls", err, others.calls)
	}
	clock.add(time.Minute)
	if _, err := NewRepoReviews(repo, others, gate, clock).Read(context.Background()); err != nil || others.calls != 3 {
		t.Fatalf("a minute after: %v, %d calls", err, others.calls)
	}
}
