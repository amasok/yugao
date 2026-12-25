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

// The approval to rewrite a published change's pull request's title and body (#166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 4.4・5 章・6.1): one operation, updatePullRequest with
// the fields that change. Its fingerprint has the pull request, what GitHub had (before),
// what is sent (after), the proposal's writer and the viewer, so that a pull request
// rewritten on GitHub after the approval is not overwritten.

const (
	// ApprovalEdit is the approval of a rewrite.
	ApprovalEdit ApprovalKind = "edit_pr"
	// KindUpdatePR is its operation: updatePullRequest.
	KindUpdatePR Kind = "update_pr"
)

// EditPayload is what a rewrite sends, with what the confirmation screen read on GitHub
// (before). A field not set (SetTitle, SetBody false) is not sent, and its before and
// after are "". The bodies are NormalizeNL'd; AfterBody has the markers of BeforeBody
// carried over (WithInherited).
type EditPayload struct {
	Owner       string `json:"owner"`
	Name        string `json:"name"`
	Number      int    `json:"number"`
	PRNodeID    string `json:"pr_node_id"`
	SetTitle    bool   `json:"set_title"`
	BeforeTitle string `json:"before_title"`
	AfterTitle  string `json:"after_title"`
	SetBody     bool   `json:"set_body"`
	BeforeBody  string `json:"before_body"`
	AfterBody   string `json:"after_body"`
	// ProposedBy is the proposal's writer as the screen showed it (shown only, never
	// trusted: design.md 7 章).
	ProposedBy string `json:"proposed_by"`
}

// EditDigest is the fingerprint of a rewrite: the SHA-256 of every field and the viewer, in
// a fixed order (design.md 5.1).
func EditDigest(p EditPayload, viewerID string) string {
	b, err := json.Marshal([]any{"edit_pr", strings.ToLower(p.Owner), strings.ToLower(p.Name), p.Number, p.PRNodeID,
		p.SetTitle, p.BeforeTitle, p.AfterTitle, p.SetBody, p.BeforeBody, p.AfterBody, p.ProposedBy, viewerID})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// WithInherited is the body sent for the proposal's body proposed, on GitHub's before
// (design.md 4.4): CanonBody(proposed), then the markers of before written as yugao writes
// them, in their order, each after a blank line (as WithMarker: the last is at the end, so
// MarkerAtEnd reads it). The proposal can neither forge a marker nor take one away.
func WithInherited(proposed, before string) string {
	parts := review.OwnMarkers(before)
	if b := review.CanonBody(proposed); b != "" {
		parts = append([]string{b}, parts...)
	}
	return strings.Join(parts, "\n\n")
}

// EditChangesIn are what differs from approved a to now b, in words, in l.
func EditChangesIn(l i18n.Lang, a, b EditPayload) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) || a.Number != b.Number || a.PRNodeID != b.PRNodeID {
		out = append(out, "PR")
	}
	if a.SetTitle != b.SetTitle || a.BeforeTitle != b.BeforeTitle || a.AfterTitle != b.AfterTitle {
		out = append(out, tChEditTitle.In(l))
	}
	if a.SetBody != b.SetBody || a.BeforeBody != b.BeforeBody || a.AfterBody != b.AfterBody {
		out = append(out, tChEditBody.In(l))
	}
	if a.ProposedBy != b.ProposedBy {
		out = append(out, tChEditProposer.In(l))
	}
	return out
}

// EditApproval is what NewEditApproval needs.
type EditApproval struct {
	ChangeID   string
	ApprovalID string
	ID         string // the operation's id
	By         actor.Actor
	At         time.Time
	Viewer     Viewer
	Edit       EditPayload
}

var (
	// ErrBadEdit is a rewrite whose payload is not of its form.
	ErrBadEdit = i18n.Errorf(tBadEditPayload)
	// ErrEditUnchanged is a rewrite that changes nothing.
	ErrEditUnchanged = i18n.Errorf(tEditNothingSent)
)

// CheckEdit is nil when p is of a rewrite's form: a pull request, at least one field set,
// a field not set empty, a title GitHub takes, a body within MaxSentBody of UTF-8 (and
// befores of UTF-8 within the copy's bounds), the
// after of each field set not its before, a writer.
func CheckEdit(p EditPayload) error {
	switch {
	case p.Owner == "" || p.Name == "" || p.Number <= 0 || p.PRNodeID == "":
		return ErrBadEdit
	case !p.SetTitle && (p.BeforeTitle != "" || p.AfterTitle != ""), !p.SetBody && (p.BeforeBody != "" || p.AfterBody != ""):
		return ErrBadEdit
	case p.SetTitle && review.ValidateTitle(p.AfterTitle) != nil:
		return ErrBadEdit
	case p.SetBody && (len(p.AfterBody) > MaxSentBody || !utf8.ValidString(p.AfterBody)):
		return ErrBadEdit
	case p.SetTitle && (len(p.BeforeTitle) > review.MaxSnapshotTitleBytes || !utf8.ValidString(p.BeforeTitle)),
		p.SetBody && (len(p.BeforeBody) > MaxSentBody || !utf8.ValidString(p.BeforeBody)):
		return ErrBadEdit
	case p.ProposedBy == "" || len(p.ProposedBy) > 200:
		return ErrBadEdit
	case !p.SetTitle && !p.SetBody, p.SetTitle && p.AfterTitle == p.BeforeTitle, p.SetBody && p.AfterBody == p.BeforeBody:
		// Only the fields that change are set (design.md 4.4).
		return ErrEditUnchanged
	}
	return nil
}

// NewEditApproval is the operation of an approval to rewrite, pending. Only the user
// approves (actor.OpApproveEdit).
func NewEditApproval(a EditApproval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApproveEdit); err != nil {
		return nil, err
	}
	if err := CheckEdit(a.Edit); err != nil {
		return nil, err
	}
	p := a.Edit
	o := Op{ID: a.ID, ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalEdit, Seq: 1, Kind: KindUpdatePR,
		Edit: &p, ApprovedBy: a.By, ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	o.Digest = EditDigest(p, a.Viewer.ID)
	return []Op{o}, nil
}

// FieldSeen is one field (title, body) of the pull request read again before sending,
// compared with the payload by the reader (NormalizeNL'd): GitHub's text itself is not
// handed out, so that it is not shown without termsafe.
type FieldSeen struct {
	IsBefore bool // the same as the payload's before
	IsAfter  bool // the same as the payload's after
}

// EditedText is a pull request's title and body exactly as a rewrite's answer gave them
// (raw: copied with review.CopyPRText, never shown as they are).
type EditedText struct {
	Title, Body string
}

// EditSeen is the pull request as a rewrite reads it again before it is sent (design.md
// 6.1 の 1).
type EditSeen struct {
	Failed      *Report // the read failed: not reached, or another error
	Found       bool
	NodeID      string
	State       string // OPEN, CLOSED or MERGED
	Title, Body FieldSeen
	At          time.Time
	// BaseBranch is the name of the pull request's base on GitHub now (#367).
	BaseBranch string
}

// EditCheck is what the read again of a rewrite's pull request says (design.md 6.1 の 2),
// before its fingerprint: done when every field set is the after already (an earlier send
// that reached, or someone made it so), held when the pull request is gone or closed or a
// field set is neither its before nor its after; decided is false when the rewrite may be
// sent. A failed read is its report. Its words are in i18n.Default() (kept with the
// operation). base is the base of the change's signed link: a pull request open with
// another base on GitHub now is BaseMoved (#367), said only after the rewrite was not found
// there already.
func EditCheck(p EditPayload, s EditSeen, base string) (r Report, decided bool) {
	l := i18n.Default()
	if s.Failed != nil {
		return *s.Failed, true
	}
	switch {
	case !s.Found || s.NodeID != p.PRNodeID:
		return Report{Outcome: Moved, Message: tEditGone.In(l)}, true
	case s.State != "OPEN":
		return Report{Outcome: Moved, Message: tEditClosed.In(l)}, true
	}
	type field struct {
		set  bool
		seen FieldSeen
	}
	fields := []field{{p.SetTitle, s.Title}, {p.SetBody, s.Body}}
	allAfter, someAfter := true, false
	for _, f := range fields {
		if f.set {
			allAfter = allAfter && f.seen.IsAfter
			someAfter = someAfter || f.seen.IsAfter
		}
	}
	if allAfter {
		return Report{Outcome: Sent, Result: Result{At: s.At}}, true
	}
	if r, decided := BaseCheck(base, s.BaseBranch); decided {
		return r, true
	}
	// A field set that is not its before any more (after, or someone else's) holds it: a
	// part only sent would be sent again over the rest.
	titleMoved := p.SetTitle && !s.Title.IsBefore
	bodyMoved := p.SetBody && !s.Body.IsBefore
	switch {
	case (titleMoved || bodyMoved) && someAfter:
		return Report{Outcome: Moved, Message: tEditPartly.In(l)}, true
	case titleMoved && bodyMoved:
		return Report{Outcome: Moved, Message: tEditMovedBoth.In(l)}, true
	case titleMoved:
		return Report{Outcome: Moved, Message: tEditMovedTitle.In(l)}, true
	case bodyMoved:
		return Report{Outcome: Moved, Message: tEditMovedBody.In(l)}, true
	}
	return Report{}, false
}
