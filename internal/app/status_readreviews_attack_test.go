package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Status.ReadReviews and the get_status reading (readReviews) share one bounded reader
// (#215, design 2.5): the get_status behaviour must not have moved.

func TestAttackReadReviewsErrorsPassThrough(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]error{
		"wait":   &WaitError{RetryAfter: 30 * time.Second},
		"limit":  &AgentLimitError{Message: "m", RetryAfter: time.Minute},
		"nogh":   outbox.ErrNoGH,
		"nolog":  outbox.ErrNotLoggedIn,
		"unavl":  &unavailableError{why: "w"},
		"plain":  errors.New("boom"),
		"nocfg":  ErrNoReviewRepo,
		"cancel": context.Canceled,
	} {
		s := &Status{reviewsMax: time.Second}
		s.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { return readmodel.Others{}, want }))
		_, err := s.ReadReviews(context.Background())
		if !errors.Is(err, want) {
			t.Errorf("%s: err = %v", name, err)
		}
		if errors.Is(err, errReviewsTimedOut) {
			t.Errorf("%s: taken as a time out", name)
		}
	}
}

// The reader gets a ctx bounded by reviewsMax, and the call ends at reviewsMax however
// the reader ignores it.
func TestAttackReadReviewsBoundsTheReaderCtx(t *testing.T) {
	t.Parallel()
	s := &Status{reviewsMax: 30 * time.Millisecond}
	var gotDeadline bool
	s.WithReviews(ReviewsReaderFunc(func(ctx context.Context) (readmodel.Others, error) {
		_, gotDeadline = ctx.Deadline()
		return readmodel.Others{}, nil
	}))
	if _, err := s.ReadReviews(context.Background()); err != nil || !gotDeadline {
		t.Fatalf("err %v deadline %v", err, gotDeadline)
	}
	// A reader that never returns and ignores ctx.
	stuck := make(chan struct{})
	defer close(stuck)
	s.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { <-stuck; return readmodel.Others{}, nil }))
	start := time.Now()
	_, err := s.ReadReviews(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Fatalf("stuck: %v after %v", err, time.Since(start))
	}
}

// A caller that is cancelled while the reader is stuck is given back at once (reviewsMax
// is an hour), as a failed reading.
func TestAttackReadReviewsCancelWhileStuck(t *testing.T) {
	t.Parallel()
	s := &Status{reviewsMax: time.Hour}
	reading, stuck := make(chan struct{}), make(chan struct{})
	defer close(stuck)
	s.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) {
		close(reading)
		<-stuck
		return readmodel.Others{}, nil
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.ReadReviews(ctx); done <- err }()
	await.Closed(t, "the reading's start", reading)
	cancel()
	if err := await.Recv(t, "the cancelled reading given back", done); err == nil || reviewsNotRead(err).State != readmodel.ReviewsFailed {
		t.Fatalf("err = %v", err)
	}
}

// get_status's readReviews says what it said before: a time out and a cancelled caller
// are the failed state with the time out's text; another error goes by reviewsNotRead;
// no reader is unavailable.
func TestAttackReadReviewsGetStatusUnchanged(t *testing.T) {
	t.Parallel()
	timeout := readmodel.ReviewsNotRead(readmodel.ReviewsFailed, statusTimeout(), 0)

	s := &Status{reviewsMax: 20 * time.Millisecond}
	if r := <-s.readReviews(context.Background()); r.ok || r.notRead.State != readmodel.ReviewsUnavailable {
		t.Fatalf("no reader: %+v", r)
	}
	stuck := make(chan struct{})
	defer close(stuck)
	s.WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { <-stuck; return readmodel.Others{}, nil }))
	if r := <-s.readReviews(context.Background()); r.ok || r.notRead.State != timeout.State || r.notRead.Reason != timeout.Reason {
		t.Fatalf("time out: %+v want %+v", r.notRead, timeout)
	}
	if r := <-s.readReviews(context.Background()); r.notRead.State != readmodel.ReviewsFailed || r.notRead.Reason != timeout.Reason {
		t.Fatalf("time out text: %+v", r.notRead)
	}
	// Cancelled caller, long reviewsMax.
	s = (&Status{reviewsMax: time.Hour}).WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { <-stuck; return readmodel.Others{}, nil }))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := <-s.readReviews(ctx); r.ok || r.notRead.State != readmodel.ReviewsFailed || r.notRead.Reason != timeout.Reason {
		t.Fatalf("cancelled: %+v", r.notRead)
	}
	// A reader's own deadline error is the same text as the plain one's mapping.
	for _, err := range []error{&WaitError{RetryAfter: 40 * time.Second}, outbox.ErrNoGH, errors.New("boom"), context.DeadlineExceeded} {
		s := (&Status{reviewsMax: time.Second}).WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) { return readmodel.Others{}, err }))
		got := (<-s.readReviews(context.Background())).notRead
		if want := reviewsNotRead(err); got.State != want.State || got.Reason != want.Reason || got.RetryAfterSec != want.RetryAfterSec {
			t.Errorf("%v: %+v want %+v", err, got, want)
		}
	}
	// Success.
	s = (&Status{reviewsMax: time.Second}).WithReviews(ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) {
		return othersOf([]readmodel.OtherPR{otherPR("acme/web", 1, "direct")}, nil, "acme/web"), nil
	}))
	if r := <-s.readReviews(context.Background()); !r.ok || len(r.others.PRs) != 1 {
		t.Fatalf("ok: %+v", r)
	}
}
