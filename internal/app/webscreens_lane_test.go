package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A web screen carries its change's lane (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md
// 3.1): the page narrows and shows by it.
func TestWebScreensCarryTheChangeLane(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	lanes := func() []review.Lane {
		t.Helper()
		set, err := f.publish.WebScreens(context.Background(), actor.UserWeb)
		if err != nil {
			t.Fatal(err)
		}
		var out []review.Lane
		for _, s := range set.Screens {
			out = append(out, s.Lane)
		}
		return out
	}
	got := lanes()
	if len(got) == 0 {
		t.Fatal("no screen")
	}
	for _, l := range got {
		if l != "" {
			t.Errorf("no lane yet: %q", l)
		}
	}
	f.updateStore(t, func(tx Tx) error { return tx.SetChangeLane(review.ChangeID(f.change), "prj-a") })
	for _, l := range lanes() {
		if l != "prj-a" {
			t.Errorf("lane = %q, want prj-a", l)
		}
	}
}
