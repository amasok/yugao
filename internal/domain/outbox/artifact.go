package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The approval to put one artifact on a change's own pull request (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 5・6 章): one operation, a PUT by the
// artifact's name. Its fingerprint has the pull request, the account that makes it (the
// viewer's node id and database id), the name, what GitHub had of that name (before: its
// number, its body's SHA-256 and its commit), what is sent (after) and the commit it is
// bound to, so that an artifact changed on GitHub after the approval is not overwritten.

const (
	// ApprovalArtifact is the approval to put one artifact.
	ApprovalArtifact ApprovalKind = "artifact_pr"
	// KindPutArtifact is its operation: PUT …/artifacts/{name}.
	KindPutArtifact Kind = "put_artifact"
)

// ArtifactPayload is what putting an artifact sends, with what the confirmation screen read
// on GitHub (before). The before's body is not kept (it may be large): its SHA-256 is.
type ArtifactPayload struct {
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	Number   int    `json:"number"`
	PRNodeID string `json:"pr_node_id"`
	// ViewerDBID is the viewer's database id: what decided which artifacts the viewer made
	// (REST's creator.id; Viewer.ID is GraphQL's node id and is not compared with it).
	ViewerDBID int64 `json:"viewer_db_id"`
	// ArtifactName is the artifact's name, as the proposal has it.
	ArtifactName string `json:"artifact_name"`
	// Type is review.ArtifactMarkdown: no other is put (design.md 10 章の 3).
	Type string `json:"type"`
	// HasBefore: the viewer's artifact of that very name was on GitHub. BeforeNumber is its
	// number, BeforeSHA the SHA-256 of its whole body (review.ArtifactBodySHA) and
	// BeforeCommit the commit it was bound to ("" for none); 0 and "" without one.
	HasBefore    bool   `json:"has_before"`
	BeforeNumber int    `json:"before_number"`
	BeforeSHA    string `json:"before_sha"`
	BeforeCommit string `json:"before_commit"`
	// AfterBody is the body sent (NormalizeNL'd).
	AfterBody string `json:"after_body"`
	// CommitOID is the commit the artifact is bound to: the head the screen read, always
	// sent (GitHub's default for none is not relied on).
	CommitOID string `json:"commit_oid"`
	// ProposedBy is the proposal's writer as the screen showed it (shown only, never
	// trusted).
	ProposedBy string `json:"proposed_by"`
}

// ArtifactDigest is the fingerprint of putting an artifact: the SHA-256 of every field and
// the viewer's node id, in a fixed order (design-write.md 5 章). The artifact's name is as
// it is: GitHub tells upper from lower case in it.
func ArtifactDigest(p ArtifactPayload, viewerID string) string {
	b, err := json.Marshal([]any{"artifact_pr", strings.ToLower(p.Owner), strings.ToLower(p.Name), p.Number, p.PRNodeID,
		p.ViewerDBID, p.ArtifactName, p.Type, p.HasBefore, p.BeforeNumber, p.BeforeSHA, p.BeforeCommit, p.AfterBody,
		p.CommitOID, p.ProposedBy, viewerID})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ArtifactChangesIn are what differs from approved a to now b, in words, in l.
func ArtifactChangesIn(l i18n.Lang, a, b ArtifactPayload) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) || a.Number != b.Number || a.PRNodeID != b.PRNodeID {
		out = append(out, "PR")
	}
	if a.ViewerDBID != b.ViewerDBID {
		out = append(out, tChArtViewer.In(l))
	}
	if a.ArtifactName != b.ArtifactName {
		out = append(out, tChArtName.In(l))
	}
	if a.Type != b.Type {
		out = append(out, tChArtType.In(l))
	}
	if a.HasBefore != b.HasBefore || a.BeforeNumber != b.BeforeNumber || a.BeforeSHA != b.BeforeSHA || a.BeforeCommit != b.BeforeCommit {
		out = append(out, tChArtBefore.In(l))
	}
	if a.AfterBody != b.AfterBody {
		out = append(out, tChEditBody.In(l))
	}
	if a.CommitOID != b.CommitOID {
		out = append(out, tChArtCommit.In(l))
	}
	if a.ProposedBy != b.ProposedBy {
		out = append(out, tChEditProposer.In(l))
	}
	return out
}

// ArtifactBodyEqual reports whether two bodies of an artifact are taken for the same: the
// line ends made "\n" and the white space at the end dropped (GitHub may write them
// again, design.md 9 章の 4). What reads GitHub again compares with it.
func ArtifactBodyEqual(a, b string) bool {
	norm := func(s string) string {
		return strings.TrimRight(strings.ReplaceAll(review.NormalizeNL(s), "\r", "\n"), " \t\n")
	}
	return norm(a) == norm(b)
}

var (
	// ErrBadArtifact is an artifact to put whose payload is not of its form.
	ErrBadArtifact = i18n.Errorf(tBadArtifactPayload)
	// ErrArtifactUnchanged is an artifact to put that is on GitHub already as it would be.
	ErrArtifactUnchanged = i18n.Errorf(tArtifactNothingSent)
)

// CheckArtifact is nil when p is of the form of an artifact to put: a pull request, the
// viewer's database id, a name of GitHub's form within a proposal's bound, Markdown, a
// before that is whole (a number, a SHA-256 and a commit or none) or not there at all, a
// body of UTF-8 within MaxSentBody with "\n" line ends that is not empty, a commit, a
// writer; and not what the before is already (the same body, by its SHA-256, on the same
// commit). The narrower form of a proposal's name and body (review's, with termsafe) is
// checked where the proposal is written and read.
func CheckArtifact(p ArtifactPayload) error {
	switch {
	case p.Owner == "" || p.Name == "" || p.Number <= 0 || p.PRNodeID == "" || p.ViewerDBID <= 0:
		return ErrBadArtifact
	case !review.ValidArtifactName(p.ArtifactName) || len(p.ArtifactName) > review.MaxArtifactDraftName:
		return ErrBadArtifact
	case p.Type != review.ArtifactMarkdown:
		return ErrBadArtifact
	case !p.HasBefore && (p.BeforeNumber != 0 || p.BeforeSHA != "" || p.BeforeCommit != ""):
		return ErrBadArtifact
	case p.HasBefore && (!review.ValidArtifactNumber(p.BeforeNumber) || !validSHA256(p.BeforeSHA) ||
		(p.BeforeCommit != "" && !review.ValidArtifactCommit(p.BeforeCommit))):
		return ErrBadArtifact
	case len(p.AfterBody) > MaxSentBody || !utf8.ValidString(p.AfterBody) || strings.TrimSpace(p.AfterBody) == "" ||
		strings.Contains(p.AfterBody, "\r"):
		return ErrBadArtifact
	case !review.ValidArtifactCommit(p.CommitOID):
		return ErrBadArtifact
	case p.ProposedBy == "" || len(p.ProposedBy) > 200:
		return ErrBadArtifact
	case p.HasBefore && p.BeforeSHA == review.ArtifactBodySHA(p.AfterBody) && p.BeforeCommit == p.CommitOID:
		return ErrArtifactUnchanged
	}
	return nil
}

// validSHA256 reports whether s is a SHA-256 in lower case hexadecimal.
func validSHA256(s string) bool {
	return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}

// ArtifactApproval is what NewArtifactApproval needs.
type ArtifactApproval struct {
	ChangeID   string
	ApprovalID string
	ID         string // the operation's id
	By         actor.Actor
	At         time.Time
	Viewer     Viewer
	Artifact   ArtifactPayload
}

// NewArtifactApproval is the operation of an approval to put an artifact, pending. Only the
// TUI's user approves (actor.OpApproveArtifact): neither the browser nor an agent.
func NewArtifactApproval(a ArtifactApproval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApproveArtifact); err != nil {
		return nil, err
	}
	if err := CheckArtifact(a.Artifact); err != nil {
		return nil, err
	}
	p := a.Artifact
	o := Op{ID: a.ID, ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalArtifact, Seq: 1, Kind: KindPutArtifact,
		Artifact: &p, ApprovedBy: a.By, ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	o.Digest = ArtifactDigest(p, a.Viewer.ID)
	return []Op{o}, nil
}

// ArtifactOf is the name of the artifact o puts ("" for an operation of another kind).
// Approving a name again throws away the unfinished approvals of that name only.
func ArtifactOf(o Op) string {
	if o.ApprovalKind != ApprovalArtifact || o.Artifact == nil {
		return ""
	}
	return o.Artifact.ArtifactName
}

// ArtifactSeen is the pull request and its artifacts as putting one reads them again
// before it is sent (design-write.md 6 章). The reader compares: GitHub's texts are not
// handed out, so that they are not shown without termsafe.
type ArtifactSeen struct {
	Failed *Report // the read failed: not reached, or another error
	Found  bool    // the pull request
	NodeID string
	State  string // OPEN, CLOSED or MERGED
	// AuthorIsViewer: the pull request's author is the viewer read now.
	AuthorIsViewer bool
	// ViewerID and ViewerDBID are the viewer's node id and database id read now.
	ViewerID   string
	ViewerDBID int64
	HeadOID    string // the pull request's head now
	// Alike is how many artifacts the viewer made have a name that folds (textfit.Fold) to
	// the payload's; OtherSpelling: one of them is not written as the payload's.
	Alike         int
	OtherSpelling bool
	// Has: the viewer's artifact of the payload's very name is there. Number, SHA (of its
	// whole body) and Commit are its; IsAfter: its body is the payload's after
	// (ArtifactBodyEqual).
	Has     bool
	Number  int
	SHA     string
	Commit  string
	IsAfter bool
	At      time.Time
	// Item is that artifact as the sync copies it (nil without one): kept as the copy when
	// it is the after already. Memory only, never in the operation's result.
	Item *review.Artifact
}

// ArtifactCheck is what the read again says of putting an artifact (design-write.md 6 章
// の表, from its second row on, the first to match; the fingerprint, the signature and the
// proposal are checked by the sender before): held when the pull request is gone, closed,
// another's, or the account is not the one approved, and when a name alike is there; done
// when the viewer's artifact of the name is the after on the commit already (an earlier
// send that reached, or someone made it so: before the head is looked at, so that a push
// after the PUT reached still finds it done); held when the head moved; and held when
// what is there is not the before. decided is false when it may be sent. A failed read
// is its report (nothing else was read then). Its words are in i18n.Default() (kept with
// the operation). viewer is the operation's.
func ArtifactCheck(p ArtifactPayload, viewer Viewer, s ArtifactSeen) (r Report, decided bool) {
	l := i18n.Default()
	if s.Failed != nil {
		return *s.Failed, true
	}
	held := func(t i18n.Text) (Report, bool) { return Report{Outcome: Moved, Message: t.In(l)}, true }
	switch {
	case !s.Found || s.NodeID != p.PRNodeID:
		return held(tEditGone)
	case s.State != "OPEN":
		return held(tEditClosed)
	case !s.AuthorIsViewer:
		return held(tArtNotAuthor)
	case s.ViewerID == "" || s.ViewerID != viewer.ID || s.ViewerDBID <= 0 || s.ViewerDBID != p.ViewerDBID:
		return held(tArtViewerMoved)
	case s.Alike > 1 || s.OtherSpelling || (s.Alike > 0 && !s.Has):
		return held(tArtAlike)
	case s.Has && s.IsAfter && s.Commit == p.CommitOID:
		return Report{Outcome: Sent, Result: Result{Number: s.Number, At: s.At}, Artifact: s.Item}, true
	case s.HeadOID != p.CommitOID:
		return held(tArtHeadMoved)
	case s.Has != p.HasBefore, s.Has && (s.Number != p.BeforeNumber || s.SHA != p.BeforeSHA || s.Commit != p.BeforeCommit):
		return held(tArtMoved)
	}
	return Report{}, false
}
