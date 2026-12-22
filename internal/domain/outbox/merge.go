package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The approval to merge a published change's pull request (openspec/changes/archive/2026-12-04-review-response
// design.md 5.5, 6.6): one operation, mergePullRequest with the approved head as
// expectedHeadOid. Its fingerprint has the head and the base, the branch and the
// repository (6.2), so that a pull request whose head or base moved after the approval is
// not merged.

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
	return out
}

// MergeApproval is what NewMergeApproval needs.
type MergeApproval struct {
	ChangeID   string
	ApprovalID string
	ID         string // the operation's id
	By         actor.Actor
	At         time.Time
	Viewer     Viewer
	Merge      MergePayload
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
	if !a.Merge.Cleanup.Valid(a.Merge.Branch) {
		return nil, ErrBadCleanup
	}
	p := a.Merge
	o := Op{ID: a.ID, ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalMerge, Seq: 1, Kind: KindMerge,
		Merge: &p, ApprovedBy: a.By, ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	o.Digest = MergeDigest(p, a.Viewer.ID)
	return []Op{o}, nil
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
	At         time.Time
}

// MergeCheck is what the read again of a merge's pull request says (6.6 の 1), before its
// fingerprint: done when it is merged (with a warning when at another head), failed when it
// is closed, held when its head or base moved; decided is false when the merge may go on.
// Its words are in i18n.Default() (kept with the operation, design.md 4.4).
func MergeCheck(p MergePayload, s PRState) (r Report, decided bool) {
	l := i18n.Default()
	switch {
	case !s.Found || s.NodeID != p.PRNodeID:
		return Report{Outcome: Moved, Message: tMergeGone.In(l)}, true
	case s.State == "MERGED" && s.HeadOID == p.HeadOID:
		return Report{Outcome: Sent, Result: Result{At: s.At}}, true
	case s.State == "MERGED":
		return Report{Outcome: Sent, OtherHead: true, Result: Result{At: s.At,
			Warning: tMergedOtherAt.F(l, ShortLabel(l, s.HeadOID))}}, true
	case s.State != "OPEN":
		return Report{Outcome: Refused, Message: tMergeClosed.In(l)}, true
	case s.HeadOID != p.HeadOID || s.BaseBranch != p.BaseBranch || !strings.EqualFold(s.BaseRepo, p.BaseRepo):
		return Report{Outcome: Moved, Message: tMergeMoved.In(l)}, true
	}
	return Report{}, false
}
