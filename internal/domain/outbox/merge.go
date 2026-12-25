package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The approval to merge a published change's pull request (openspec/changes/archive/2026-12-04-review-response
// design.md 5.5, 6.6): one operation, mergePullRequest with the approved head as
// expectedHeadOid, and a second, when chosen, that deletes GitHub's branch after it (#258).
// Its fingerprint has the head and the base, the branch and the repository (6.2), so that a
// pull request whose head or base moved after the approval is not merged.

// The merge methods GitHub takes (PullRequestMergeMethod).
const (
	MethodMerge  = "MERGE"
	MethodSquash = "SQUASH"
	MethodRebase = "REBASE"
)

// ValidMethod reports whether m is a merge method GitHub takes.
func ValidMethod(m string) bool { return m == MethodMerge || m == MethodSquash || m == MethodRebase }

// MergePayload is what a merge sends, as the confirmation screen read it on GitHub when it
// opened (6.2), with the method the user chose.
type MergePayload struct {
	Owner      string `json:"owner"`
	Name       string `json:"name"`
	Number     int    `json:"number"`
	PRNodeID   string `json:"pr_node_id"`
	Branch     string `json:"branch"`      // the head branch
	HeadOID    string `json:"head_oid"`    // the head approved (the same on GitHub and here)
	BaseBranch string `json:"base_branch"` // the base branch
	BaseRepo   string `json:"base_repo"`   // the base's repository, owner/name
	Method     string `json:"method"`      // MERGE, SQUASH or REBASE
	// Cleanup is what is removed on this computer once it is merged (nil: nothing).
	Cleanup *MergeCleanup `json:"cleanup,omitempty"`
	// Stack is the number of GitHub's stack the pull request is merged as a part of, and
	// Layers the pull requests merged together, from the bottom, the last this one
	// (merge_stack.go). 0 and none for a merge of one pull request, whose payload and
	// fingerprint are what they were.
	Stack  int          `json:"stack,omitempty"`
	Layers []MergeLayer `json:"layers,omitempty"`
}

// MergeDigest is the fingerprint of a merge: the SHA-256 of what the approval may not
// change, in a fixed order (6.2; a merge has nothing of its own besides). The cleanup is in
// it only when there is one: an approval without it, every one before #258 among them,
// keeps the fingerprint it had.
func MergeDigest(p MergePayload, viewerID string) string {
	of := []any{"merge_pr", strings.ToLower(p.Owner), strings.ToLower(p.Name), p.Number, p.PRNodeID,
		p.Branch, p.HeadOID, p.BaseBranch, strings.ToLower(p.BaseRepo), p.Method, viewerID}
	if p.Cleanup != nil {
		of = append(of, p.Cleanup)
	}
	if p.IsStack() {
		of = append(of, "stack", p.Stack, p.Layers)
	}
	b, err := json.Marshal(of)
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// MergeChanges are what differs from approved a to now b, in words, in i18n.Default().
func MergeChanges(a, b MergePayload) []string { return MergeChangesIn(i18n.Default(), a, b) }

// MergeChangesIn is MergeChanges in l.
func MergeChangesIn(l i18n.Lang, a, b MergePayload) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) || a.Number != b.Number || a.PRNodeID != b.PRNodeID {
		out = append(out, "PR")
	}
	if a.Branch != b.Branch || a.HeadOID != b.HeadOID {
		out = append(out, tChLocalHead.F(l, ShortLabel(l, a.HeadOID), ShortLabel(l, b.HeadOID)))
	}
	if a.BaseBranch != b.BaseBranch || !strings.EqualFold(a.BaseRepo, b.BaseRepo) {
		out = append(out, "base")
	}
	if a.Method != b.Method {
		out = append(out, tChMergeMethod.In(l))
	}
	if !reflect.DeepEqual(a.Cleanup, b.Cleanup) {
		out = append(out, tChCleanup.In(l))
	}
	if a.Stack != b.Stack || !reflect.DeepEqual(a.Layers, b.Layers) && len(a.Layers)+len(b.Layers) > 0 {
		out = append(out, tChLayers.In(l))
	}
	return out
}

// MergeApproval is what NewMergeApproval needs.
type MergeApproval struct {
	ChangeID   string
	ApprovalID string
	ID         string // the operation's id
	DeleteID   string // the id of the operation that deletes GitHub's branch (used when it is chosen)
	// DeleteIDs are the same of a stack's layers, one each (DeleteID is not used then).
	DeleteIDs []string
	By        actor.Actor
	At        time.Time
	Viewer    Viewer
	Merge     MergePayload
}

// ErrBadMethod is a merge method GitHub does not take.
var ErrBadMethod = i18n.Errorf(tBadMethod)

// ErrBadCleanup is a cleanup not of its form (MergeCleanup.Valid).
var ErrBadCleanup = i18n.Errorf(tBadCleanup)

// NewMergeApproval is the operation of an approval to merge, pending. Only the user
// approves (ADR 0101).
func NewMergeApproval(a MergeApproval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApproveMerge); err != nil {
		return nil, err
	}
	if !ValidMethod(a.Merge.Method) {
		return nil, ErrBadMethod
	}
	if err := a.Merge.checkLayers(a.ChangeID); err != nil {
		return nil, err
	}
	if !a.Merge.CleanupsValid() {
		return nil, ErrBadCleanup
	}
	p := a.Merge
	p.Layers = slices.Clone(p.Layers)
	o := Op{ID: a.ID, ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalMerge, Seq: 1, Kind: KindMerge,
		Merge: &p, ApprovedBy: a.By, ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	o.Digest = MergeDigest(p, a.Viewer.ID)
	// GitHub's branch goes by an operation of its own, sent once the merge is done: one a
	// layer of a stack, each of its own change.
	ops, ids := []Op{o}, a.DeleteIDs
	if !p.IsStack() {
		ids = []string{a.DeleteID}
	}
	used := map[string]bool{"": true, a.ID: true}
	for i, id := range ChangesOf(o) {
		dp, ok := MergeOf(o, id)
		if !ok || dp.Cleanup == nil || !dp.Cleanup.GHBranch {
			continue
		}
		if i >= len(ids) || used[ids[i]] {
			return nil, ErrBadCleanup
		}
		used[ids[i]] = true
		d := o
		dp.Cleanup = nil // no local path in it
		d.ID, d.ChangeID, d.Seq, d.Kind, d.Merge = ids[i], id, len(ops)+1, KindDeleteBranch, &dp
		d.Digest = DeleteBranchDigest(dp, a.Viewer.ID)
		ops = append(ops, d)
	}
	return ops, nil
}

// DeleteBranchDigest is the fingerprint of the deletion of GitHub's branch after merge p
// (openspec/changes/archive/2026-12-23-pr-followup design-merge.md 4.1): the branch, the head merged, and the
// pull request and base they are of.
func DeleteBranchDigest(p MergePayload, viewerID string) string {
	b, err := json.Marshal([]any{"delete_branch", strings.ToLower(p.Owner), strings.ToLower(p.Name), p.Number, p.PRNodeID,
		p.Branch, p.HeadOID, p.BaseBranch, strings.ToLower(p.BaseRepo), viewerID})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// DeleteBranchCheck is what GitHub's branch b, read again right before it is deleted, says
// of the deletion of merge p (4.1): done when it is gone already, or when it is kept (with
// Report.Cleanup why: the approval did not fail); decided is false when it may be deleted.
// The merge is not taken from the store: until GitHub says it was made, nothing is deleted.
func DeleteBranchCheck(p MergePayload, b review.GHBranch, at time.Time) (r Report, decided bool) {
	if b.Found && b.State != "MERGED" {
		return Report{Outcome: Retryable, Message: tNotMergedYet.In(i18n.Default())}, true
	}
	if why := b.Kept(p.BaseRepo, p.Branch, p.BaseBranch, p.HeadOID); why != "" {
		return Report{Outcome: Sent, Cleanup: why, Result: Result{At: at}}, true
	}
	if !b.There {
		return Report{Outcome: Sent, Result: Result{At: at}}, true
	}
	return Report{}, false
}

// PRState is the pull request as a merge reads it again before it is sent (6.6 の 1).
type PRState struct {
	Failed     *Report // the read failed: not reached, or another error
	Found      bool    // the pull request is there
	NodeID     string
	State      string // OPEN, CLOSED or MERGED
	HeadOID    string
	BaseBranch string
	BaseRepo   string // owner/name
	// MergeCommit is the commit the merge made on the base (merged only).
	MergeCommit string
	At          time.Time
}

// MergeCheck is what the read again of a merge's pull request says (6.6 の 1), before its
// fingerprint: done when it is merged (with a warning when at another head), failed when it
// is closed, held when its head or its base's repository moved; decided is false when the
// merge may go on. An open pull request whose base is another branch than the one approved
// is BaseMoved (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章): thrown away with its
// approval, not held. Its words are in i18n.Default() (kept with the operation, design.md 4.4).
func MergeCheck(p MergePayload, s PRState) (r Report, decided bool) {
	l := i18n.Default()
	if s.Found && s.NodeID == p.PRNodeID && s.State == "OPEN" {
		if r, decided := BaseCheck(p.BaseBranch, s.BaseBranch); decided {
			return r, true
		}
	}
	switch {
	case !s.Found || s.NodeID != p.PRNodeID:
		return Report{Outcome: Moved, Message: tMergeGone.In(l)}, true
	case s.State == "MERGED" && s.HeadOID == p.HeadOID:
		return Report{Outcome: Sent, MergeCommit: s.MergeCommit, Result: Result{At: s.At}}, true
	case s.State == "MERGED":
		return Report{Outcome: Sent, OtherHead: true, Result: Result{At: s.At,
			Warning: tMergedOtherAt.F(l, ShortLabel(l, s.HeadOID))}}, true
	case s.State != "OPEN":
		return Report{Outcome: Refused, Message: tMergeClosed.In(l)}, true
	case s.HeadOID != p.HeadOID || !strings.EqualFold(s.BaseRepo, p.BaseRepo):
		return Report{Outcome: Moved, Message: tMergeMoved.In(l)}, true
	}
	return Report{}, false
}
