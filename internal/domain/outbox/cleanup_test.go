package outbox

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

func cleanupPayload(c *MergeCleanup) MergePayload {
	return MergePayload{Owner: "acme", Name: "t", Number: 3, PRNodeID: "PR_1", Branch: "feat/a", HeadOID: strings.Repeat("a", 40),
		BaseBranch: "main", BaseRepo: "acme/t", Method: MethodSquash, Cleanup: c}
}

// What is removed is in the merge's fingerprint and its signature; without a cleanup both
// are those of before #258, so that an approval queued by an older yugao still goes.
func TestMergeCleanupInTheFingerprint(t *testing.T) {
	// The SHA-256 of ["merge_pr","acme","t",3,"PR_1","feat/a","aa…","main","acme/t","SQUASH","U_1"].
	const old = "5b12b2977f721a8a"
	none := MergeDigest(cleanupPayload(nil), "U_1")
	if !strings.HasPrefix(none, old) {
		t.Errorf("the fingerprint without a cleanup is %s, before #258 it was %s…", none, old)
	}
	seen := map[string]int{none: -1}
	ig := &CleanupIgnored{Count: 1, Digest: strings.Repeat("d", 64)}
	for i, c := range []*MergeCleanup{
		{Branch: "feat/a"},
		{Worktree: &CleanupTree{Path: "/w/a", Branch: "feat/a"}},
		{Worktree: &CleanupTree{Path: "/w/b", Branch: "feat/a"}},
		{Worktree: &CleanupTree{Path: "/w/a", Branch: "feat/a", Ignored: ig}},
		{Worktree: &CleanupTree{Path: "/w/a", Branch: "feat/a"}, Branch: "feat/a"},
		{Fix: &CleanupTree{Path: "/w/a", Branch: "yugao/fix-3"}},
	} {
		d := MergeDigest(cleanupPayload(c), "U_1")
		if j, ok := seen[d]; ok {
			t.Errorf("cleanups %d and %d have the same fingerprint", i, j)
		}
		seen[d] = i
	}
	op := func(c *MergeCleanup) Op {
		p := cleanupPayload(c)
		return Op{ID: "op_1", ApprovalID: "apv_1", ApprovalKind: ApprovalMerge, Seq: 1, Kind: KindMerge, Merge: &p}
	}
	if bytes.Contains(SignedMessage(op(nil)), []byte("cleanup")) {
		t.Error("a merge without a cleanup is signed differently than before #258")
	}
	if bytes.Equal(SignedMessage(op(nil)), SignedMessage(op(&MergeCleanup{Branch: "feat/a"}))) {
		t.Error("the cleanup is not signed")
	}
}

// A cleanup of another branch than the merge's, or of a path that reads back as another, is
// not approved.
func TestMergeCleanupValid(t *testing.T) {
	tree := func(p, b string) *CleanupTree { return &CleanupTree{Path: p, Branch: b} }
	for name, c := range map[string]*MergeCleanup{
		"nothing":            {},
		"another's branch":   {Branch: "main"},
		"another's worktree": {Worktree: tree("/w", "main")},
		"relative":           {Worktree: tree("w", "feat/a")},
		"not clean":          {Worktree: tree("/w/../x", "feat/a")},
		"control character":  {Worktree: tree("/w/\x1b[31mx", "feat/a")},
		"bidi":               {Worktree: tree("/w/\u202ex", "feat/a")},
		"not UTF-8":          {Worktree: tree("/w/\xffx", "feat/a")},
		"fix not a fix's":    {Fix: tree("/w", "feat/a")},
		"ignored too many":   {Worktree: &CleanupTree{Path: "/w", Branch: "feat/a", Ignored: &CleanupIgnored{Count: 1001, Digest: strings.Repeat("d", 64)}}},
	} {
		_, err := NewMergeApproval(MergeApproval{ChangeID: "c", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: time.Now(), Merge: cleanupPayload(c)})
		if err == nil {
			t.Errorf("%s: approved", name)
		}
	}
	ok := &MergeCleanup{Fix: tree("/w/日本 語", "yugao/fix-3"), Worktree: tree("/w", "feat/a"), Branch: "feat/a"}
	if _, err := NewMergeApproval(MergeApproval{ChangeID: "c", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: time.Now(), Merge: cleanupPayload(ok)}); err != nil {
		t.Error(err)
	}
}
