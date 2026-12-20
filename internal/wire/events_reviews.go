package wire

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/workspace"
)

// GitHub's news of `yugao events --follow --reviews` (#197,
// openspec/changes/archive/2026-12-17-external-tools design-reviews.md): the reading of `status --reviews`
// (status_reviews.go) as it is built there, the same gap's file and count of queries. Kept
// apart from events.go, which reaches nothing but the stores.

// OpenEventsReviews is the watch of GitHub's news of where dir is, decided as OpenStatus
// decides it, every interval.
func OpenEventsReviews(ctx context.Context, dir string, interval time.Duration, opts ...Option) (*app.ReviewsWatch, error) {
	o := newOptions(opts)
	place, err := Locate(ctx, dir, opts...)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		registry, err := o.registry()
		if err != nil {
			return nil, err
		}
		book := workspace.NewBook(registry, nil)
		return app.NewReviewsWatch(registryReviews(o, book), interval, app.SystemClock{}), nil
	}
	loc, err := gitrepo.Locate(ctx, o.env, place.Folder)
	if err != nil {
		return nil, err
	}
	if loc.Bare {
		return nil, gitrepo.ErrBare
	}
	if err := checkOwnTree(ctx, o.env, place.Folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	rr, err := repoReviews(o, loc.Common, loc.Top)
	if err != nil {
		return nil, err
	}
	return app.NewReviewsWatch(rr, interval, app.SystemClock{}), nil
}
