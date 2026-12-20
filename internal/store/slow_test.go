//go:build !windows

package store

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"
)

// SlowForTests makes every wait of the stores opened after it n times longer: the write
// lock's (Open's DSN and budget, OpenExisting's DSN), the read-only connection's
// busy_timeout and a reading's deadline; 1 (or less) sets them back (#127). Not parallel:
// the setting is the process's.
func TestSlowForTests(t *testing.T) {
	t.Cleanup(func() { SlowForTests(1) })
	c := gitDir(t, true)
	for _, n := range []int{3, 1, 0} {
		SlowForTests(n)
		k := time.Duration(max(n, 1))
		if d := osOpening().busyWait(); d != busyTimeout*k {
			t.Errorf("n=%d: busyWait = %v", n, d)
		}
		held := osOpening()
		held.busy = 7 * time.Second
		if d := held.busyWait(); d != 7*time.Second {
			t.Errorf("n=%d: a test's own busy became %v", n, d)
		}
		want := "_pragma=busy_timeout(" + strconv.Itoa(int(busyTimeout*k/time.Millisecond)) + ")"
		if !slices.Contains(existingParams(), want) {
			t.Errorf("n=%d: OpenExisting's params %v, want %s", n, existingParams(), want)
		}
		ctx, cancel := osOpening().withDeadline(context.Background(), CrossTimeout)
		dl, _ := ctx.Deadline()
		cancel()
		if left := time.Until(dl); left > CrossTimeout*k || left < CrossTimeout*k-time.Second {
			t.Errorf("n=%d: a reading's deadline is %v away, want %v", n, left, CrossTimeout*k)
		}
		r, err := OpenReadOnly(context.Background(), foundAt(c))
		if err != nil {
			t.Fatal(err)
		}
		var got int
		if err := r.c().QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&got); err != nil || got != int(readBusyWait*k/time.Millisecond) {
			t.Errorf("n=%d: read-only busy_timeout = %d (%v)", n, got, err)
		}
		r.Close()
	}
}
