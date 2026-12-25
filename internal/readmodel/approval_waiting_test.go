package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// A merge GitHub was asked for and is at (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.2)
// is waiting from version 3 on; to the versions before, which do not have it, sending.
func TestApprovalWaitingByVersion(t *testing.T) {
	t.Parallel()
	ops := []outbox.Op{{Seq: 1, Kind: outbox.KindMerge, ApprovalKind: outbox.ApprovalMerge, State: outbox.Waiting,
		ApprovedAt: approvalAt, ApprovedBy: "user:tui", Digest: strings.Repeat("a", 64), Merge: &outbox.MergePayload{Number: 7}}}
	for v, want := range map[int]string{1: "sending", 2: "sending", 3: "waiting"} {
		r := ApprovalOf(approvalAt, mine(), nil, nil, ops, v).Recorded
		if r == nil || len(r.Ops) != 1 || r.Ops[0].State != want {
			t.Errorf("version %d: %+v, want %s", v, r, want)
		}
	}
}
