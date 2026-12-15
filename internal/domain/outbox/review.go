package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The review of another person's pull request (openspec/changes/archive/2026-12-06-review-others design.md 3 章,
// design-review.md 3 章): made and submitted at once (submit_review), or stacked on the
// viewer's pending review (pending_review, then review_thread for each line comment and
// review_body for the body). Its kind (comment, approve, request changes) is the user's
// only; an agent writes drafts and nothing else.

const (
	// ApprovalReview is the approval to send the review of another person's pull request.
	ApprovalReview ApprovalKind = "review_pr"
	// KindSubmitReview makes and submits the review at once: addPullRequestReview with an
	// event, a body and its line comments.
	KindSubmitReview Kind = "submit_review"
	// KindReviewThread adds one line comment to the viewer's pending review
	// (addPullRequestReviewThread).
	KindReviewThread Kind = "review_thread"
)

// The events of a submitted review (GitHub's PullRequestReviewEvent): the domain's, which an
// agent's proposal of the review's kind uses too (#168).
const (
	EventComment        = review.EventComment
	EventApprove        = review.EventApprove
	EventRequestChanges = review.EventRequestChanges
)

// ValidEvent reports whether e is an event a review may be submitted with.
func ValidEvent(e string) bool { return review.ValidReviewEvent(e) }

// ModeSubmit is ReviewPayload.Mode making and submitting the review at once.
const ModeSubmit = review.SendModeSubmit

// The bounds of one approval to review (design-review.md 1 章, 3.1).
const (
	// MaxReviewLines is the most line comments one approval sends.
	MaxReviewLines = 50
	// MaxReviewOps is the most operations of one approval to review.
	MaxReviewOps = 60
)

// ReviewLine is one line comment of the review: the local thread and its draft, where it
// is on the approved head's diff, and what is sent (but the marker).
type ReviewLine struct {
	ThreadID  string `json:"thread_id"`
	ReplyID   string `json:"reply_id"`
	Path      string `json:"path"`
	Side      string `json:"side"` // LEFT or RIGHT
	StartLine int    `json:"start_line,omitempty"`
	Line      int    `json:"line"`
	Body      string `json:"body"`
}

// ReviewPayload is what one operation of an approval to review sends, with the values of
// the whole approval. The pull request and its head are GitHub's as the confirmation
// screen read them when it opened.
type ReviewPayload struct {
	Owner    string `json:"owner"`
	Name     string `json:"name"`
	Number   int    `json:"number"`
	PRNodeID string `json:"pr_node_id"`
	HeadOID  string `json:"head_oid"` // GitHub's head when approved (the change's head)
	// Mode is ModeSubmit or ModePending.
	Mode string `json:"send_mode"`
	// PendingCommit is the commit of the viewer's pending review the screen read ("" none).
	PendingCommit string `json:"pending_commit,omitempty"`

	// The operation's own.
	Event   string       `json:"event,omitempty"`    // submit_review
	ReplyID string       `json:"reply_id,omitempty"` // review_body, submit_review: the body's draft
	Body    string       `json:"body,omitempty"`     // review_body, submit_review: the body but the marker
	Line    *ReviewLine  `json:"line,omitempty"`     // review_thread
	Lines   []ReviewLine `json:"lines,omitempty"`    // submit_review
	// ThreadNodeID is the GitHub thread a reply_thread answers or a resolve_thread resolves
	// (design-review.md 4.3), as GitHub gave it when the screen opened; ReplyID and Body are
	// a reply_thread's draft, and Pending that it is stacked on the pending review.
	ThreadNodeID string `json:"thread_node_id,omitempty"`
	Pending      bool   `json:"pending,omitempty"`
}

// IsPending reports whether the approval stacks the review on the pending review.
func (p ReviewPayload) IsPending() bool { return p.Mode == ModePending }

// AsRespond is reply_thread or resolve_thread p as the payload of an approval to respond,
// which GitHub's reads and writes of a reply and a resolve take (they use the pull request,
// the thread, the draft and how it is sent, nothing else).
func (p ReviewPayload) AsRespond() RespondPayload {
	return RespondPayload{Owner: p.Owner, Name: p.Name, Number: p.Number, PRNodeID: p.PRNodeID, HeadOID: p.HeadOID,
		GitHubOID: p.HeadOID, Mode: p.Mode, PendingCommit: p.PendingCommit, ThreadNodeID: p.ThreadNodeID, ReplyID: p.ReplyID,
		Body: p.Body, Pending: p.Pending}
}

func (p ReviewPayload) whole(viewerID string) []any {
	return []any{"review_pr", strings.ToLower(p.Owner), strings.ToLower(p.Name), p.Number, p.PRNodeID, p.HeadOID,
		viewerID, "send_mode", p.Mode, p.PendingCommit}
}

func lineVals(l ReviewLine) []any {
	return []any{l.ThreadID, l.ReplyID, l.Path, l.Side, l.StartLine, l.Line, l.Body}
}

func (p ReviewPayload) own(k Kind) []any {
	switch k {
	case KindSubmitReview:
		ls := make([]any, 0, len(p.Lines))
		for _, l := range p.Lines {
			ls = append(ls, lineVals(l))
		}
		return []any{string(k), p.Event, p.ReplyID, p.Body, ls}
	case KindReviewThread:
		if p.Line == nil {
			return []any{string(k), nil}
		}
		return []any{string(k), lineVals(*p.Line)}
	case KindReviewBody:
		return []any{string(k), p.ReplyID, p.Body}
	case KindReply:
		return []any{string(k), p.ThreadNodeID, p.ReplyID, p.Body, p.Pending}
	case KindResolve:
		return []any{string(k), p.ThreadNodeID}
	}
	return []any{string(k)}
}

// ReviewDigest is the fingerprint of an operation of kind k of an approval to review: the
// SHA-256 of the whole approval's values and the operation's own, in a fixed order.
func ReviewDigest(k Kind, p ReviewPayload, viewerID string) string {
	b, err := json.Marshal([]any{p.whole(viewerID), p.own(k)})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ReviewChanges are what differs from approved a to now b, in words, in i18n.Default().
func ReviewChanges(k Kind, a, b ReviewPayload) []string {
	return ReviewChangesIn(i18n.Default(), k, a, b)
}

// ReviewChangesIn is ReviewChanges in l.
func ReviewChangesIn(l i18n.Lang, k Kind, a, b ReviewPayload) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) || a.Number != b.Number || a.PRNodeID != b.PRNodeID {
		out = append(out, "PR")
	}
	if a.HeadOID != b.HeadOID {
		out = append(out, tChHead.F(l, ShortLabel(l, a.HeadOID), ShortLabel(l, b.HeadOID)))
	}
	if a.Mode != b.Mode || a.PendingCommit != b.PendingCommit {
		out = append(out, tChMode.In(l))
	}
	if a.Event != b.Event {
		out = append(out, tChEvent.In(l))
	}
	if a.ThreadNodeID != b.ThreadNodeID {
		out = append(out, tChThread.In(l))
	}
	if a.Pending != b.Pending {
		out = append(out, tChMode.In(l))
	}
	if a.ReplyID != b.ReplyID || a.Body != b.Body {
		if k == KindReply {
			out = append(out, tChReplyBody.In(l))
		} else {
			out = append(out, tChBody.In(l))
		}
	}
	switch k {
	case KindSubmitReview:
		if len(a.Lines) != b.linesLen() {
			out = append(out, tChLines.In(l))
			break
		}
		for i := range a.Lines {
			if a.Lines[i] != b.Lines[i] {
				out = append(out, tChLineAt.F(l, linePlace(a.Lines[i])))
				break
			}
		}
	case KindReviewThread:
		switch {
		case a.Line == nil || b.Line == nil:
			if a.Line != b.Line {
				out = append(out, tChLines.In(l))
			}
		case *a.Line != *b.Line:
			out = append(out, tChLineAt.F(l, linePlace(*a.Line)))
		}
	}
	return out
}

func (p ReviewPayload) linesLen() int { return len(p.Lines) }

func linePlace(l ReviewLine) string {
	if l.StartLine > 0 && l.StartLine != l.Line {
		return fmt.Sprintf("%s:%d-%d", l.Path, l.StartLine, l.Line)
	}
	return fmt.Sprintf("%s:%d", l.Path, l.Line)
}

// ReviewBody is the conversation's draft of the review.
type ReviewBody struct {
	ThreadID string
	ReplyID  string
	Body     string
}

// ReviewReply is a reply to a GitHub thread of the review (design-review.md 4.3): the thread
// (its node id as GitHub gave it), the draft, and the operation's id and marker's token.
type ReviewReply struct {
	ThreadID     string
	ThreadNodeID string
	ReplyID      string
	Body         string
	ID           string
	Token        string
}

// ReviewResolve is a GitHub thread the review resolves: one the viewer started, as GitHub
// said when the screen opened (design-review.md 4.3), with the operation's id.
type ReviewResolve struct {
	ThreadID     string
	ThreadNodeID string
	ID           string
}

// ReviewApproval is what NewReviewApproval needs. OpIDs has an id for each operation of the
// review (at least len(Lines)+2) and Tokens a marker's token for each (at least
// len(Lines)+1): made by the caller; a reply and a resolve carry their own.
type ReviewApproval struct {
	ChangeID   string
	ApprovalID string
	By         actor.Actor
	At         time.Time
	Viewer     Viewer
	Whole      ReviewPayload // the whole approval's values
	Event      string        // ModeSubmit's: the user's choice
	Body       *ReviewBody   // nil: no body
	Lines      []ReviewLine
	Replies    []ReviewReply
	Resolves   []ReviewResolve
	OpIDs      []string
	Tokens     []string
}

var (
	// ErrBadEvent is a review of no kind, or of a kind while stacked on the pending review.
	ErrBadEvent = i18n.Errorf(tBadEvent)
	// ErrReviewEmpty is a comment or a request for changes with neither a body nor a line
	// comment.
	ErrReviewEmpty = i18n.Errorf(tReviewEmpty)
	// ErrTooManyLines is more line comments than one approval sends.
	ErrTooManyLines = i18n.Errorf(tTooManyLines, MaxReviewLines)
	// ErrBadLine is a line comment whose place is not of its form.
	ErrBadLine = i18n.Errorf(tBadLine)
)

// checkLine is nil when l is a line comment that may be sent.
func checkLine(l ReviewLine) error {
	if l.ThreadID == "" || l.ReplyID == "" || l.Path == "" || len(l.Path) > 4096 || l.Line < 1 ||
		(l.Side != "LEFT" && l.Side != "RIGHT") || l.StartLine < 0 || (l.StartLine > 0 && l.StartLine >= l.Line) {
		return ErrBadLine
	}
	if strings.TrimSpace(l.Body) == "" {
		return ErrBadLine
	}
	return CheckSent(l.Body)
}

// NewReviewApproval is the operations of an approval to review, pending, in the order they
// are sent (design-review.md 3.1): with Whole.Mode ModeSubmit one submit_review with the
// event, the body and every line comment (none when only replies and resolves go, as a
// comment, 4.3), then a reply_thread for each reply and a resolve_thread for each resolve;
// with ModePending, pending_review, a review_thread for each line comment, a reply_thread
// stacked for each reply, a review_body, then the resolves (which reach at once). Only the
// user approves, and only the user picks the event (ADR 0101).
func NewReviewApproval(a ReviewApproval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApproveReview); err != nil {
		return nil, err
	}
	if len(a.Lines) > MaxReviewLines {
		return nil, ErrTooManyLines
	}
	if len(a.OpIDs) < len(a.Lines)+2 || len(a.Tokens) < len(a.Lines)+1 {
		return nil, errors.New("outbox: too few ids for the review's operations")
	}
	whole := a.Whole
	whole.Event, whole.ReplyID, whole.Body, whole.Line, whole.Lines = "", "", "", nil, nil
	whole.ThreadNodeID, whole.Pending = "", false
	pending := whole.IsPending()
	switch {
	case whole.Mode != ModeSubmit && !pending:
		return nil, fmt.Errorf("outbox: a send mode %q", whole.Mode)
	case pending && a.Event != "":
		return nil, ErrBadEvent
	case !pending && !ValidEvent(a.Event):
		return nil, ErrBadEvent
	case !pending:
		whole.PendingCommit = ""
	}
	for _, l := range a.Lines {
		if err := checkLine(l); err != nil {
			return nil, err
		}
	}
	if a.Body != nil {
		if a.Body.ThreadID == "" || a.Body.ReplyID == "" || strings.TrimSpace(a.Body.Body) == "" {
			return nil, errors.New("outbox: a review body without its draft")
		}
		if err := CheckSent(a.Body.Body); err != nil {
			return nil, err
		}
	}
	for _, t := range a.Tokens[:len(a.Lines)+1] {
		if !ValidToken(t) {
			return nil, ErrBadToken
		}
	}
	if err := checkThreadOps(a.Replies, a.Resolves); err != nil {
		return nil, err
	}
	base := Op{ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalReview, ApprovedBy: a.By,
		ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	var out []Op
	add := func(o Op, p ReviewPayload) {
		o.Seq, o.Review = len(out)+1, &p
		o.Digest = ReviewDigest(o.Kind, p, a.Viewer.ID)
		out = append(out, o)
	}
	threads := len(a.Replies) + len(a.Resolves)
	if !pending {
		// A review of a kind, or, with neither a body nor a line comment, only the replies
		// and the resolves when it is a comment (design-review.md 4.3).
		submit := a.Event == EventApprove || a.Body != nil || len(a.Lines) > 0
		if !submit && (a.Event != EventComment || threads == 0) {
			return nil, ErrReviewEmpty
		}
		if submit {
			p := whole
			p.Event, p.Lines = a.Event, append([]ReviewLine(nil), a.Lines...)
			if a.Body != nil {
				p.ReplyID, p.Body = a.Body.ReplyID, a.Body.Body
			}
			o := base
			o.ID, o.Kind, o.Marker = a.OpIDs[0], KindSubmitReview, a.Tokens[0]
			add(o, p)
		}
	} else {
		// The replies are stacked on the pending review too; the resolves reach at once.
		stacked := a.Body != nil || len(a.Lines) > 0 || len(a.Replies) > 0
		if !stacked && len(a.Resolves) == 0 {
			return nil, ErrNothingToSend
		}
		if stacked {
			o := base
			o.ID, o.Kind = a.OpIDs[0], KindPendingReview
			add(o, whole)
		}
		for i, l := range a.Lines {
			p := whole
			line := l
			p.Line = &line
			o := base
			o.ID, o.Kind, o.Target, o.Marker = a.OpIDs[1+i], KindReviewThread, l.ThreadID, a.Tokens[i]
			add(o, p)
		}
	}
	for _, r := range a.Replies {
		p := whole
		p.ThreadNodeID, p.ReplyID, p.Body, p.Pending = r.ThreadNodeID, r.ReplyID, r.Body, pending
		o := base
		o.ID, o.Kind, o.Target, o.Marker = r.ID, KindReply, r.ThreadID, r.Token
		add(o, p)
	}
	if b := a.Body; b != nil && pending {
		p := whole
		p.ReplyID, p.Body = b.ReplyID, b.Body
		o := base
		o.ID, o.Kind, o.Target, o.Marker = a.OpIDs[len(a.Lines)+1], KindReviewBody, b.ThreadID, a.Tokens[len(a.Lines)]
		add(o, p)
	}
	for _, r := range a.Resolves {
		p := whole
		p.ThreadNodeID = r.ThreadNodeID
		o := base
		o.ID, o.Kind, o.Target = r.ID, KindResolve, r.ThreadID
		add(o, p)
	}
	if len(out) > MaxReviewOps {
		return nil, ErrTooManyReviewOps
	}
	ids := map[string]bool{}
	for _, o := range out {
		if o.ID == "" || ids[o.ID] {
			return nil, errors.New("outbox: an operation of the review has no id of its own")
		}
		ids[o.ID] = true
	}
	return out, nil
}

// ErrTooManyReviewOps is an approval to review of more operations than MaxReviewOps.
var ErrTooManyReviewOps = i18n.Errorf(tTooManyReviewOps, MaxReviewOps)

// checkThreadOps is nil when replies and resolves may be sent: each to a thread of its own
// (one reply and one resolve a thread), with a node id, a draft that fits and a marker.
func checkThreadOps(replies []ReviewReply, resolves []ReviewResolve) error {
	replied, resolved := map[string]bool{}, map[string]bool{}
	for _, r := range replies {
		switch {
		case r.ThreadID == "" || r.ThreadNodeID == "" || len(r.ThreadNodeID) > 256 || r.ReplyID == "" || replied[r.ThreadID]:
			return errors.New("outbox: a reply without its thread")
		case strings.TrimSpace(r.Body) == "":
			return errors.New("outbox: a reply without its draft")
		case !ValidToken(r.Token):
			return ErrBadToken
		}
		if err := CheckSent(r.Body); err != nil {
			return err
		}
		replied[r.ThreadID] = true
	}
	for _, r := range resolves {
		if r.ThreadID == "" || r.ThreadNodeID == "" || len(r.ThreadNodeID) > 256 || resolved[r.ThreadID] {
			return errors.New("outbox: a resolve without its thread")
		}
		resolved[r.ThreadID] = true
	}
	return nil
}

// CollateSubmit looks for submit_review o (design.md 3.3) among the viewer's reviews
// (reviews, with their states) and its pending review (nil: none): found as Collate finds
// a reply; a review found pending is held.
func CollateSubmit(o Op, others []Op, reviews []Posted, pending *PendingReview, now time.Time) Collation {
	bodies := append([]Posted(nil), reviews...)
	if pending != nil {
		bodies = append(bodies, Posted{NodeID: pending.ID, AuthorID: o.Viewer.ID, Body: pending.Body, CreatedAt: now, State: "PENDING"})
	}
	col := Collate(o, others, bodies, now)
	if col.Verdict == FoundIt {
		for _, b := range bodies {
			if b.NodeID == col.Result.NodeID && b.State == "PENDING" {
				return Collation{Verdict: HoldIt, Why: ErrSubmitPending.In(i18n.Default()), Others: col.Recordable()}
			}
		}
	}
	return col
}

// ShareDrafts reports whether operations a and b, of the review of another person's pull
// request, send a draft in common: a review_thread is looked for also by the marker of an
// earlier submit_review that held its line (design.md 3.3).
func ShareDrafts(a, b Op) bool {
	if a.Review == nil || b.Review == nil {
		return false
	}
	ids := map[string]bool{}
	for _, d := range a.Drafts() {
		if d != "" {
			ids[d] = true
		}
	}
	for _, d := range b.Drafts() {
		if ids[d] {
			return true
		}
	}
	return false
}

// Recordable are the other operations c found that may be recorded done: a submit_review
// found in the viewer's pending review was not submitted, so it is not.
func (c Collation) Recordable() []FoundOp {
	var out []FoundOp
	for _, f := range c.Others {
		if f.Pending && f.Op.Kind == KindSubmitReview {
			continue
		}
		out = append(out, f)
	}
	return out
}

// Drafts are the reply drafts operation o sends (their ids).
func (o Op) Drafts() []string {
	switch {
	case o.Respond != nil && o.Respond.ReplyID != "":
		return []string{o.Respond.ReplyID}
	case o.Review != nil:
		var out []string
		if o.Review.ReplyID != "" {
			out = append(out, o.Review.ReplyID)
		}
		if o.Review.Line != nil {
			out = append(out, o.Review.Line.ReplyID)
		}
		for _, l := range o.Review.Lines {
			out = append(out, l.ReplyID)
		}
		return out
	}
	return nil
}

// sameDraft reports whether operations a and b send the same drafts with the same bodies.
func sameDraft(a, b Op) bool {
	switch {
	case a.Respond != nil && b.Respond != nil:
		return a.Respond.ReplyID == b.Respond.ReplyID && a.Respond.Body == b.Respond.Body
	case a.Review != nil && b.Review != nil && a.Kind == b.Kind:
		x, _ := json.Marshal(a.Review.own(a.Kind))
		y, _ := json.Marshal(b.Review.own(b.Kind))
		return string(x) == string(y)
	}
	return false
}
