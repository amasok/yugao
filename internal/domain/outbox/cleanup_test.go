package outbox

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

func cleanupPayload(c *MergeCleanup) MergePayload {
	return MergePayload{Owner: "acme", Name: "t", Number: 3, PRNodeID: "PR_1", Branch: "feat/a", HeadOID: strings.Repeat("a", 40),
		BaseBranch: "main", BaseRepo: "acme/t", Method: MethodSquash, Cleanup: c}
}

func cleanupBase(edit func(b *CleanupBase)) *CleanupBase {
	b := &CleanupBase{Branch: "main", OID: strings.Repeat("b", 40), URL: "https://github.com/acme/t.git", Runs: strings.Repeat("e", 64)}
	if edit != nil {
		edit(b)
	}
	return b
}

// GitHub's branch goes by a second operation, chosen only: after the merge, of the branch and
// the head merged, with no path of this computer in it.
func TestDeleteBranchOperation(t *testing.T) {
	c := &MergeCleanup{GHBranch: true, Worktree: &CleanupTree{Path: "/w/secret", Branch: "feat/a"}}
	a := MergeApproval{ChangeID: "c", ApprovalID: "apv_1", ID: "op_1", DeleteID: "op_2", By: actor.UserTUI, At: time.Now(),
		Viewer: Viewer{ID: "U_1"}, Merge: cleanupPayload(c)}
	ops, err := NewMergeApproval(a)
	if err != nil || len(ops) != 2 {
		t.Fatalf("operations = %+v, %v", ops, err)
	}
	m, d := ops[0], ops[1]
	if m.Kind != KindMerge || m.Merge.Cleanup == nil || d.Kind != KindDeleteBranch || d.Seq != 2 || d.ID != "op_2" || d.ApprovalID != "apv_1" ||
		d.Merge.Cleanup != nil || d.Digest != DeleteBranchDigest(*d.Merge, "U_1") || d.Digest == m.Digest {
		t.Errorf("operations = %+v / %+v", m, d)
	}
	if bytes.Contains(SignedMessage(d), []byte("secret")) {
		t.Error("the deletion has a local path")
	}
	for _, id := range []string{"", "op_1"} {
		b := a
		b.DeleteID = id
		if _, err := NewMergeApproval(b); err == nil {
			t.Errorf("approved with the deletion's id %q", id)
		}
	}
	b := a
	b.Merge.Cleanup = &MergeCleanup{Branch: "feat/a"}
	if ops, err := NewMergeApproval(b); err != nil || len(ops) != 1 {
		t.Errorf("not chosen: %d operations, %v", len(ops), err)
	}
	b.Merge.Cleanup, b.Merge.Branch = &MergeCleanup{GHBranch: true}, "main"
	if _, err := NewMergeApproval(b); err == nil {
		t.Error("approved the deletion of the base")
	}
	seen := map[string]string{d.Digest: "itself"}
	for name, edit := range map[string]func(p *MergePayload){
		"branch": func(p *MergePayload) { p.Branch = "feat/b" }, "head": func(p *MergePayload) { p.HeadOID = strings.Repeat("b", 40) },
		"base": func(p *MergePayload) { p.BaseBranch = "dev" }, "repository": func(p *MergePayload) { p.BaseRepo = "acme/u" },
		"pull request": func(p *MergePayload) { p.PRNodeID = "PR_2" }, "number": func(p *MergePayload) { p.Number = 4 },
	} {
		p := *d.Merge
		edit(&p)
		g := DeleteBranchDigest(p, "U_1")
		if o, ok := seen[g]; ok {
			t.Errorf("another %s has the fingerprint of %s", name, o)
		}
		seen[g] = name
	}
}

// What GitHub says right before the deletion decides: only a branch of a pull request merged
// at the approved head, there and kept by nothing, is deleted.
func TestDeleteBranchCheck(t *testing.T) {
	p := cleanupPayload(nil)
	ok := review.GHBranch{Found: true, State: "MERGED", HeadOID: p.HeadOID, Head: "feat/a", Base: "main", Repo: "acme/t", Default: "main",
		There: true, OID: p.HeadOID}
	for name, c := range map[string]struct {
		edit    func(b *review.GHBranch)
		decided bool
		out     Outcome
		why     review.CleanupReason
	}{
		"may go":     {func(*review.GHBranch) {}, false, 0, ""},
		"open":       {func(b *review.GHBranch) { b.State = "OPEN" }, true, Retryable, ""},
		"closed":     {func(b *review.GHBranch) { b.State = "CLOSED" }, true, Retryable, ""},
		"no state":   {func(b *review.GHBranch) { b.State = "" }, true, Retryable, ""},
		"gone":       {func(b *review.GHBranch) { b.There = false }, true, Sent, ""},
		"not found":  {func(b *review.GHBranch) { *b = review.GHBranch{} }, true, Sent, review.KeptMoved},
		"other head": {func(b *review.GHBranch) { b.HeadOID = strings.Repeat("b", 40) }, true, Sent, review.KeptMoved},
		"protected":  {func(b *review.GHBranch) { b.Protected = true }, true, Sent, review.KeptProtected},
		"used":       {func(b *review.GHBranch) { b.Used = true }, true, Sent, review.KeptOtherPR},
	} {
		b := ok
		c.edit(&b)
		r, decided := DeleteBranchCheck(p, b, time.Now())
		if decided != c.decided || r.Outcome != c.out || r.Cleanup != c.why {
			t.Errorf("%s: %+v, %v", name, r, decided)
		}
	}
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
		{GHBranch: true},
		{Base: cleanupBase(nil)},
		{Base: cleanupBase(func(b *CleanupBase) { b.OID = strings.Repeat("c", 40) })},
		{Base: cleanupBase(func(b *CleanupBase) { b.Worktree = "/w/main" })},
		{Base: cleanupBase(func(b *CleanupBase) { b.URL = "https://github.com/acme/u.git" })},
		{Base: cleanupBase(func(b *CleanupBase) { b.Runs = strings.Repeat("f", 64) })},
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
		"base: another":      {Base: cleanupBase(func(b *CleanupBase) { b.Branch = "release" })},
		"base: no oid":       {Base: cleanupBase(func(b *CleanupBase) { b.OID = "main" })},
		"base: no url":       {Base: cleanupBase(func(b *CleanupBase) { b.URL = "" })},
		"base: no settings":  {Base: cleanupBase(func(b *CleanupBase) { b.Runs = "" })},
		"base: relative":     {Base: cleanupBase(func(b *CleanupBase) { b.Worktree = "w" })},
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
