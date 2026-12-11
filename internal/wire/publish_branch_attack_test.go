package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
)

// The approval to make a pull request is bound to the repository and the branches the
// confirmation screen showed (#51): the change's row written after the screen opened (by
// whoever can write the store) queues nothing.
func TestAttackPublishRowChangedAfterOpening(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *pubFixture)
		q     string
		want  error
	}{
		{name: "head", setup: func(f *pubFixture) { f.repo.Git("branch", "feat/other", "feat/x") },
			q: `UPDATE changes SET head_branch = 'feat/other'`, want: app.ErrChanged},
		{name: "base", setup: func(f *pubFixture) {
			f.repo.Git("branch", "dev", "main")
			f.repo.Git("update-ref", "refs/remotes/origin/dev", f.repo.OID("main"))
		}, q: `UPDATE changes SET base_branch = 'dev'`, want: app.ErrChanged},
		{name: "owner", q: `UPDATE repo_meta SET owner = 'OCTO'`, want: app.ErrChanged},
		{name: "name", q: `UPDATE repo_meta SET name = 'HELLO'`, want: app.ErrChanged},
		{name: "head is base", q: `UPDATE changes SET head_branch = 'main'`, want: review.ErrSameBranch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			p := f.prepare(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			f.exec(t, tc.q)
			if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); !errors.Is(err, tc.want) {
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
	for _, clear := range []func(*app.ApproveInput){
		func(in *app.ApproveInput) { in.Repo = "" },
		func(in *app.ApproveInput) { in.Head = "" },
		func(in *app.ApproveInput) { in.Base = "" },
		func(in *app.ApproveInput) { in.Head = in.Base },
	} {
		f := newPubFixture(t)
		in := approveInput(f.prepare(t))
		clear(&in)
		if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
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
	f := newPubFixture(t)
	f.exec(t, `UPDATE changes SET head_branch = 'main'`)
	if _, err := f.s.Publish.Prepare(ctx, user, f.change, false); !errors.Is(err, review.ErrSameBranch) {
		t.Fatalf("prepare = %v", err)
	}
}
