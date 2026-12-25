package outbox

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The approval to respond to a published change's review (openspec/changes/archive/2026-12-04-review-response
// design.md 5.4, 6 章): a push when the local head is ahead of GitHub's, then replies to
// the review threads, a comment on the pull request (the conversation's reply), resolves
// and a review request, in that order. Each operation has its own fingerprint: what the
// whole approval may not change, and what is its own (6.2).

// Reviewer is one person asked to review again.
type Reviewer struct {
	ID    string `json:"id"`
	Login string `json:"login"`
}

// RespondPayload is what one operation of an approval to respond sends, with the values of
// the whole approval (design.md 6.2). The pull request, the thread's node id and the
// reviewers are GitHub's as the confirmation screen read them when it opened, not the
// store's copy.
type RespondPayload struct {
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	Number    int    `json:"number"`
	PRNodeID  string `json:"pr_node_id"`
	PushURL   string `json:"push_url"`
	Remote    string `json:"remote"`
	Branch    string `json:"branch"`     // the head branch
	HeadOID   string `json:"head_oid"`   // the local head approved
	GitHubOID string `json:"github_oid"` // GitHub's head when approved
	Push      bool   `json:"push"`       // the approval pushes HeadOID first
	PushRuns  string `json:"push_runs,omitempty"`
	// Mode is how the approval sends its replies (openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 1・3 章): "" at once, ModePending stacked on the viewer's pending
	// review. Left out at once, so that such an approval is the bytes it was before.
	Mode string `json:"send_mode,omitempty"`
	// PendingCommit is the commit of the viewer's pending review the screen read ("" none):
	// approved with the whole (design-pending.md 2 章), never used to send.
	PendingCommit string `json:"pending_commit,omitempty"`

	// The operation's own.
	ThreadNodeID string     `json:"thread_node_id,omitempty"` // reply_thread, resolve_thread
	ReplyID      string     `json:"reply_id,omitempty"`       // reply_thread, comment_pr, review_body: the draft
	Body         string     `json:"body,omitempty"`           // reply_thread, comment_pr, review_body: what is sent, but the marker
	Pending      bool       `json:"pending,omitempty"`        // reply_thread: added to the viewer's pending review
	Reviewers    []Reviewer `json:"reviewers,omitempty"`      // request_reviews
	// Teams are the teams a request_reviews asks (openspec/changes/archive/2026-12-05-request-reviewers
	// design.md 4.1): left out when there are none, so that an approval without teams is
	// the bytes it was before there were teams.
	Teams []TeamReviewer `json:"teams,omitempty"`
	// Lang is the language of headings added to a reply's body ("" English, "ja" Japanese;
	// openspec/changes/archive/2026-12-20-i18n/design-github.md 2 章). Left out in English so approvals without
	// it stay as before.
	Lang string `json:"lang,omitempty"`
	// FixRequest is the accepted fix (@f) whose commit HeadOID is (openspec/changes/archive/2026-12-17-tui-redesign
	// design-send.md 2.3), and FixCommits its commits over GitHub's head, oldest first:
	// approved with the whole. Left out without a fix, so that such an approval is the bytes
	// it was before.
	FixRequest string   `json:"fix_request,omitempty"`
	FixCommits []string `json:"fix_commits,omitempty"`
}

// PushPayload is the push of an approval to respond.
func (p RespondPayload) PushPayload() PushPayload {
	return PushPayload{PushURL: p.PushURL, Remote: p.Remote, Branch: p.Branch, OID: p.HeadOID, PushRuns: p.PushRuns}
}

// whole are the values the whole approval may not change.
func (p RespondPayload) whole(viewerID string) []any {
	runs := ""
	if p.Push {
		runs = p.PushRuns
	}
	w := []any{"respond_pr", strings.ToLower(p.Owner), strings.ToLower(p.Name), p.Number, p.PRNodeID, p.PushURL,
		p.Branch, p.HeadOID, p.GitHubOID, p.Push, runs, viewerID}
	if p.Mode != "" { // as it was before there was a send mode, when sent at once
		w = append(w, "send_mode", p.Mode, p.PendingCommit)
	}
	if p.FixRequest != "" || len(p.FixCommits) > 0 { // as it was before there were fixes
		w = append(w, "fix", p.FixRequest, p.FixCommits)
	}
	return w
}

// ModePending is RespondPayload.Mode stacking the replies on the viewer's pending review.
const ModePending = review.SendModePending

// IsPending reports whether the approval stacks its replies on the pending review.
func (p RespondPayload) IsPending() bool { return p.Mode == ModePending }

// own are the operation's own values.
func (p RespondPayload) own(k Kind) []any {
	switch k {
	case KindReply:
		if p.Pending {
			return []any{string(k), p.ThreadNodeID, p.ReplyID, p.Body, "pending"}
		}
		return []any{string(k), p.ThreadNodeID, p.ReplyID, p.Body}
	case KindComment, KindReviewBody:
		return []any{string(k), p.ReplyID, p.Body}
	case KindResolve:
		return []any{string(k), p.ThreadNodeID}
	case KindRequest:
		rs := make([]any, 0, len(p.Reviewers))
		for _, r := range p.Reviewers {
			rs = append(rs, []any{r.ID, r.Login})
		}
		if len(p.Teams) == 0 { // as it was before there were teams
			return []any{string(k), rs}
		}
		ts := make([]any, 0, len(p.Teams))
		for _, t := range p.Teams {
			ts = append(ts, []any{t.ID, t.Slug})
		}
		return []any{string(k), rs, ts}
	}
	return []any{string(k)}
}

// RespondDigest is the fingerprint of an operation of kind k of an approval to respond: the
// SHA-256 of the whole approval's values and the operation's own, in a fixed order.
func RespondDigest(k Kind, p RespondPayload, viewerID string) string {
	b, err := json.Marshal([]any{p.whole(viewerID), p.own(k)})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// RespondChanges are what differs from approved a to now b, in words, in i18n.Default().
func RespondChanges(k Kind, a, b RespondPayload) []string {
	return RespondChangesIn(i18n.Default(), k, a, b)
}

// RespondChangesIn is RespondChanges in l.
func RespondChangesIn(l i18n.Lang, k Kind, a, b RespondPayload) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) || a.Number != b.Number || a.PRNodeID != b.PRNodeID {
		out = append(out, "PR")
	}
	if a.PushURL != b.PushURL {
		out = append(out, tChPushURL.In(l))
	}
	if a.Branch != b.Branch || a.HeadOID != b.HeadOID {
		out = append(out, tChLocalHead.F(l, ShortLabel(l, a.HeadOID), ShortLabel(l, b.HeadOID)))
	}
	if a.GitHubOID != b.GitHubOID {
		out = append(out, tChGitHubHead.F(l, ShortLabel(l, a.GitHubOID), ShortLabel(l, b.GitHubOID)))
	}
	if a.Push != b.Push || (a.Push && a.PushRuns != b.PushRuns) {
		out = append(out, tChPushRuns.In(l))
	}
	if a.Mode != b.Mode {
		out = append(out, tChMode.In(l))
	}
	if a.FixRequest != b.FixRequest || fmt.Sprint(a.FixCommits) != fmt.Sprint(b.FixCommits) {
		out = append(out, tChFix.In(l))
	}
	if a.PendingCommit != b.PendingCommit {
		out = append(out, tChPendingReview.In(l))
	}
	switch k {
	case KindReply, KindComment, KindReviewBody:
		if a.Pending != b.Pending {
			out = append(out, tChMode.In(l))
		}
		if a.ThreadNodeID != b.ThreadNodeID {
			out = append(out, tChThread.In(l))
		}
		if a.ReplyID != b.ReplyID || a.Body != b.Body {
			out = append(out, tChReplyBody.In(l))
		}
	case KindResolve:
		if a.ThreadNodeID != b.ThreadNodeID {
			out = append(out, tChResolveThread.In(l))
		}
	case KindRequest:
		if fmt.Sprint(a.Reviewers) != fmt.Sprint(b.Reviewers) || fmt.Sprint(a.Teams) != fmt.Sprint(b.Teams) {
			out = append(out, tChReviewers.In(l))
		}
	}
	return out
}

// signedV2 is the signed message of an operation of an approval other than publish_pr
// (design.md 6.2).
func signedV2(o Op) []byte {
	var payload any = o.Respond
	akind := o.ApprovalKind
	switch {
	case akind == ApprovalMerge:
		payload = o.Merge
	case akind == ApprovalPublishStack:
		payload = o.PublishStack
	case akind == ApprovalReview:
		payload = o.Review
	case akind == ApprovalEdit:
		payload = o.Edit
	case akind == ApprovalArtifact:
		payload = o.Artifact
	case akind == ApprovalPublish || akind == "": // its review request (openspec/changes/archive/2026-12-05-request-reviewers 4.3)
		payload, akind = o.Request, ApprovalPublish
	}
	b, err := json.Marshal([]any{"yugao-approval-v2", string(akind), o.ID, o.ApprovalID, o.ChangeID, o.Seq,
		string(o.Kind), o.Target, o.Marker, string(o.ApprovedBy), o.ApprovedAt.UTC().UnixNano(), o.Digest, o.Viewer.ID,
		o.Viewer.Login, payload})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	return b
}

// MaxRespondOps is how many operations one approval to respond may send besides its push
// (ADR 0103 の 6).
const MaxRespondOps = 20

// MaxFixLinks is how many links to fix commits one reply gets (design.md 8 章).
const MaxFixLinks = 10

// MaxSentBody is the most a reply or a comment may be on GitHub (6.3).
const MaxSentBody = 65536

var (
	// ErrTooManyOps is an approval of more operations than MaxRespondOps.
	ErrTooManyOps = i18n.Errorf(tTooManyOps, MaxRespondOps)
	// ErrBodyTooLong is a reply longer than GitHub takes, the links and the marker counted.
	ErrBodyTooLong = i18n.Errorf(tBodyTooLong, MaxSentBody)
	// ErrNothingToSend is an approval with nothing to send.
	ErrNothingToSend = i18n.Errorf(tNothingToSend)
)

// CommitURL is the URL of commit oid in pull request number of owner/name, made by yugao
// from the signed link and the oid (design.md 6.3, 決めたこと 4).
func CommitURL(owner, name string, number int, oid string) string {
	return fmt.Sprintf("https://github.com/%s/%s/pull/%d/commits/%s", owner, name, number, oid)
}

// ReplyBody is what a reply sends but its marker (design.md 6.3, design-github.md 1 章):
// the draft without what reads as a marker, then a line linking each fix commit in l
// ("Fixed in [short](url)" in English, "修正: [short](url)" in Japanese; at most
// MaxFixLinks; their oids are whole and checked by the caller).
func ReplyBody(l i18n.Lang, draft, owner, name string, number int, fixes []string) string {
	b := strings.TrimRight(StripMarkers(draft), " \t\r\n")
	if len(fixes) > MaxFixLinks {
		fixes = fixes[:MaxFixLinks]
	}
	var links []string
	for _, oid := range fixes {
		links = append(links, tFixLink.F(l, Short(oid), CommitURL(owner, name, number, oid)))
	}
	if len(links) == 0 {
		return b
	}
	if b == "" {
		return strings.Join(links, "\n")
	}
	return b + "\n\n" + strings.Join(links, "\n")
}

// CheckSent reports whether body with a marker fits on GitHub (counted in bytes, which are
// never fewer than characters) and is text.
func CheckSent(body string) error {
	if !utf8.ValidString(body) || len(body)+len(Marker(strings.Repeat("x", TokenLen)))+2 > MaxSentBody {
		return ErrBodyTooLong
	}
	return nil
}

// RespondOp is one operation an approval to respond is to have, before ids are given.
type RespondOp struct {
	Kind   Kind
	Target string // the thread's id here (reply, comment, resolve)
	ID     string // the operation's id
	Token  string // the marker's token (reply, comment)
	// ThreadNodeID, ReplyID, Body and Reviewers are the operation's own payload.
	ThreadNodeID string
	ReplyID      string
	Body         string
	Reviewers    []Reviewer
	Teams        []TeamReviewer
}

// RespondApproval is what NewRespondApproval needs.
type RespondApproval struct {
	ChangeID   string
	ApprovalID string
	By         actor.Actor
	At         time.Time
	Viewer     Viewer
	Whole      RespondPayload // the whole approval's values (Push: PushID is used)
	PushID     string
	// PendingID is the id of the operation that finds or makes the viewer's pending review,
	// used when Whole is ModePending and something is stacked on it (design-pending.md 2 章).
	PendingID string
	Ops       []RespondOp // in any order: they are put in the order they are sent
}

// sendOrder is where each kind goes in an approval to respond (design.md 6.1; the pending
// review after the push and before the replies, design-pending.md 2 章).
func sendOrder(k Kind) int {
	switch k {
	case KindPush:
		return 0
	case KindPendingReview:
		return 1
	case KindReply:
		return 2
	case KindComment, KindReviewBody:
		return 3
	case KindResolve:
		return 4
	case KindRequest:
		return 5
	}
	return 6
}

// ErrCommentPending is a comment on the pull request in an approval stacked on the pending
// review: the conversation's reply goes to the pending review's body (review_body).
var ErrCommentPending = errors.New("outbox: a comment on the pull request in an approval to the pending review")

// NewRespondApproval is the operations of an approval to respond, pending, in the order
// they are sent (design.md 6.1): the push (when Whole.Push), the replies, the comment, the
// resolves, the review request. Only the user approves (ADR 0101). With Whole.Mode
// ModePending (design-pending.md 2・3 章), the operation finding or making the pending
// review comes after the push, the replies are stacked on it (Pending), and the
// conversation's reply is its body (review_body, never a comment).
func NewRespondApproval(a RespondApproval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApproveRespond); err != nil {
		return nil, err
	}
	if len(a.Ops) > MaxRespondOps {
		return nil, ErrTooManyOps
	}
	if len(a.Ops) == 0 && !a.Whole.Push {
		return nil, ErrNothingToSend
	}
	whole := a.Whole
	whole.ThreadNodeID, whole.ReplyID, whole.Body, whole.Reviewers, whole.Teams, whole.Pending = "", "", "", nil, nil, false
	if !ValidBodyLang(whole.Lang) {
		return nil, ErrBadLang
	}
	if !whole.Push {
		whole.PushRuns = ""
	}
	if (whole.FixRequest != "") != (len(whole.FixCommits) > 0) || (whole.FixRequest != "" && !whole.Push) {
		return nil, fmt.Errorf("outbox: a fix without its push or its commits")
	}
	pending := whole.IsPending()
	switch {
	case whole.Mode != "" && !pending:
		return nil, fmt.Errorf("outbox: a send mode %q", whole.Mode)
	case !pending:
		whole.PendingCommit = ""
	}
	order := make([]RespondOp, 0, len(a.Ops)+1)
	stacked := false
	for _, r := range a.Ops {
		switch {
		case r.Kind == KindPendingReview:
			return nil, fmt.Errorf("outbox: an operation of kind %q given", r.Kind)
		case r.Kind == KindComment && pending:
			return nil, ErrCommentPending
		case r.Kind == KindReviewBody && !pending:
			return nil, fmt.Errorf("outbox: a review body sent at once")
		case r.Kind == KindReply || r.Kind == KindReviewBody:
			stacked = stacked || pending
		}
		order = append(order, r)
	}
	if stacked {
		// The pending review is found or made first; nothing is stacked without one.
		order = append(order, RespondOp{Kind: KindPendingReview, ID: a.PendingID})
	}
	// Stable by kind: the replies keep the order given.
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && sendOrder(order[j].Kind) < sendOrder(order[j-1].Kind); j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	base := Op{ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalRespond, ApprovedBy: a.By,
		ApprovedAt: a.At, Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	var out []Op
	seq := 0
	if whole.Push {
		seq++
		o := base
		p := whole
		o.ID, o.Seq, o.Kind, o.Respond = a.PushID, seq, KindPush, &p
		o.Digest = RespondDigest(KindPush, p, a.Viewer.ID)
		out = append(out, o)
	}
	comments := 0
	for _, r := range order {
		if !KindOf(ApprovalRespond, r.Kind) || r.Kind == KindPush {
			return nil, fmt.Errorf("outbox: an operation of kind %q to respond", r.Kind)
		}
		p := whole
		switch r.Kind {
		case KindPendingReview:
			if r.ID == "" {
				return nil, fmt.Errorf("outbox: the pending review's operation has no id")
			}
		case KindReply, KindComment, KindReviewBody:
			if !ValidToken(r.Token) {
				return nil, ErrBadToken
			}
			if err := CheckSent(r.Body); err != nil {
				return nil, err
			}
			p.ReplyID, p.Body = r.ReplyID, r.Body
			if r.Kind == KindReply {
				p.ThreadNodeID, p.Pending = r.ThreadNodeID, pending
			} else if comments++; comments > 1 {
				return nil, fmt.Errorf("outbox: two comments on the pull request in one approval")
			}
		case KindResolve:
			p.ThreadNodeID = r.ThreadNodeID
		case KindRequest:
			users, teams, err := CheckReviewers(r.Reviewers, r.Teams)
			if err != nil {
				return nil, err
			}
			p.Reviewers, p.Teams = users, teams
		}
		seq++
		o := base
		o.ID, o.Seq, o.Kind, o.Target, o.Respond = r.ID, seq, r.Kind, r.Target, &p
		if r.Kind == KindReply || r.Kind == KindComment || r.Kind == KindReviewBody {
			o.Marker = r.Token
		}
		o.Digest = RespondDigest(r.Kind, p, a.Viewer.ID)
		out = append(out, o)
	}
	return out, nil
}

// Seen is what a look at a reply's (or a resolve's) target read on GitHub (design.md 6.2,
// 6.5): where the thread is, whether it can be replied to, and its latest comments.
type Seen struct {
	Failed        *Report // the look failed: not reached, or another error
	Found         bool    // the thread (or the pull request) is there
	PullRequestID string  // the pull request it is of
	// BaseBranch is the name of that pull request's base on GitHub now (#367): an operation
	// is not sent to a pull request whose base is another than the link's (BaseCheck).
	BaseBranch string
	Open       bool // the pull request is open and not locked
	CanReply   bool
	Resolved   bool
	Comments   []Posted
	At         time.Time // GitHub's time of the answer
	// Pending is the viewer's pending review as GitHub has it now, read by a look for a
	// review body (design-pending.md 3 章): nil when there is none. Comments are then the
	// bodies of the viewer's submitted reviews.
	Pending *PendingReview
	// HeadOID is the pull request's head on GitHub, read by a look for an operation of an
	// approval to review (openspec/changes/archive/2026-12-06-review-others design-review.md 3.2): "" when not
	// of an oid's form.
	HeadOID string
	// StarterID is the node id of who wrote a review thread's first comment ("" when not a
	// user, or not read): only the viewer's thread is resolved (design-review.md 4.3).
	StarterID string
	// StarterCommentID is the node id of that first comment: a resolve goes only when it is
	// the one the store recorded as the thread's start (review.StarterRecorded).
	StarterCommentID string
}

// PendingReview is the viewer's pending review as read on GitHub (design-pending.md 2 章).
// ID is what the operations stacked on it are added to; it is read again before each.
type PendingReview struct {
	ID       string
	Body     string
	CommitID string // its commit's oid ("" when not of its form)
	Comments int    // how many comments it has
}

// Posted is one comment a look for a reply read on GitHub.
type Posted struct {
	NodeID    string
	URL       string
	AuthorID  string
	Body      string
	CreatedAt time.Time
	// State is a review's (a look for a submitted review, design.md 3.3): "" for a comment.
	State string
}

// Verdict is what a look for a reply or a comment says to do (design.md 6.5 の 3).
type Verdict int

const (
	SendNow  Verdict = iota // not found, never sent or sent a minute ago or more: send
	WaitMore                // not found, sent less than a minute ago: next time
	FoundIt                 // found: done, with Result
	HoldIt                  // another operation's reply of another body was found: held
)

// FoundOp is another operation whose marker a look found: it is recorded done.
type FoundOp struct {
	Op     Op
	Result Result
	// Pending: found in the viewer's pending review (not submitted).
	Pending bool
}

// Collation is what a look for reply o found.
type Collation struct {
	Verdict Verdict
	Result  Result    // FoundIt
	Others  []FoundOp // the other operations found sent
	Why     string    // HoldIt: why, when not ErrSentBefore (in i18n.Default())
	Hold    HoldWhy   // HoldIt: the kind of Why, to compare instead of its words
}

// HoldWhy is the kind of a Collation's Why (Issue #46: compared as a value).
type HoldWhy int

const (
	HoldOther         HoldWhy = iota // ErrSentBefore (Why ""), ErrSubmitPending
	HoldPendingGone                  // ErrPendingGone
	HoldPendingBody                  // ErrPendingBody
	HoldPendingNoBody                // ErrPendingNoBody
)

// CollateBody looks for review body o (design-pending.md 3 章) in the viewer's pending
// review (pending, nil when there is none) and in the bodies of the viewer's submitted
// reviews: found as Collate finds a reply. A body goes on GitHub only with the pending
// review made for it (pending_review), so one not found is never sent: it is held (the
// review is gone, has no body GitHub lets be put, or its body is someone's writing or
// another approval's).
func CollateBody(o Op, others []Op, pending *PendingReview, submitted []Posted, now time.Time) Collation {
	bodies := append([]Posted(nil), submitted...)
	if pending != nil {
		bodies = append(bodies, Posted{NodeID: pending.ID, AuthorID: o.Viewer.ID, Body: pending.Body, CreatedAt: now})
	}
	col := Collate(o, others, bodies, now)
	if col.Verdict != SendNow && col.Verdict != WaitMore {
		return col
	}
	l := i18n.Default()
	switch {
	case pending == nil:
		col.Verdict, col.Why, col.Hold = HoldIt, ErrPendingGone.In(l), HoldPendingGone
	case strings.TrimSpace(pending.Body) != "":
		col.Verdict, col.Why, col.Hold = HoldIt, ErrPendingBody.In(l), HoldPendingBody
	default:
		col.Verdict, col.Why, col.Hold = HoldIt, ErrPendingNoBody.In(l), HoldPendingNoBody
	}
	return col
}

// Collate looks for reply (or comment) o among comments, read of its thread (or of the
// pull request), design.md 6.5: only those of o's viewer, whose body ends with the marker
// of o or of one of others (the change's operations of the same target not done, discarded
// ones too). now is GitHub's time.
func Collate(o Op, others []Op, comments []Posted, now time.Time) Collation {
	byToken := map[string]Op{}
	for _, x := range others {
		if x.ID != o.ID && x.Marker != "" && x.State != Done && (x.Target == o.Target || ShareDrafts(x, o)) && x.ChangeID == o.ChangeID {
			byToken[x.Marker] = x
		}
	}
	var out Collation
	var mine *Posted
	for i := range comments {
		c := comments[i]
		if c.AuthorID == "" || c.AuthorID != o.Viewer.ID {
			continue
		}
		tok, ok := MarkerAtEnd(c.Body)
		if !ok {
			continue
		}
		if tok == o.Marker && mine == nil {
			mine = &comments[i]
			continue
		}
		if x, ok := byToken[tok]; ok {
			out.Others = append(out.Others, FoundOp{Op: x, Result: Result{NodeID: c.NodeID, URL: c.URL, At: c.CreatedAt,
				Pending: x.Kind == KindReply && c.State == "PENDING"},
				Pending: c.State == "PENDING"})
			delete(byToken, tok)
		}
	}
	switch {
	case mine != nil:
		// A reply found in the viewer's pending review (GitHub stacks one sent without a
		// review's id there, #37) is recorded stacked.
		out.Verdict, out.Result = FoundIt, Result{NodeID: mine.NodeID, URL: mine.URL, At: mine.CreatedAt,
			Pending: o.Kind == KindReply && mine.State == "PENDING"}
	case len(out.Others) > 0:
		out.Verdict = HoldIt
		for _, f := range out.Others {
			if f.Pending && f.Op.Kind == KindSubmitReview {
				out.Why = ErrSubmitPending.In(i18n.Default())
			}
			if sameDraft(f.Op, o) {
				out.Verdict, out.Result = FoundIt, f.Result
				break
			}
		}
	case o.FirstSentAt.IsZero() || !now.Before(o.FirstSentAt.Add(ResendAfter)):
		out.Verdict = SendNow
	default:
		out.Verdict = WaitMore
	}
	return out
}

// InFlight reports whether o, an operation sending a reply, keeps its draft from changing
// (design.md 4.4): pending or sending, or not discarded and to be looked for.
func InFlight(o Op) bool {
	if o.Kind != KindReply && o.Kind != KindComment && o.Kind != KindReviewBody && o.Kind != KindSubmitReview &&
		o.Kind != KindReviewThread {
		return false
	}
	switch o.State {
	case Pending, Sending:
		return true
	case Done, Discarded:
		return false
	}
	return o.Verify
}
