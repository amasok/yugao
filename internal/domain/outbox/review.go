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
)

// The review of another person's pull request (openspec/changes/review-others design.md 3 章,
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

// The events of a submitted review (GitHub's PullRequestReviewEvent).
const (
	EventComment        = "COMMENT"
	EventApprove        = "APPROVE"
	EventRequestChanges = "REQUEST_CHANGES"
)

// ValidEvent reports whether e is an event a review may be submitted with.
func ValidEvent(e string) bool {
	return e == EventComment || e == EventApprove || e == EventRequestChanges
}

// ModeSubmit is ReviewPayload.Mode making and submitting the review at once.
const ModeSubmit = "submit"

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
}

// IsPending reports whether the approval stacks the review on the pending review.
func (p ReviewPayload) IsPending() bool { return p.Mode == ModePending }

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

// ReviewChanges are what differs from approved a to now b, in words.
func ReviewChanges(k Kind, a, b ReviewPayload) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) || a.Number != b.Number || a.PRNodeID != b.PRNodeID {
		out = append(out, "PR")
	}
	if a.HeadOID != b.HeadOID {
		out = append(out, "head が "+Short(a.HeadOID)+" → "+Short(b.HeadOID))
	}
	if a.Mode != b.Mode || a.PendingCommit != b.PendingCommit {
		out = append(out, "送り方")
	}
	if a.Event != b.Event {
		out = append(out, "レビューの種類")
	}
	if a.ReplyID != b.ReplyID || a.Body != b.Body {
		out = append(out, "本文")
	}
	switch k {
	case KindSubmitReview:
		if len(a.Lines) != b.linesLen() {
			out = append(out, "行のコメント")
			break
		}
		for i := range a.Lines {
			if a.Lines[i] != b.Lines[i] {
				out = append(out, "行のコメント ("+linePlace(a.Lines[i])+")")
				break
			}
		}
	case KindReviewThread:
		switch {
		case a.Line == nil || b.Line == nil:
			if a.Line != b.Line {
				out = append(out, "行のコメント")
			}
		case *a.Line != *b.Line:
			out = append(out, "行のコメント ("+linePlace(*a.Line)+")")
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

// ReviewApproval is what NewReviewApproval needs. OpIDs has an id for each operation (at
// least len(Lines)+2) and Tokens a marker's token for each (at least len(Lines)+1): made by
// the caller.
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
	OpIDs      []string
	Tokens     []string
}

var (
	// ErrBadEvent is a review of no kind, or of a kind while stacked on the pending review.
	ErrBadEvent = errors.New("レビューの種類が正しくありません")
	// ErrReviewEmpty is a comment or a request for changes with neither a body nor a line
	// comment.
	ErrReviewEmpty = errors.New("本文か行のコメントが要ります")
	// ErrTooManyLines is more line comments than one approval sends.
	ErrTooManyLines = fmt.Errorf("一度に送れる行のコメントは %d までです。いくつか外してください", MaxReviewLines)
	// ErrBadLine is a line comment whose place is not of its form.
	ErrBadLine = errors.New("行のコメントの位置が正しくありません")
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
// event, the body and every line comment; with ModePending, pending_review, a review_thread
// for each line comment and a review_body. Only the user approves, and only the user picks
// the event (ADR 0101).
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
	base := Op{ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalReview, ApprovedBy: a.By,
		ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	if !pending {
		if a.Event != EventApprove && a.Body == nil && len(a.Lines) == 0 {
			return nil, ErrReviewEmpty
		}
		p := whole
		p.Event, p.Lines = a.Event, append([]ReviewLine(nil), a.Lines...)
		if a.Body != nil {
			p.ReplyID, p.Body = a.Body.ReplyID, a.Body.Body
		}
		o := base
		o.ID, o.Seq, o.Kind, o.Marker, o.Review = a.OpIDs[0], 1, KindSubmitReview, a.Tokens[0], &p
		o.Digest = ReviewDigest(KindSubmitReview, p, a.Viewer.ID)
		return []Op{o}, nil
	}
	if a.Body == nil && len(a.Lines) == 0 {
		return nil, ErrNothingToSend
	}
	if len(a.Lines)+2 > MaxReviewOps {
		return nil, ErrTooManyLines
	}
	var out []Op
	seq := 1
	pr := base
	pw := whole
	pr.ID, pr.Seq, pr.Kind, pr.Review = a.OpIDs[0], seq, KindPendingReview, &pw
	pr.Digest = ReviewDigest(KindPendingReview, pw, a.Viewer.ID)
	out = append(out, pr)
	for i, l := range a.Lines {
		seq++
		p := whole
		line := l
		p.Line = &line
		o := base
		o.ID, o.Seq, o.Kind, o.Target, o.Marker, o.Review = a.OpIDs[1+i], seq, KindReviewThread, l.ThreadID, a.Tokens[i], &p
		o.Digest = ReviewDigest(KindReviewThread, p, a.Viewer.ID)
		out = append(out, o)
	}
	if b := a.Body; b != nil {
		seq++
		p := whole
		p.ReplyID, p.Body = b.ReplyID, b.Body
		o := base
		o.ID, o.Seq, o.Kind, o.Target, o.Marker, o.Review = a.OpIDs[len(a.Lines)+1], seq, KindReviewBody, b.ThreadID, a.Tokens[len(a.Lines)], &p
		o.Digest = ReviewDigest(KindReviewBody, p, a.Viewer.ID)
		out = append(out, o)
	}
	for i := 1; i < len(out); i++ {
		if out[i].ID == "" || out[i].ID == out[0].ID {
			return nil, errors.New("outbox: an operation of the review has no id of its own")
		}
	}
	return out, nil
}

// ErrSubmitPending is why a review found pending (made, not submitted) is held.
const ErrSubmitPending = "GitHub に提出されていない下書きのレビューが残っています。GitHub で確かめてください"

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
				return Collation{Verdict: HoldIt, Why: ErrSubmitPending, Others: col.Recordable()}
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
