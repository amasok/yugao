package app

import (
	"context"

	"github.com/amasok/yugao/internal/readmodel"
)

// reviewsTUIRepo is the entry point of the TUI opened in a repository: its minute is its
// own, not the dashboard's nor an agent's.
const reviewsTUIRepo = "tui-repo"

// NewRepoReviews reads the other people's open pull requests of the one repository repo
// (its owner/name, and its key and name as the view shows them) for the TUI opened in it
// (openspec/changes/archive/2026-12-15-cross-repo-first design-inrepo.md 3 章): through gate, at most once a
// minute for it across processes, not while GitHub's pause or low points last, with the
// same queries as the cross-repo view reading it alone. What it reads is kept nowhere.
func NewRepoReviews(repo RegisteredRepo, others OthersPRs, gate OthersGate, clock Clock) StatusReviewsReader {
	return ReviewsReaderFunc(func(ctx context.Context) (readmodel.Others, error) {
		o, _, err := gatedRead(ctx, gatedReading{entry: reviewsTUIRepo, repos: []RegisteredRepo{repo}, others: others, gate: gate, clock: clock})
		return o, err
	})
}
