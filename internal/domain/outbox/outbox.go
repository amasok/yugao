// Package outbox holds the rules of sending to GitHub (docs/design/aggregates.md, the
// outbox): an approval is one or more operations (to open a pull request: a push of the
// branch, then its making), each with the fingerprint of what the user approved, a state and
// how many times it was tried. Nothing reaches GitHub but an operation the user approved in
// the TUI or in the browser (ADR 0100, 0112).
//
// The functions here decide; they read no files, run no git and make no random values.
// The use cases load the operations, call these inside one transaction and save them; the
// sender (internal/ghsync) does what one operation asks.
//
// Each kind of approval has its payload, its fingerprint (Digest) and the words of what
// changed (*Changes) in a file of its own (respond.go, review.go, merge.go, edit.go, ...).
// Every field of a payload goes into both, or is left out with the reason written
// (digest_fields_test.go). An operation is sent only as a Verified, which only Verify makes
// (verified.go) and which holds a copy down to the payload (clone.go); in production only
// app's approval_core.go calls Verify (archtest/verified_test.go).
package outbox

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Kind is what an operation does on GitHub.
type Kind string

const (
	KindPush     Kind = "push_branch" // git push of the approved commit (seq 1)
	KindCreatePR Kind = "create_pr"   // createPullRequest (seq 2)
	// The kinds of an approval to respond (openspec/changes/archive/2026-12-04-review-response design.md 6.1).
	KindReply   Kind = "reply_thread"    // addPullRequestReviewThreadReply
	KindComment Kind = "comment_pr"      // addComment on the pull request (the conversation's reply)
	KindResolve Kind = "resolve_thread"  // resolveReviewThread
	KindRequest Kind = "request_reviews" // requestReviews (union)
	KindMerge   Kind = "merge_pr"        // mergePullRequest (stage 4)
	// KindDeleteBranch removes GitHub's branch after the merge (openspec/changes/archive/2026-12-23-pr-followup
	// design-merge.md 4 章), only while it is at the head merged.
	KindDeleteBranch Kind = "delete_branch"
	// The kinds that stack an approval to respond on the viewer's pending review
	// (openspec/changes/archive/2026-12-06-review-others design-pending.md 2・3 章).
	KindPendingReview Kind = "pending_review" // find the viewer's pending review, or addPullRequestReview without an event
	KindReviewBody    Kind = "review_body"    // updatePullRequestReview: the conversation's reply as the pending review's body
)

// ApprovalKind is what an approval is for (design.md 3.3): the kinds of operations it may
// have and how they are signed go by it.
type ApprovalKind string

const (
	ApprovalPublish ApprovalKind = "publish_pr" // the first stage's: push and make the pull request
	ApprovalRespond ApprovalKind = "respond_pr" // push, replies, a comment, resolves, a review request
	ApprovalMerge   ApprovalKind = "merge_pr"
)

// KindOf reports whether an operation of kind k may be in an approval of kind a (the
// store's CHECK of the pair). "" is the first stage's publish_pr, as SignedMessage has it;
// the store reads no operation as "" and writes none, and the sender sends none.
func KindOf(a ApprovalKind, k Kind) bool {
	switch a {
	case ApprovalPublish, "":
		// The review request after the pull request is made (openspec/changes/archive/2026-12-05-request-reviewers
		// design.md 4.3).
		return k == KindPush || k == KindCreatePR || k == KindRequest
	case ApprovalRespond:
		return k == KindPush || k == KindReply || k == KindComment || k == KindResolve || k == KindRequest ||
			k == KindPendingReview || k == KindReviewBody
	case ApprovalMerge:
		return k == KindMerge || k == KindDeleteBranch
	case ApprovalReview:
		// openspec/changes/archive/2026-12-06-review-others design.md 3.1, design-review.md 3.1・4.3.
		return k == KindReply || k == KindResolve || k == KindSubmitReview || k == KindPendingReview ||
			k == KindReviewThread || k == KindReviewBody
	case ApprovalEdit:
		// openspec/changes/archive/2026-12-15-pr-edit design.md 5.1.
		return k == KindUpdatePR
	case ApprovalArtifact:
		// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 1 章.
		return k == KindPutArtifact
	case ApprovalPublishStack:
		// openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4.2.
		return k == KindPublishStack
	}
	return false
}

// State is an operation's state (aggregates.md, the outbox's 4).
type State string

const (
	Pending   State = "pending"   // approved, waiting to be sent
	Sending   State = "sending"   // being sent (a process holds the send lock)
	Done      State = "done"      // sent (or found sent)
	Failed    State = "failed"    // refused, or tried MaxAttempts times
	Held      State = "held"      // what was approved changed: it needs a new approval
	Discarded State = "discarded" // dropped by the user, or by a new approval
	// Waiting: GitHub took what was asked and is at it (the merge of a stack,
	// openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.2). Unlike one sending it is not put back
	// to be sent, and unlike one pending it cannot be thrown away: only what GitHub says of it
	// ends it.
	Waiting State = "waiting"
)

// Unfinished reports whether s is a state an operation is not finished in: a change with
// such an operation gets no new approval (but held and failed ones may be approved again).
func (s State) Unfinished() bool {
	return s == Pending || s == Sending || s == Waiting || s == Held || s == Failed
}

// Finished reports whether s ends an operation (done or discarded).
func (s State) Finished() bool { return s == Done || s == Discarded }

// The ids and the marker.
const (
	PrefixOp       = "op_"
	PrefixApproval = "apv_"
	// TokenLen is the length of a marker's random token.
	TokenLen = 22
	// MaxAttempts is how many counted tries make an operation failed (design.md 7.4).
	MaxAttempts = 5
	// ResendAfter is how long after a create was first sent a create not found may be
	// sent again (design.md 7.3 の 7).
	ResendAfter = time.Minute
	// MaxMessage is the most characters of a message kept with an operation.
	MaxMessage = 200
)

// Viewer is the GitHub account of the token.
type Viewer struct {
	ID    string
	Login string
}

// Fingerprint is what the user approved (design.md 7.1): the confirmation screen's
// values, read again from git and the store before each send.
type Fingerprint struct {
	Owner, Name string // the repository (repo_meta)
	PushURL     string // git remote get-url --push
	BaseBranch  string
	BaseOID     string // refs/remotes/<remote>/<base>
	HeadBranch  string
	HeadOID     string // refs/heads/<head>
	Title, Body string
	Draft       bool
	ViewerID    string
	PushRuns    string // the digest of what runs on push (PushRunsDigest)
	// TaskLink is the Asana task's link the user left in the body ("" none): put at the
	// body's end when the pull request is made (WithTaskLink).
	TaskLink string
	// Lang is the language of headings added to the PR body when sent ("" English, "ja"
	// Japanese; openspec/changes/archive/2026-12-20-i18n/design-github.md 2 章).
	Lang string
}

// Digest is the SHA-256 of f's values in a fixed order, as hex. Without a TaskLink or Lang
// it is what it was before there were any: the approvals queued then still match.
func (f Fingerprint) Digest() string {
	vals := []any{"publish_pr", f.Owner, f.Name, f.PushURL, f.BaseBranch, f.BaseOID,
		f.HeadBranch, f.HeadOID, f.Title, f.Body, f.Draft, f.ViewerID, f.PushRuns}
	if f.TaskLink != "" {
		vals = append(vals, f.TaskLink)
	}
	if f.Lang != "" {
		vals = append(vals, "lang", f.Lang)
	}
	b, err := json.Marshal(vals)
	if err != nil {
		panic("outbox: " + err.Error()) // strings and a bool always marshal
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Changes are what differs from approved a to now b, in words (for "承認したあとに内容が変わりました"),
// in i18n.Default().
func Changes(a, b Fingerprint) []string { return ChangesIn(i18n.Default(), a, b) }

// ChangesIn is Changes in l.
func ChangesIn(l i18n.Lang, a, b Fingerprint) []string {
	var out []string
	if !strings.EqualFold(a.Owner, b.Owner) || !strings.EqualFold(a.Name, b.Name) {
		out = append(out, tChRepository.In(l))
	}
	if a.PushURL != b.PushURL {
		out = append(out, tChPushURL.In(l))
	}
	if a.BaseBranch != b.BaseBranch || a.BaseOID != b.BaseOID {
		out = append(out, tChBase.F(l, ShortLabel(l, a.BaseOID), ShortLabel(l, b.BaseOID)))
	}
	if a.HeadBranch != b.HeadBranch || a.HeadOID != b.HeadOID {
		out = append(out, tChHead.F(l, ShortLabel(l, a.HeadOID), ShortLabel(l, b.HeadOID)))
	}
	if a.Title != b.Title {
		out = append(out, tChTitle.In(l))
	}
	if a.Body != b.Body {
		out = append(out, tChBody.In(l))
	}
	if a.Draft != b.Draft {
		out = append(out, "draft")
	}
	if a.ViewerID != b.ViewerID {
		out = append(out, tChViewer.In(l))
	}
	if a.PushRuns != b.PushRuns {
		out = append(out, tChPushRuns.In(l))
	}
	if a.TaskLink != b.TaskLink {
		out = append(out, tChTask.In(l))
	}
	if a.Lang != b.Lang {
		out = append(out, tChBodyLang.In(l))
	}
	return out
}

// PushRun is one thing that runs, or changes where git sends, when the branch is pushed
// (design.md 7.5): a hook, or a git setting. The confirmation screen shows them; their
// digest is in the fingerprint.
type PushRun struct {
	Kind   string `json:"kind"`   // RunHook or RunConfig
	Name   string `json:"name"`   // the hook's path, or the setting's key
	Value  string `json:"value"`  // the hook's size and SHA-256, or the setting's value
	Scope  string `json:"scope"`  // the setting's scope (local, worktree, global, system, command); "" for a hook
	Origin string `json:"origin"` // the file the setting is in
	InRepo bool   `json:"in_repo"`
}

const (
	RunHook   = "hook"
	RunConfig = "config"
	RunFile   = "file" // a file the fast-forward compares (info/sparse-checkout): its SHA-256
)

// PushRunsDigest is the SHA-256 of runs as hex, in an order of their own (so that the
// order git lists them in does not matter).
func PushRunsDigest(runs []PushRun) string {
	sorted := slices.Clone(runs)
	slices.SortFunc(sorted, func(a, b PushRun) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Origin, b.Origin),
			cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Value, b.Value))
	})
	if sorted == nil {
		sorted = []PushRun{}
	}
	b, err := json.Marshal(append([]any{"push_runs"}, toAny(sorted)...))
	if err != nil {
		panic("outbox: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func toAny(runs []PushRun) []any {
	out := make([]any, len(runs))
	for i, r := range runs {
		out[i] = r
	}
	return out
}

// SignedMessage is what an approval's signature covers of o (design.md 7.5 の 2): the
// columns that never change after the approval, the payload and fingerprint among them.
// The state, the tries, verify and the result are not in it: they change as it is sent.
//
// An operation of the first stage's approval (publish_pr) is signed as it was then
// (yugao-approval-v1), so that the stores moved to migration 5 still check; the others are
// signed with their approval's kind and target (yugao-approval-v2, design.md 6.2), and so
// is the review request of an approval to publish (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 4.3): its push and create stay v1's.
func SignedMessage(o Op) []byte {
	if (o.ApprovalKind != ApprovalPublish && o.ApprovalKind != "") || o.Kind == KindRequest {
		return signedV2(o)
	}
	var payload any = o.Push
	if o.Kind == KindCreatePR {
		payload = o.Create
	}
	b, err := json.Marshal([]any{"yugao-approval-v1", o.ID, o.ApprovalID, o.ChangeID, o.Seq, string(o.Kind),
		o.Marker, string(o.ApprovedBy), o.ApprovedAt.UTC().UnixNano(), o.Digest, o.Viewer.ID, o.Viewer.Login, payload})
	if err != nil {
		panic("outbox: " + err.Error())
	}
	return b
}

// ErrBadSignature is why an operation whose signature does not match is held.
var ErrBadSignature = i18n.Errorf(tBadSignature)

// Short is the first 7 characters of an oid, as a body sent to GitHub writes it: "" for
// none, the same in every language (design-github.md 1 章). ShortLabel is the one to show.
func Short(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

// ShortLabel is Short to show in l: "なし" / "none" for none.
func ShortLabel(l i18n.Lang, oid string) string {
	if oid == "" {
		return tNone.In(l)
	}
	return Short(oid)
}

// PushPayload is what a push sends: commit OID to refs/heads/<Branch> at PushURL. Remote
// is the remote's name, whose tracking ref is set afterwards.
type PushPayload struct {
	PushURL string `json:"push_url"`
	Remote  string `json:"remote"`
	Branch  string `json:"branch"`
	OID     string `json:"oid"`
	// PushRuns is the approved digest of what runs on push.
	PushRuns string `json:"push_runs"`
}

// CreatePayload is the pull request a create makes, with the rest of the approved
// fingerprint (to tell what changed) and the repository's node id.
type CreatePayload struct {
	PushURL string `json:"push_url"` // where the head was pushed (read again before the create)
	Owner   string `json:"owner"`
	Name    string `json:"name"`
	RepoID  string `json:"repo_id"`
	Base    string `json:"base"`
	BaseOID string `json:"base_oid"`
	Head    string `json:"head"`
	HeadOID string `json:"head_oid"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Draft   bool   `json:"draft"`
	// PushRuns is the approved digest of what runs on push.
	PushRuns string `json:"push_runs"`
	// TaskLink is the Asana task's link approved at the body's end: left out when there is
	// none, so that the payloads (and their signatures) of the approvals without one are
	// what they were before there was one.
	TaskLink string `json:"task_link,omitempty"`
	// Lang is the language of headings added to the PR body when sent ("" English, "ja"
	// Japanese; openspec/changes/archive/2026-12-20-i18n/design-github.md 2 章). Left out in English so the
	// approvals of earlier versions keep matching.
	Lang string `json:"lang,omitempty"`
}

// Result is what came of an operation: the pull request made, or why it stopped.
type Result struct {
	Number  int    `json:"number,omitempty"`
	NodeID  string `json:"node_id,omitempty"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message,omitempty"` // why it is held, failed or waiting (terminal-safe, ≤200 characters)
	Warning string `json:"warning,omitempty"` // done, with something to know (two pull requests found, no upstream)
	// At is GitHub's time of what was made (a reply's, a comment's) or done.
	At time.Time `json:"at,omitzero"`
	// Pending: a reply sent at once went to the viewer's pending review all the same (GitHub
	// adds a reply without a review's id to it): stacked, not seen by others until the Submit.
	Pending bool `json:"pending,omitempty"`
	// UnreadSince is since when GitHub, reached, gives no reading of what a waiting operation
	// waits for (zero: it was read at the last look).
	UnreadSince time.Time `json:"unread_since,omitzero"`
	// Through is how many of the lowest layers of a publish_stack have nothing left to send
	// (LayerThrough): a review is not asked for twice by one that goes on halfway. That a
	// layer's pull request is made is told by its change's signed link, not by this.
	Through int `json:"through,omitempty"`
	// Made is how many of the lowest layers of a publish_stack have their pull request
	// (LayerMade): their heads reached GitHub, whatever became of the rest. Nothing is sent,
	// or left out, by it.
	Made int `json:"made,omitempty"`
}

// Op is one operation of an approval.
type Op struct {
	ID         string
	ChangeID   string
	ApprovalID string
	// ApprovalKind is the approval's kind, always given: the store reads the first stage's
	// rows, which had none, as publish_pr's (their signed message is the same for both).
	ApprovalKind ApprovalKind
	Seq          int
	Kind         Kind
	// Target is the thread (its id here) a reply, a comment or a resolve is for.
	Target   string
	Push     *PushPayload     // KindPush of publish_pr
	Create   *CreatePayload   // KindCreatePR
	Respond  *RespondPayload  // every operation of respond_pr
	Merge    *MergePayload    // the operation of merge_pr
	Request  *RequestPayload  // KindRequest of publish_pr
	Review   *ReviewPayload   // every operation of review_pr
	Edit     *EditPayload     // the operation of edit_pr (#166)
	Artifact *ArtifactPayload // the operation of artifact_pr (#387)
	// PublishStack is the operation of publish_stack (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4 章).
	PublishStack *PublishStackPayload
	Digest       string
	ApprovedBy   actor.Actor
	ApprovedAt   time.Time
	Viewer       Viewer
	State        State
	Verify       bool   // the create may have been made: look for it before sending again
	Marker       string // the create's token
	Attempts     int
	FirstSentAt  time.Time // GitHub's time the create was first sent (zero before)
	Result       Result
	Signature    string // the host's HMAC of SignedMessage (hex)
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// RequestRef is GitHub's id of what was asked (Waiting; "" when it gave none: a merge
	// queue). It is not signed: what GitHub says of it is always checked on the pull requests.
	RequestRef string
	// LayerChanges are the changes the store's rows say the operation is of, from the bottom
	// (outbox_layers; none for an operation of one change). They are not signed: LayersMatch.
	LayerChanges []string
}

// Stacked reports whether what o made, once done, went to the viewer's pending review
// (not seen by others until it is submitted): the sender records it so and approval show
// reads it so (openspec/changes/archive/2026-12-18-hub-feed design.md 1.3). Of a respond_pr's (or a review's
// reply or resolve, sent as one of respond_pr's): the pending review's body, a reply
// approved to stack, or one GitHub added to the pending review all the same. Of a review's
// other operations: all but submit_review.
func Stacked(o Op) bool {
	switch {
	case o.Respond != nil:
		return o.Kind == KindReviewBody || o.Respond.Pending || o.Result.Pending
	case o.Review != nil:
		if o.Kind == KindReply || o.Kind == KindResolve {
			return o.Review.Pending || o.Result.Pending
		}
		return o.Kind != KindSubmitReview
	}
	return false
}

var (
	ErrNotPending = i18n.Errorf(tNotPending)
	ErrNotSending = i18n.Errorf(tNotSending)
	ErrNotFailed  = i18n.Errorf(tNotFailed)
	ErrFinished   = i18n.Errorf(tFinished)
	ErrSending    = i18n.Errorf(tSending)
	ErrWaiting    = i18n.Errorf(tWaiting)
	ErrBadToken   = i18n.Errorf(tBadToken)
	ErrBadLang    = i18n.Errorf(tBadBodyLang)
)

// BodyLang is the language code recorded in an approval payload for l: "" for English
// (so earlier approvals without a lang field stay English and keep their digest) and "ja"
// for Japanese (openspec/changes/archive/2026-12-20-i18n/design-github.md 2 章).
func BodyLang(l i18n.Lang) string {
	if l == i18n.En {
		return ""
	}
	return "ja"
}

// ParseBodyLang reports whether s is an accepted payload language code ("" for English,
// "ja" for Japanese). Any other value is rejected as a broken approval.
func ParseBodyLang(s string) (i18n.Lang, bool) {
	switch s {
	case "":
		return i18n.En, true
	case "ja":
		return i18n.Ja, true
	}
	return 0, false
}

// ValidBodyLang reports whether s is an accepted payload language code ("" or "ja").
func ValidBodyLang(s string) bool {
	_, ok := ParseBodyLang(s)
	return ok
}

// Approval is what NewApproval needs: the ids and token (made by the caller), who approved
// and when, the approved values and the repository's node id.
type Approval struct {
	ChangeID   string
	ApprovalID string
	PushID     string
	CreateID   string
	Token      string
	By         actor.Actor
	At         time.Time
	Remote     string
	RepoID     string
	Viewer     Viewer
	Values     Fingerprint
	// RequestID, Users and Teams are the review request after the pull request is made
	// (openspec/changes/archive/2026-12-05-request-reviewers design.md 4.4): none when no one is picked.
	RequestID string
	Users     []Reviewer
	Teams     []TeamReviewer
}

// ErrSameBranch is an approval to push to the branch the pull request would go into, or
// without a head or a base (review.ErrSameBranch is the change's; outbox does not import
// review).
var ErrSameBranch = i18n.Errorf(tSameBranch)

// NewApproval is the operations of an approval, pending: the push (seq 1) and the create
// (seq 2), with the same fingerprint, then the review request (seq 3) when reviewers are
// picked, with its own. Only the user may approve (ADR 0101).
func NewApproval(a Approval) ([]Op, error) {
	if err := actor.Check(a.By, actor.OpApprove); err != nil {
		return nil, err
	}
	if !ValidToken(a.Token) {
		return nil, ErrBadToken
	}
	v := a.Values
	// The push never goes to the base: it would land the commits without a review.
	if v.HeadBranch == "" || v.BaseBranch == "" || v.HeadBranch == v.BaseBranch {
		return nil, ErrSameBranch
	}
	if v.TaskLink != "" && !ValidTaskLink(v.TaskLink) {
		return nil, ErrBadTaskLink
	}
	if !ValidBodyLang(v.Lang) {
		return nil, ErrBadLang
	}
	d := v.Digest()
	base := Op{ChangeID: a.ChangeID, ApprovalID: a.ApprovalID, ApprovalKind: ApprovalPublish, Digest: d, ApprovedBy: a.By, ApprovedAt: a.At,
		Viewer: a.Viewer, State: Pending, CreatedAt: a.At, UpdatedAt: a.At}
	push := base
	push.ID, push.Seq, push.Kind = a.PushID, 1, KindPush
	push.Push = &PushPayload{PushURL: v.PushURL, Remote: a.Remote, Branch: v.HeadBranch, OID: v.HeadOID, PushRuns: v.PushRuns}
	create := base
	create.ID, create.Seq, create.Kind, create.Marker = a.CreateID, 2, KindCreatePR, a.Token
	create.Create = &CreatePayload{PushURL: v.PushURL, Owner: v.Owner, Name: v.Name, RepoID: a.RepoID, Base: v.BaseBranch, BaseOID: v.BaseOID,
		Head: v.HeadBranch, HeadOID: v.HeadOID, Title: v.Title, Body: v.Body, Draft: v.Draft, PushRuns: v.PushRuns, TaskLink: v.TaskLink, Lang: v.Lang}
	if len(a.Users) == 0 && len(a.Teams) == 0 {
		return []Op{push, create}, nil
	}
	users, teams, err := CheckReviewers(a.Users, a.Teams)
	if err != nil {
		return nil, err
	}
	if a.RequestID == "" || a.RequestID == a.PushID || a.RequestID == a.CreateID {
		return nil, errors.New("outbox: the review request has no id of its own")
	}
	req := base // signed as v2, which has the approval's kind
	req.ID, req.Seq, req.Kind = a.RequestID, 3, KindRequest
	req.Request = &RequestPayload{Owner: v.Owner, Name: v.Name, Users: users, Teams: teams}
	req.Digest = RequestDigest(*req.Request, a.Viewer.ID)
	return []Op{push, create, req}, nil
}

// Approved is the fingerprint an approval's operations hold (the push's and the create's
// payloads, and the viewer).
func Approved(ops []Op) Fingerprint {
	var f Fingerprint
	for _, o := range ops {
		f.ViewerID = o.Viewer.ID
		switch {
		case o.Push != nil:
			f.PushURL, f.HeadBranch, f.HeadOID, f.PushRuns = o.Push.PushURL, o.Push.Branch, o.Push.OID, o.Push.PushRuns
		case o.Create != nil:
			c := o.Create
			f.PushURL, f.PushRuns = c.PushURL, c.PushRuns
			f.Owner, f.Name, f.BaseBranch, f.BaseOID = c.Owner, c.Name, c.Base, c.BaseOID
			f.HeadBranch, f.HeadOID, f.Title, f.Body, f.Draft = c.Head, c.HeadOID, c.Title, c.Body, c.Draft
			f.TaskLink, f.Lang = c.TaskLink, c.Lang
		}
	}
	return f
}

// SafeToResend reports whether an operation of kind k may be sent again when it is not
// known whether it was done (design.md 6.1): a push may (it is checked on the remote
// first), and so may a resolve, a review request and the deletion of a branch (doing them
// twice does nothing more; the branch is read before each send, and deleted only at the
// approved head); a create, a reply, a comment and a merge may not (they are looked for
// first).
func SafeToResend(k Kind) bool {
	return k == KindPush || k == KindResolve || k == KindRequest || k == KindDeleteBranch
}

// FoundSent records an operation found done on GitHub by a look made for another (design.md
// 6.5 の 3: an earlier approval's reply whose marker is there): done, whatever state it was
// left in. One done already stays as it is.
func (o *Op) FoundSent(r Result, now time.Time) {
	if o.State == Done {
		return
	}
	o.State, o.Result = Done, r
	o.touch(now)
}

// Next is the operation of one approval to send now: the first, by seq, that is not
// finished. nil when all are finished. The caller sends it only when it is pending. The
// deletion of a layer's branch held or failed does not keep the other layers' from being
// sent: nothing of them waits for it (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 3.5).
func Next(ops []Op) *Op {
	stuck := func(o *Op) bool { return o.Kind == KindDeleteBranch && (o.State == Held || o.State == Failed) }
	var next *Op
	for i := range ops {
		o := &ops[i]
		if o.State.Finished() {
			continue
		}
		if next == nil || stuck(next) && !stuck(o) || stuck(next) == stuck(o) && o.Seq < next.Seq {
			next = o
		}
	}
	return next
}

func (o *Op) touch(now time.Time) { o.UpdatedAt = now }

// Recover puts an operation left sending (its process ended) back to pending, to be looked
// for before it is sent again.
func (o *Op) Recover(now time.Time) {
	if o.State != Sending {
		return
	}
	o.State, o.Verify = Pending, true
	o.touch(now)
}

// BeginSend marks a pending operation as being sent.
func (o *Op) BeginSend(now time.Time) error {
	if o.State != Pending {
		return ErrNotPending
	}
	o.State = Sending
	o.touch(now)
	return nil
}

// Succeed is a sent operation done, with what it made.
func (o *Op) Succeed(r Result, now time.Time) error {
	if o.State != Sending && o.State != Pending && o.State != Waiting {
		return ErrNotSending
	}
	o.State, o.Result = Done, r
	o.touch(now)
	return nil
}

// Wait records that GitHub took the operation and is at it: waiting, with GitHub's id of it.
// One waiting already keeps the id it has when none is given.
func (o *Op) Wait(ref, msg string, now time.Time) error {
	if o.State != Sending && o.State != Pending && o.State != Waiting {
		return ErrNotSending
	}
	if ref != "" || o.State != Waiting {
		o.RequestRef = ref
	}
	o.State, o.Verify = Waiting, true
	o.Result.Message = clipMsg(msg)
	o.touch(now)
	return nil
}

// NotReached is a send that surely did not reach GitHub: pending again, not counted.
func (o *Op) NotReached(msg string, now time.Time) {
	if o.State == Sending {
		o.State = Pending
	}
	o.Result.Message = clipMsg(msg)
	o.touch(now)
}

// Unknown is a create whose answer was lost: pending, to be looked for first, counted.
func (o *Op) Unknown(msg string, now time.Time) {
	o.Verify = true
	o.count(msg, now)
}

// TryAgain is a failure that may pass next time (not a refusal): pending, counted.
func (o *Op) TryAgain(msg string, now time.Time) { o.count(msg, now) }

func (o *Op) count(msg string, now time.Time) {
	if o.State == Waiting { // it was sent: only the look at it failed
		o.Result.Message = clipMsg(msg)
		o.touch(now)
		return
	}
	o.Attempts++
	o.Result.Message = clipMsg(msg)
	if o.Attempts >= MaxAttempts {
		o.State = Failed
	} else {
		o.State = Pending
	}
	o.touch(now)
}

// Refuse is GitHub (or git) refusing the operation: failed, with why. GitHub is no longer at
// a stack's merge then: what it waited for is over.
func (o *Op) Refuse(msg string, now time.Time) {
	o.State = Failed
	if o.Merge != nil && o.Merge.IsStack() {
		o.Verify = false
	}
	o.Result.Message = clipMsg(msg)
	o.touch(now)
}

// Hold stops an operation whose approved values changed (or whose viewer did) until the
// user approves again or discards it.
func (o *Op) Hold(msg string, now time.Time) {
	o.State = Held
	o.Result.Message = clipMsg(msg)
	o.touch(now)
}

// SentFirst records GitHub's time a create was first sent (only the first time).
func (o *Op) SentFirst(at time.Time) {
	if o.FirstSentAt.IsZero() {
		o.FirstSentAt = at
	}
}

// Retry puts a failed operation back to pending (the user's "もう一度"). Verify stays: a
// create that failed while not known to be made is looked for first.
func (o *Op) Retry(now time.Time) error {
	if o.State != Failed {
		return ErrNotFailed
	}
	o.State, o.Attempts = Pending, 0
	o.Result.Message = ""
	o.touch(now)
	return nil
}

// Discard drops an operation that is not finished and not being sent.
func (o *Op) Discard(now time.Time) error {
	switch o.State {
	case Sending:
		return ErrSending
	case Waiting:
		return ErrWaiting // GitHub does not take back what was asked
	case Done, Discarded:
		return ErrFinished
	}
	o.State = Discarded
	o.touch(now)
	return nil
}

// Outcome is what came of sending one operation, as the sender tells it.
type Outcome int

const (
	Sent      Outcome = iota // done (or found done)
	NotSent                  // surely did not reach: pending, not counted
	Unsure                   // may have been done (the answer was lost): pending + verify, counted
	Retryable                // failed, may pass next time: pending, counted
	Refused                  // refused: failed
	Moved                    // what was approved is not what is there (the remote branch moved): held
	// BaseMoved: GitHub changed the pull request's base since the change was linked (#367,
	// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章). Decided before anything is sent, and
	// only after the look for the operation did not find it on GitHub: it is thrown away
	// with the rest of its approval (never Apply'd: the sender discards them, with why).
	BaseMoved
	// Asked: GitHub took it and is at it: waiting, with Report.RequestRef.
	Asked
)

// ErrNotApplied is a report Apply does not take: BaseMoved, which discards the operation
// with its approval's rest.
var ErrNotApplied = errors.New("outbox: a base moved discards the approval, it is not applied to one operation")

// BaseCheck is what the base GitHub has now for an operation's pull request (github, read
// right before the send) says against recorded, the base of the change's signed link:
// decided, with BaseMoved, when it is another. An operation whose pull request has another
// base is never sent (design-base.md 3 章); a base not read at all ("") is another too.
func BaseCheck(recorded, github string) (r Report, decided bool) {
	if github == recorded {
		return Report{}, false
	}
	return Report{Outcome: BaseMoved, Message: tBaseMoved.In(i18n.Default())}, true
}

// Tried reports whether o may have reached GitHub: sent once, or left to be looked for. One
// not tried was surely never sent.
func (o Op) Tried() bool { return o.Verify || o.Attempts > 0 || !o.FirstSentAt.IsZero() }

// Note keeps why with an operation about to be discarded (terminal-safe, clipped as every
// message kept).
func (o *Op) Note(why string) { o.Result.Message = clipMsg(why) }

// Report is the sender's account of one operation.
type Report struct {
	Outcome Outcome
	Message string // why, in words (terminal-safe, ≤200 characters)
	Result  Result // what was made (Sent)
	Found   bool   // Sent: the pull request was found (an earlier send made it), not made now
	// Dropped: Refused because GitHub took a review request but dropped reviewers it will
	// drop again (not collaborators, the author): asking again the same is no use.
	Dropped bool
	// Edited: Sent by a rewrite's update, the pull request's title and body as GitHub
	// answered (memory only, never in the operation's result: the sender copies them as the
	// sync does, openspec/changes/archive/2026-12-15-pr-edit design.md 6.2). nil: no answer read.
	Edited *EditedText
	// Artifact: Sent by putting an artifact, the artifact as GitHub has it now, in the form
	// the sync copies it in (memory only, as Edited). nil: not read.
	Artifact *review.Artifact
	// OtherHead: Sent because the pull request was found merged at another head than the
	// one approved (memory only): nothing is removed after it (#258).
	OtherHead bool
	// MergeCommit is the commit a merge made on the base, as GitHub answered ("" when it did
	// not say; memory only: the cleanup of the same process goes to it, #258).
	MergeCommit string
	// Cleanup is why the deletion of GitHub's branch kept it: Sent, a check did not pass and
	// nothing was sent; Refused, GitHub refused it for this (#258).
	Cleanup review.CleanupReason
	// RequestRef is GitHub's id of what was Asked ("" when it gave none).
	RequestRef string
	// Stack is what became of the layers of a stack's merge (nil: nothing to record).
	Stack *StackResult
}

// Lookup is what a look for a create's pull request found (design.md 7.3 の 7).
type Lookup struct {
	Found    *Result // the pull request one of the change's creates made (the oldest)
	Other    int     // an open pull request from the branch that yugao did not make (its number)
	Complete bool    // every pull request since the create was first sent was read
	Failed   *Report // the look failed (not reached, or another error)
	Moved    bool    // the repository is not the one approved (its node id differs)
}

// Apply moves a sending (or, for a found create, pending) operation by r.
func (o *Op) Apply(r Report, now time.Time) error {
	switch r.Outcome {
	case Sent:
		return o.Succeed(r.Result, now)
	case NotSent:
		o.NotReached(r.Message, now)
	case Unsure:
		if SafeToResend(o.Kind) {
			o.TryAgain(r.Message, now)
		} else {
			o.Unknown(r.Message, now)
		}
	case Retryable:
		o.TryAgain(r.Message, now)
	case Refused:
		o.Refuse(r.Message, now)
	case Moved:
		o.Hold(r.Message, now)
	case BaseMoved:
		return ErrNotApplied
	case Asked:
		return o.Wait(r.RequestRef, r.Message, now)
	}
	return nil
}

var (
	// ErrNotLoggedIn is gh missing, not logged in, or its token refused.
	ErrNotLoggedIn = i18n.Errorf(tNotLoggedIn)
	// ErrNoGH is gh not installed.
	ErrNoGH = i18n.Errorf(tNoGH)
	// ErrOffline is GitHub (or the remote) not reached.
	ErrOffline = i18n.Errorf(tOffline)
)

// tokenRE: the marker's token, 22 letters and digits.
var tokenRE = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)

// ValidToken reports whether s is a marker's token.
func ValidToken(s string) bool { return tokenRE.MatchString(s) }

// Marker is the marker a create puts at the end of the body: <!-- yugao:op=<token> -->.
func Marker(token string) string { return "<!-- yugao:op=" + token + " -->" }

// StripMarkers takes every marker out of body (a marker a body brings is not yugao's):
// anything that reads as a marker, of any token, spaces and case. The patterns are the
// review package's, which compares a pull request's body with a proposal (#166).
func StripMarkers(body string) string { return review.StripMarkers(body) }

// StripOwnMarkers takes out of body only the markers written as yugao writes them: what is
// left tells whether the body hides something else from GitHub's screen (#42). A comment that
// only reads as a marker (other words inside it) is left.
func StripOwnMarkers(body string) string { return review.StripOwnMarkers(body) }

// WithMarker is body as a create sends it: without the markers it had, with token's at the
// end.
func WithMarker(body, token string) string {
	b := strings.TrimRight(StripMarkers(body), " \t\r\n")
	if b == "" {
		return Marker(token)
	}
	return b + "\n\n" + Marker(token)
}

// endMarkerRE is a marker at the end of a body (after which only spaces).
var endMarkerRE = regexp.MustCompile(`<!-- yugao:op=([A-Za-z0-9]{22}) -->\s*$`)

// MarkerAtEnd is the token of the marker body ends with, if it does.
func MarkerAtEnd(body string) (string, bool) {
	m := endMarkerRE.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// clipMsg cuts msg to MaxMessage characters.
func clipMsg(msg string) string {
	r := []rune(msg)
	if len(r) <= MaxMessage {
		return msg
	}
	return string(r[:MaxMessage-1]) + "…"
}
