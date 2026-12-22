package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// approval show says which steps a merge was approved with, never what they are on; and a
// preview's JSON has nothing of the plan (#258).
func TestRecordedCleanupHasNoPaths(t *testing.T) {
	ops := []outbox.Op{{ID: "op_1", ApprovalID: "ap_1", ApprovalKind: outbox.ApprovalMerge, Kind: outbox.KindMerge, State: outbox.Done,
		Merge: &outbox.MergePayload{Branch: "feat/x", Cleanup: &outbox.MergeCleanup{
			Fix:      &outbox.CleanupTree{Path: "/home/me/secret-fix", Branch: "yugao/fix-1"},
			Worktree: &outbox.CleanupTree{Path: "/home/me/secret-tree", Branch: "feat/x"}, Branch: "feat/x"}}}}
	r := recordedOf(ops, nil, RecordedPlace{}, 2)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"cleanup":["fix","worktree","branch"]`) || strings.Contains(string(b), "secret") || strings.Contains(string(b), "feat/x") {
		t.Errorf("recorded = %s", b)
	}
	b, err = json.Marshal(MergePreview{Cleanup: &CleanupPlan{Items: []CleanupItem{{Path: "/home/me/secret-tree"}}}})
	if err != nil || strings.Contains(string(b), "secret") {
		t.Errorf("preview = %s, %v", b, err)
	}
}

// Every reason has words of its own in both languages, and a file's name is made safe.
func TestCleanupWhy(t *testing.T) {
	seen := map[string]review.CleanupReason{}
	for _, r := range []review.CleanupReason{review.KeptOutside, review.KeptUnpushed, review.KeptDirty, review.KeptIgnored, review.KeptLocked,
		review.KeptBusy, review.KeptSettings, review.KeptMoved, review.KeptBaseBranch, review.FailedStep} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			s := string(CleanupWhy(l, r, review.WorktreeCheck{}))
			if o, ok := seen[s]; s == "" || ok {
				t.Errorf("%s: %q, as %s", r, s, o)
			}
			seen[s] = r
		}
	}
	s := string(CleanupWhy(i18n.Ja, review.KeptDirty, review.WorktreeCheck{Names: []string{"a\x1b[31m\nb"}, Count: 2}))
	if strings.ContainsAny(s, "\x1b\n") || !strings.Contains(s, "2 ファイル") {
		t.Errorf("dirty = %q", s)
	}
}
