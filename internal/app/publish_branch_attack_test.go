package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The approval to make a pull request is bound to the repository and the branches the
// confirmation screen showed (#51): the change's row written after the screen opened (by
// whoever can write the store) queues nothing.
func TestAttackPublishRowChangedAfterOpening(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *pubFix)
		q     string
		want  error
	}{
		{name: "head", setup: func(f *pubFix) { f.git.setBranch("feat/other", f.git.oid("feat/x")) },
			q: `UPDATE changes SET head_branch = 'feat/other'`, want: ErrChanged},
		{name: "base", setup: func(f *pubFix) {
			f.git.setBranch("dev", f.git.oid("main"))
			f.git.setTracking("origin/dev", f.git.oid("main"))
		}, q: `UPDATE changes SET base_branch = 'dev'`, want: ErrChanged},
		{name: "owner", q: `UPDATE repo_meta SET owner = 'OCTO'`, want: ErrChanged},
		{name: "name", q: `UPDATE repo_meta SET name = 'HELLO'`, want: ErrChanged},
		{name: "head is base", q: `UPDATE changes SET head_branch = 'main'`, want: review.ErrSameBranch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			p := f.prepare(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			f.exec(t, tc.q)
			if _, err := f.publish.Approve(context.Background(), pubUser, pubApproveInput(p)); !errors.Is(err, tc.want) {
				t.Fatalf("approve = %v, want %v", err, tc.want)
			}
			if n := len(f.ops(t)); n != 0 {
				t.Errorf("%d ops were queued", n)
			}
		})
	}
}

// The screen's values are the user's: an approval without the repository or the branches
// shown is refused.
func TestPublishApproveNeedsShownBranches(t *testing.T) {
	t.Parallel()
	for _, clear := range []func(*ApproveInput){
		func(in *ApproveInput) { in.Repo = "" },
		func(in *ApproveInput) { in.Head = "" },
		func(in *ApproveInput) { in.Base = "" },
		func(in *ApproveInput) { in.Head = in.Base },
	} {
		f := newPubFix(t)
		in := pubApproveInput(f.prepare(t))
		clear(&in)
		if _, err := f.publish.Approve(context.Background(), pubUser, in); !errors.Is(err, ErrChanged) {
			t.Fatalf("approve = %v", err)
		}
		if n := len(f.ops(t)); n != 0 {
			t.Errorf("%d ops were queued", n)
		}
	}
}

// The screen does not open for a change whose head is its base.
func TestPublishPrepareRefusesHeadIsBase(t *testing.T) {
	t.Parallel()
	f := newPubFix(t)
	f.exec(t, `UPDATE changes SET head_branch = 'main'`)
	if _, err := f.publish.Prepare(context.Background(), pubUser, f.change, false); !errors.Is(err, review.ErrSameBranch) {
		t.Fatalf("prepare = %v", err)
	}
}
