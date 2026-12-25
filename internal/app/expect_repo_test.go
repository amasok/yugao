package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The two makers say what they allow; what was made by neither allows nothing.
func TestExpectRepoAllows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		expect expectRepo
		repo   string
		want   bool
	}{
		{"any", anyRepo(), "octo/hello", true},
		{"any, none recorded", anyRepo(), "/", true},
		{"only it", onlyRepo("octo/hello"), "octo/hello", true},
		{"only it, other letters", onlyRepo("OCTO/Hello"), "octo/hello", true},
		{"only another", onlyRepo("octo/other"), "octo/hello", false},
		{"only \"\"", onlyRepo(""), "octo/hello", false},
		{"only \"\", none recorded", onlyRepo(""), "", false},
		{"zero", expectRepo{}, "octo/hello", false},
		{"zero, none recorded", expectRepo{}, "", false},
	} {
		if got := tc.expect.allows(tc.repo); got != tc.want {
			t.Errorf("%s: allows(%q) = %v", tc.name, tc.repo, got)
		}
	}
}

// A sync, its write transaction and the starts refuse when the entry did not say which
// repository it expects (#340).
func TestSyncWithoutExpectIsRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSyncFix(t)
	id := review.ChangeID(f.change)
	_, read, err := f.sync.syncRead(ctx, pubUser, id, syncRun{force: true})
	if !errors.Is(err, ErrRepoMismatch) || read != nil {
		t.Errorf("syncRead = %v, %v", read, err)
	}
	if _, _, err := f.sync.syncRead(ctx, pubUser, id, syncRun{force: true, expect: anyRepo()}); err != nil {
		t.Errorf("syncRead of any = %v", err)
	}

	c := f.changeState(t)
	m := review.RepoMeta{Owner: testOwner, Name: testName}
	if err := syncGuard(c, c, m, review.LinkOf(c, m), expectRepo{}); !errors.Is(err, ErrRepoMismatch) {
		t.Errorf("syncGuard = %v", err)
	}
	if err := syncGuard(c, c, m, review.LinkOf(c, m), anyRepo()); err != nil {
		t.Errorf("syncGuard of any = %v", err)
	}

	f.branchY()
	pr := mine(2, "feat/y", "main", "y")
	f.offer(pr)
	if _, _, err := f.sync.startFromPR(ctx, pubUser, pr, expectRepo{}, nil); !errors.Is(err, ErrRepoMismatch) {
		t.Errorf("startFromPR = %v", err)
	}

	o := newOthersFix(t)
	if _, _, err := o.sync.startTheirs(ctx, pubUser, "", 2, expectRepo{}, nil); !errors.Is(err, ErrRepoMismatch) {
		t.Errorf("startTheirs = %v", err)
	}
	if o.reads.count() != 0 || o.rgit.fetched() != 0 {
		t.Errorf("startTheirs read %d, fetched %d", o.reads.count(), o.rgit.fetched())
	}
}
