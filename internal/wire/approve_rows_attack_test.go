package wire

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// The merge and the respond approvals compared with the store's rows written after the
// screen opened (#51): nothing is queued.
func TestAttackMergeApproveRowChangedAfterOpening(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"head":  `UPDATE changes SET head_branch = 'feat/other'`,
		"base":  `UPDATE changes SET base_branch = 'dev'`,
		"owner": `UPDATE repo_meta SET owner = 'evil'`,
		"name":  `UPDATE repo_meta SET name = 'other'`,
	} {
		t.Run(name, func(t *testing.T) {
			f := mergeable(t)
			pv := f.prepareMerge(t)
			before := f.states(t)
			f.exec(t, q)
			if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
				t.Fatalf("approve merge = %v", err)
			}
			if got := f.states(t); got != before {
				t.Errorf("ops %q -> %q", before, got)
			}
		})
	}
}

func TestAttackRespondApproveRowChangedAfterOpening(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"head":  `UPDATE changes SET head_branch = 'feat/other'`,
		"base":  `UPDATE changes SET base_branch = 'dev'`,
		"owner": `UPDATE repo_meta SET owner = 'evil'`,
		"name":  `UPDATE repo_meta SET name = 'other'`,
	} {
		t.Run(name, func(t *testing.T) {
			f, _, _ := fixed(t)
			pv := f.prepareRespond(t)
			before := f.states(t)
			f.exec(t, q)
			if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
				t.Errorf("approve respond = %v", err)
			}
			if got := f.states(t); got != before {
				t.Errorf("ops %q -> %q", before, got)
			}
		})
	}
}
