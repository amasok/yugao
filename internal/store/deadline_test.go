//go:build !windows

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The deadline of a reading of the cross-repo view, on a clock the test holds (#149):
// the build asks for CrossTimeout, makes it with the machine's clock, and a deadline that
// passed ends the reading in ErrTimeout with the connection still usable.
func TestCrossSummaryDeadline(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, change+`('c1','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','1','1')`)

	// What the build asks for: CrossTimeout, from OpenReadOnly's own opening.
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var asked []time.Duration
	r.o.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		asked = append(asked, d)
		return context.WithCancel(ctx)
	}
	if s, err := r.CrossSummary(bg); err != nil || len(s.Changes) != 1 {
		t.Fatalf("held deadline: %d changes, %v", len(s.Changes), err)
	}
	if len(asked) != 1 || asked[0] != CrossTimeout {
		t.Fatalf("deadlines asked = %v, want [%v]", asked, CrossTimeout)
	}

	// With no hook, the deadline is the machine's clock CrossTimeout from now.
	before := time.Now()
	ctx, cancel := osOpening().withDeadline(bg, CrossTimeout)
	after := time.Now()
	dl, ok := ctx.Deadline()
	cancel()
	if !ok || dl.Before(before.Add(CrossTimeout)) || dl.After(after.Add(CrossTimeout)) {
		t.Errorf("deadline = %v (%v), want CrossTimeout after %v", dl, ok, before)
	}

	// The deadline passed: ErrTimeout, nothing read, and the connection is still usable.
	r.o.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		return context.WithDeadline(ctx, time.Now().Add(-time.Nanosecond))
	}
	s, err := r.CrossSummary(bg)
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("a passed deadline: err = %v, want ErrTimeout", err)
	}
	if len(s.Changes) != 0 || s.Linked != nil {
		t.Errorf("a passed deadline read %+v", s)
	}
	if v, err := r.Version(bg); err != nil || v != len(migrations) {
		t.Errorf("after a time out: version %d, %v", v, err)
	}
	r.o.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		return context.WithCancel(ctx)
	}
	if s, err := r.CrossSummary(bg); err != nil || len(s.Changes) != 1 {
		t.Errorf("after a time out: %d changes, %v", len(s.Changes), err)
	}
}
