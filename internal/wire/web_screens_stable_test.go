package wire

import (
	"crypto/sha256"
	"encoding/json"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A screen made again with nothing changed is the same screen (design.md 4.2 の 1: the
// browser's begin compares its JSON and its fingerprint), for the screens of a published
// change too; a change of CI only, which no fingerprint covers, makes it another screen.
func TestWebScreenAgainIsTheSameScreen(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	set, err := f.s.Publish.WebScreens(ctx, web)
	if err != nil {
		t.Fatal(err)
	}
	sum := func(s app.WebScreenIn) [32]byte {
		b, err := json.Marshal(s.Screen)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(b)
	}
	opened := 0
	for _, s := range set.Screens {
		if s.Change != f.change || s.Preview == nil {
			continue
		}
		opened++
		again, err := f.s.Publish.WebScreenAgain(ctx, web, s.Change, s.Kind, app.WebPicks{})
		if err != nil {
			t.Fatal(err)
		}
		if sum(again) != sum(s) || again.LastApproval != s.LastApproval {
			t.Errorf("%s made again differs:\n%+v\n%+v", s.Kind, s.Screen, again.Screen)
		}
		a, err := f.s.Publish.ApprovalDigests(ctx, web, s.Preview)
		if err != nil {
			t.Fatal(err)
		}
		b, err := f.s.Publish.ApprovalDigests(ctx, web, again.Preview)
		if err != nil {
			t.Fatal(err)
		}
		if a != b {
			t.Errorf("%s digests %+v, %+v", s.Kind, a, b)
		}
	}
	var merge app.WebScreenIn
	for _, s := range set.Screens {
		if s.Kind == readmodel.ScreenMerge {
			merge = s
		}
	}
	if merge.Preview == nil {
		t.Fatalf("the merge screen does not open: %+v (%d opened)", merge.Screen, opened)
	}
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.ChecksState = "PENDING" })
	again, err := f.s.Publish.WebScreenAgain(ctx, web, merge.Change, readmodel.ScreenMerge, app.WebPicks{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Preview != nil && sum(again) == sum(merge) {
		t.Error("CI changed, and the screen is the same")
	}
}
