package app

import (
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// mergedPR is how the pull request of one's own change c was merged and its cleanup went
// (get_review's merge, #258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 6 章), nil while
// the copy snap is not of a merged one. It is of the store's word only, and says neither a
// path nor a branch.
func mergedPR(tx ReadTx, c review.Change, snap review.PRSnapshot) (*readmodel.MergedPR, error) {
	if snap.State != review.PRMerged {
		return nil, nil
	}
	out := &readmodel.MergedPR{State: "merged", Cleanup: []readmodel.MergedStep{}}
	if c.State == review.StateClosed {
		out.MergedAt = c.UpdatedAt
	}
	ops, err := tx.OpsOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	for _, o := range ops {
		out.ByYugao = out.ByYugao || mayHaveMerged(o)
		if o.Kind == outbox.KindMerge && o.State == outbox.Done {
			out.MergedAt = o.UpdatedAt
			if o.Merge != nil {
				out.Method = readmodel.MethodWord(o.Merge.Method)
			}
		}
	}
	rows, err := tx.Cleanups(c.ID)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out.Cleanup = append(out.Cleanup, readmodel.MergedStep{Step: r.Step, State: r.State, Reason: r.Reason})
	}
	return out, nil
}

// mayHaveMerged reports whether o is a merge yugao was to make: one thrown away before it
// was ever tried did not merge anything.
func mayHaveMerged(o outbox.Op) bool {
	return o.Kind == outbox.KindMerge && (o.State != outbox.Discarded || o.Attempts > 0)
}
