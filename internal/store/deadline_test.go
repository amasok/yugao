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

// The deadline passes in the middle of a reading, its transaction begun (#151): the next
// reading on the same ReadOnly, at once, does not find the connection still in it
// ("cannot start a transaction within a transaction": before, database/sql rolled it back
// on its own goroutine, after the reading returned) nor closed, and one connection is
// open.
func TestCrossSummaryDeadlineMidway(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, change+`('c1','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','1','1')`)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	held := func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		return context.WithCancel(ctx)
	}
	// The readings after a cut one, at once: it and a view read the store, on one
	// connection.
	after := func(t *testing.T, i int) {
		t.Helper()
		r.o.deadline, r.o.checkSchema = held, nil
		s, err := r.CrossSummary(bg)
		if err != nil || len(s.Changes) != 1 {
			t.Fatalf("%d: right after a time out midway: %d changes, %v", i, len(s.Changes), err)
		}
		if err := r.View(bg, func(*ReadTx) error { return nil }); err != nil {
			t.Fatalf("%d: a view after a time out midway: %v", i, err)
		}
		if n := r.db.Stats().OpenConnections; n != 1 {
			t.Fatalf("%d: %d connections open, want 1", i, n)
		}
	}
	forget := func() {
		checkedSchemas.mu.Lock()
		delete(checkedSchemas.m, r.path) // checked again, in the transaction
		checkedSchemas.mu.Unlock()
	}

	// Cut where the schema is checked, in the transaction (no digest kept: the reading is
	// cut before the check ends).
	for i := range 20 {
		var cut context.CancelFunc
		r.o.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
			ctx, cut = context.WithCancel(ctx)
			return ctx, cut
		}
		r.o.checkSchema = func() { cut() }
		forget()
		if _, err := r.CrossSummary(bg); !errors.Is(err, ErrTimeout) {
			t.Fatalf("%d: cut midway: err = %v, want ErrTimeout", i, err)
		}
		after(t, i)
	}

	// Deadlines of the machine's clock a few microseconds long: most pass right after
	// BEGIN, and database/sql rolls back on its own goroutine (before #151, the reading
	// after failed nearly every time).
	cuts := 0
	for i := range 40 {
		d := time.Duration(1+i) * time.Microsecond
		r.o.deadline = func(ctx context.Context, _ time.Duration) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, d)
		}
		forget()
		if _, err := r.CrossSummary(bg); errors.Is(err, ErrTimeout) {
			cuts++
		} else if err != nil {
			t.Fatalf("%d (%v): %v", i, d, err)
		}
		after(t, i)
	}
	if cuts == 0 {
		t.Fatal("no reading was cut")
	}
}

// renew (a rollback that failed) drops the connection, even one left in a transaction,
// and the readings go on with a new one, its limits lowered again: one connection open.
func TestReadOnlyRenew(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, change+`('c1','mine','main','feat/a','o','o','o','user',1,'open','A','agent:cli','1','1')`)
	// (Neither the renewal nor the reading after it ends on the machine's clock, #127.)
	o, renewing := heldDeadline(t), 0
	held := o.deadline
	o.deadline = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
		renewing++
		return held(ctx, d)
	}
	r, err := o.openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := r.c()
	if _, err := old.ExecContext(bg, "BEGIN"); err != nil {
		t.Fatal(err)
	}
	r.renew()
	if renewing != 1 {
		t.Errorf("the renewal asked for %d deadlines, want 1", renewing)
	}
	if r.c() == old {
		t.Fatal("the connection was kept")
	}
	if s, err := r.CrossSummary(bg); err != nil || len(s.Changes) != 1 {
		t.Fatalf("after renew: %d changes, %v", len(s.Changes), err)
	}
	if n := r.db.Stats().OpenConnections; n != 1 {
		t.Fatalf("%d connections open, want 1", n)
	}
	var long string
	if err := r.c().QueryRowContext(bg, "SELECT length(zeroblob(?))", maxValueLength+1).Scan(&long); err == nil {
		t.Error("the new connection reads a value longer than the limit")
	}
}
