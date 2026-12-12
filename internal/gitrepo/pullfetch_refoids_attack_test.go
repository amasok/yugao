package gitrepo

import (
	"context"
	"testing"
)

// PRRefOIDs (#138): the head and base refs F wrote, an error when either is missing, and
// for a number that is no pull request's.
func TestPRRefOIDs(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	if _, _, err := f.repo.PRRefOIDs(ctx, 7); err == nil {
		t.Error("no refs: want an error")
	}
	if err := f.repo.FetchPR(ctx, f.req()); err != nil {
		t.Fatal(err)
	}
	head, base, err := f.repo.PRRefOIDs(ctx, 7)
	if err != nil || head != f.head || base != f.base {
		t.Fatalf("PRRefOIDs = %s, %s, %v; want %s, %s", head, base, err, f.head, f.base)
	}
	// A sandbox rewrites the head: what is read is what the ref points at now.
	gitIn(t, f.work, "update-ref", "refs/yugao/pr/7/head", f.base)
	if head, _, err = f.repo.PRRefOIDs(ctx, 7); err != nil || head != f.base {
		t.Errorf("rewritten head = %s, %v", head, err)
	}
	// Only the base is gone.
	gitIn(t, f.work, "update-ref", "-d", "refs/yugao/pr/7/base")
	if h, b, err := f.repo.PRRefOIDs(ctx, 7); err == nil || h != "" || b != "" {
		t.Errorf("base missing = %q, %q, %v; want empty and an error", h, b, err)
	}
	// Only the head is gone.
	gitIn(t, f.work, "update-ref", "refs/yugao/pr/7/base", f.base)
	gitIn(t, f.work, "update-ref", "-d", "refs/yugao/pr/7/head")
	if h, b, err := f.repo.PRRefOIDs(ctx, 7); err == nil || h != "" || b != "" {
		t.Errorf("head missing = %q, %q, %v; want empty and an error", h, b, err)
	}
}

func TestPRRefOIDsRefusesBadNumbers(t *testing.T) {
	f := newPR(t)
	for _, n := range []int{0, -1, -7} {
		if _, _, err := f.repo.PRRefOIDs(context.Background(), n); err == nil {
			t.Errorf("number %d: want an error", n)
		}
	}
}
