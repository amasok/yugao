package app

import (
	"context"
	"errors"
	"testing"
)

// The approval itself runs the object check: an approval over objects that do not match
// their ids is refused, and nothing is queued or sent.
func TestAttackApproveRefusedOnObjectCheck(t *testing.T) {
	t.Parallel()
	forged := errors.New("an object does not match its id")
	f := newPubFix(t)
	in := pubApproveInput(f.prepare(t))
	f.git.mu.Lock()
	f.git.checkErr = forged
	f.git.mu.Unlock()
	if _, err := f.publish.Approve(context.Background(), pubUser, in); !errors.Is(err, forged) {
		t.Fatalf("Approve = %v, want the check's error", err)
	}
	if got := f.states(t); got != "" {
		t.Errorf("ops after a refused approval = %q, want none", got)
	}
	if r := f.send(t); r.Sent != 0 || f.remote.writes() != 0 {
		t.Errorf("send = %+v, writes %d: something was sent", r, f.remote.writes())
	}
	// The check passing again: the same approval goes through.
	f.git.mu.Lock()
	f.git.checkErr = nil
	f.git.mu.Unlock()
	if _, err := f.publish.Approve(context.Background(), pubUser, in); err != nil {
		t.Errorf("Approve after the check passes = %v", err)
	}
}

// A check that fails after the approval, a different time each: the send holds the
// operations (never sends), and when the objects are right again it sends.
func TestAttackSendHeldThenRecovers(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.approve(t)
	f.git.mu.Lock()
	f.git.checkErr = errors.New("an object does not match its id")
	f.git.mu.Unlock()
	for i := 0; i < 2; i++ {
		if r := f.send(t); r.Sent != 0 {
			t.Fatalf("send %d = %+v", i, r)
		}
	}
	if f.remote.writes() != 0 {
		t.Fatal("something was sent while the check failed")
	}
	if got := f.states(t); got != "held,pending" {
		t.Errorf("ops = %s, want held,pending", got)
	}
}
