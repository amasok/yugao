package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Nothing is approved without a proof that it was seen (seen_proof.go).

func TestQueueNeedsAProof(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	pl, err := f.publish.planPublishing(ctx, ApproveInputOf(f.prepare(t)), planIn{now: f.publish.now()})
	if err != nil {
		t.Fatal(err)
	}
	for name, seen := range map[string]seenProof{
		"none":              nil,
		"the TUI's screen":  onOwnScreen(pubUser), // a pull request alone has none of its own
		"another's screen":  onOwnScreen(actor.UserWeb),
		"a page given none": (&WebProof{}).given(webTestScope),
	} {
		if _, err := f.publish.core().queue(ctx, pubUser, pl, seen, nil); !errors.Is(err, ErrNotSeen) {
			t.Errorf("%s: %v, want ErrNotSeen", name, err)
		}
	}
	if got := f.ops(t); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
	if _, err := f.publish.core().queue(ctx, pubUser, pl, allShown, nil); err != nil {
		t.Errorf("shown: %v", err)
	}
}

// The layers' own approval takes no pull request alone: that is ApproveAll's.
func TestApproveLayersIsOfLayersOnly(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	if _, err := f.publish.ApproveLayers(context.Background(), pubUser, ApproveInputOf(f.prepare(t))); !errors.Is(err, ErrNotSeen) {
		t.Errorf("a pull request alone: %v, want ErrNotSeen", err)
	}
	if got := f.ops(t); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}

// The browser's approval is of what its page was given whole: the same change, kind and
// fingerprint, in the same repository.
func TestApproveVerifiedIsOfWhatThePageWasGiven(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	in, err := f.publish.WebScreenAgain(ctx, actor.UserWeb, f.change, readmodel.ScreenPublish, WebPicks{})
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, in.Preview)
	if err != nil {
		t.Fatal(err)
	}
	other := func(change func(*ChallengeItem)) []ChallengeItem {
		it := item
		change(&it)
		return []ChallengeItem{it}
	}
	key := newSoftKey(t)
	for name, seen := range map[string]WebSeen{
		"nothing":             nil,
		"another repository":  {"acme/other": {item}},
		"other contents":      {webTestScope: other(func(it *ChallengeItem) { it.Fingerprint = strings.Repeat("a", 64) })},
		"another change":      {webTestScope: other(func(it *ChallengeItem) { it.Change = "chg_1" })},
		"another screen":      {webTestScope: other(func(it *ChallengeItem) { it.Kind = readmodel.ScreenRespond })},
		"no fingerprint kept": {webTestScope: other(func(it *ChallengeItem) { it.Fingerprint = "" })},
	} {
		if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, in.Preview, key.proofOf(t, seen, item)); !errors.Is(err, ErrNotSeen) {
			t.Errorf("%s: %v, want ErrNotSeen", name, err)
		}
	}
	if got := f.ops(t); len(got) != 0 {
		t.Fatalf("queued %+v", got)
	}
	given := WebSeen{strings.ToUpper(webTestScope): {item}} // (a scope is compared without case)
	if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, in.Preview, key.proofOf(t, given, item)); err != nil {
		t.Errorf("given whole: %v", err)
	}
}
