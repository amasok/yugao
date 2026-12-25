package review

import (
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
)

// The pull request's side of a change (openspec/changes/archive/2026-12-04-review-response design.md 2 章,
// ADR 0108): what the sync copies from GitHub, and the rules of copying it. GitHub owns
// other people's comments, a thread's resolution, outdated and the pull request's state;
// the local side owns the local threads and comments, which the sync never changes.

// Origin is where a thread or a comment comes from.
type Origin string

const (
	OriginLocal  Origin = "local"
	OriginGitHub Origin = "github"
)

// GHSubject is what a GitHub thread is on.
type GHSubject string

const (
	SubjectLine         GHSubject = "line"         // lines of a file
	SubjectFile         GHSubject = "file"         // a whole file (no line)
	SubjectConversation GHSubject = "conversation" // the PR's comments and review bodies, one per change
)

// GHThread is what a GitHub thread has besides a local one.
type GHThread struct {
	NodeID        string // the review thread's node id ("" for the conversation)
	Subject       GHSubject
	OutdatedLocal bool // the line was changed by a local commit not on GitHub yet
	CanReply      bool
	CanResolve    bool
	Gone          bool // no longer on GitHub (kept, with what was copied)
	Awaiting      bool // not resolved, and the last GitHub comment is someone else's (2.4 の 9)
	LocalAt       time.Time
	// Path is the file of a thread without a position: a file thread's path, or, for a line
	// thread whose path was not one yugao uses (a control character, too long), the path as
	// termsafe.Visible shows it. "" for a thread with a position and the conversation.
	Path string
	// FirstComment is the node id of the thread's first comment as the sync first read it
	// ("" until read): kept as it is afterwards, so that a thread whose first comment was
	// deleted on GitHub (and so starts now with a reply) is not taken for its replier's
	// (StarterRecorded).
	FirstComment string
}

// StarterRecorded reports whether firstID, the node id GitHub gives now as thread t's first
// comment, is the one yugao knows as its start: the first comment the sync recorded for
// it, or a line comment yugao itself sent to start a thread of the change (a reply posted
// from one of its local threads). When it is neither — not recorded, or another — the
// thread is not resolved: its first comment may have been deleted, so that a reply heads
// it now. threads and replies are the change's.
func StarterRecorded(t Thread, firstID string, threads []Thread, replies []GHReply) bool {
	if firstID == "" || !t.IsGitHub() {
		return false
	}
	if t.GH.FirstComment != "" {
		return t.GH.FirstComment == firstID
	}
	local := map[ThreadID]bool{}
	for _, x := range threads {
		if x.ChangeID == t.ChangeID && !x.IsGitHub() {
			local[x.ID] = true
		}
	}
	for _, r := range replies {
		if r.ChangeID == t.ChangeID && r.State == ReplyPosted && r.PostedNodeID == firstID && local[r.ThreadID] {
			return true
		}
	}
	return false
}

// The kinds of a GitHub comment.
const (
	KindReviewComment = "review_comment" // a comment of a review thread
	KindReviewBody    = "review_body"    // a review's body (in the conversation)
	KindPRComment     = "pr_comment"     // a comment on the PR (in the conversation)
)

// GHComment is what a GitHub comment has besides a local one.
type GHComment struct {
	NodeID      string
	URL         string // made again by yugao from checked parts ("" when GitHub's was not of its form)
	Kind        string
	ReviewState string // a review body's: APPROVED, CHANGES_REQUESTED, COMMENTED
	AuthorType  string // User, Bot or another __typename
	Insider     bool   // OWNER, MEMBER or COLLABORATOR
	Edited      bool
	LocalAt     time.Time // when the outbox added it (GitHub's time)
	HiddenHTML  bool      // the body has an HTML comment, which GitHub does not show
	Truncated   bool      // the body was cut at MaxImportedBody
}

// IsBot reports whether the comment's writer is an app's account (GitHub's __typename,
// not the login's "[bot]").
func (g GHComment) IsBot() bool { return g.AuthorType == "Bot" }

// MaxImportedBody is the most of a GitHub body that is kept (2.3).
const MaxImportedBody = 65536

// Insider reports whether an authorAssociation is one of the repository's people.
func Insider(association string) bool {
	switch association {
	case "OWNER", "MEMBER", "COLLABORATOR":
		return true
	}
	return false
}

// GitHubActor is the writer of a GitHub comment: github:<login>, or github:ghost when the
// login is not of a login's form (a deleted account, or not GitHub's).
func GitHubActor(login string) actor.Actor {
	if !ValidLogin(login) {
		return actor.Actor("github:ghost")
	}
	return actor.Actor("github:" + login)
}

// ValidLogin reports whether s is a GitHub login of the form 2.3 keeps:
// ^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})$ (an app's "[bot]" is not kept: the kind is told by
// __typename).
func ValidLogin(s string) bool {
	if s == "" || len(s) > 39 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
		if !alnum && (i == 0 || c != '-') {
			return false
		}
	}
	return true
}

// LoginOf is the login of a github:<login> writer ("" for another writer).
func LoginOf(a actor.Actor) string {
	s, ok := strings.CutPrefix(string(a), "github:")
	if !ok {
		return ""
	}
	return s
}

// PRSnapshot is the pull request as the last sync read it (one row per change).
type PRSnapshot struct {
	ChangeID       ChangeID
	Number         int
	NodeID         string
	State          string // OPEN, CLOSED or MERGED
	IsDraft        bool
	HeadOID        string // GitHub's head
	BaseBranch     string
	ReviewDecision string // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or ""
	Mergeable      string
	MergeState     string
	MergeMethods   []string
	Checks         Checks
	Reviewers      []Reviewer
	// ResolvedBy is who resolved each resolved thread on GitHub: a login by the thread's
	// node id (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4.3). A thread whose resolver
	// is not known is not in it.
	ResolvedBy  map[string]string
	ViewerID    string
	ViewerLogin string
	// Author is the pull request's author, kept for another person's pull request (nil
	// for one's own).
	Author   *PRAuthor
	Complete bool
	ReadAt   time.Time // GitHub's clock when the reading began
	SyncedAt time.Time // this computer's clock when it was written
	// Title and Body are GitHub's as read (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 3.3):
	// NormalizeNL only (CopyPRText), the body cut at MaxImportedBody bytes (BodyCut). Not
	// trusted. TextRead is false for a row written before they were copied (migration 13):
	// a proposal is not put on it.
	Title    string
	Body     string
	BodyCut  bool
	TextRead bool
}

// The pull request's states.
const (
	PROpen   = "OPEN"
	PRClosed = "CLOSED"
	PRMerged = "MERGED"
)

// Checks is the summary of the head's checks: the rollup's state and the ones that did
// not succeed.
type Checks struct {
	State string      `json:"state"` // SUCCESS, FAILURE, ERROR, PENDING, EXPECTED or ""
	Items []CheckItem `json:"items"`
	// Passed is how many of the checks read succeeded (0 in a row written before it was
	// counted).
	Passed int `json:"passed,omitempty"`
}

// CheckItem is one check that did not succeed.
type CheckItem struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// Running reports whether the check has not finished (it has not failed).
func (c CheckItem) Running() bool {
	switch c.State {
	case "PENDING", "EXPECTED", "QUEUED", "IN_PROGRESS", "WAITING", "REQUESTED":
		return true
	}
	return false
}

// Failed are the names of the checks that failed (not those still running).
func (c Checks) Failed() []string {
	var out []string
	for _, ci := range c.Items {
		if !ci.Running() {
			out = append(out, ci.Name)
		}
	}
	return out
}

// Running are the names of the checks still running.
func (c Checks) Running() []string {
	var out []string
	for _, ci := range c.Items {
		if ci.Running() {
			out = append(out, ci.Name)
		}
	}
	return out
}

// Reviewer is one person who reviewed, or is asked to (Users only).
type Reviewer struct {
	ID          string    `json:"id"`
	Login       string    `json:"login"`
	Insider     bool      `json:"insider"`
	State       string    `json:"state"` // the latest review's, "" when only asked
	SubmittedAt time.Time `json:"submitted_at,omitzero"`
	Requested   bool      `json:"requested"`
	// Withdrawn: their request for changes was dismissed, and they neither approved nor
	// asked for changes since (WithdrawnFrom).
	Withdrawn bool `json:"withdrawn,omitempty"`
}

// WithdrawnFrom reports whether r's request for changes was dismissed, from what the sync
// before read of the same person (old; ok false when it read none). GitHub's DISMISSED does
// not say what was dismissed, an approval or a request for changes: it is told by the state
// seen before, and only then.
func (r Reviewer) WithdrawnFrom(old Reviewer, ok bool) bool {
	if !ok {
		return false
	}
	switch r.State {
	case "APPROVED", "CHANGES_REQUESTED":
		return false
	case "DISMISSED":
		return old.State == "CHANGES_REQUESTED" || old.Withdrawn
	}
	return old.Withdrawn
}

// PRLink is a change's link to its pull request, what the link's signature covers
// (2.5): the repository, the pull request's number and node id, the branches and the
// change.
type PRLink struct {
	Owner, Name string
	Number      int
	NodeID      string
	Head, Base  string
	ChangeID    string
	// Theirs: the change is another person's pull request (role theirs). Its link is
	// signed over the second form of the message, which names the role
	// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 1.3): a role written over in the
	// store makes the link not check out.
	Theirs bool
}

// LinkOf is the link c has with the repository m (the values the store has now).
func LinkOf(c Change, m RepoMeta) PRLink {
	return PRLink{Owner: m.Owner, Name: m.Name, Number: c.PRNumber, NodeID: c.PRNodeID, Head: c.HeadBranch,
		Base: c.BaseBranch, ChangeID: string(c.ID), Theirs: c.Role == RoleTheirs}
}

// The forms of the link's message: v1 for one's own pull requests (as before), v2 for
// another person's, with the role in it.
const (
	LinkV1 = "yugao-pr-link-v1"
	LinkV2 = "yugao-pr-link-v2"
)

// Message is what the link's signature is made over. GitHub's names are compared without
// case, so the owner and the name are lower-cased. The fields are separated by a NUL,
// which none of them may hold.
func (l PRLink) Message() []byte {
	parts := []string{LinkV1, strings.ToLower(l.Owner), strings.ToLower(l.Name), strconv.Itoa(l.Number),
		l.NodeID, l.Head, l.Base, l.ChangeID}
	if l.Theirs {
		parts[0] = LinkV2
		parts = append(parts, string(RoleTheirs))
	}
	return []byte(strings.Join(parts, "\x00"))
}

// Complete reports whether every field of the link is there (a link of a change that has
// no pull request, or of a repository not on GitHub, is not).
func (l PRLink) Complete() bool {
	if l.Owner == "" || l.Name == "" || l.Number <= 0 || l.NodeID == "" || l.Head == "" || l.Base == "" || l.ChangeID == "" {
		return false
	}
	return !strings.Contains(strings.Join([]string{l.Owner, l.Name, l.NodeID, l.Head, l.Base, l.ChangeID}, ""), "\x00")
}

// GitHubRate is GitHub's points left as a reading saw them.
type GitHubRate struct {
	Limit, Remaining int
	ResetAt          time.Time
	Known            bool
}

// Low reports whether less than a fifth of the hour's points are left (design.md 2.1:
// the agents' syncs stop until ResetAt).
func (r GitHubRate) Low(now time.Time) bool {
	return r.Known && r.Limit > 0 && r.Remaining*5 < r.Limit && now.Before(r.ResetAt)
}

// RateLimitedError is GitHub asking to wait (a 429 or a secondary rate limit): nothing
// is asked until Until.
type RateLimitedError struct{ Until time.Time }

func (e *RateLimitedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l.
func (e *RateLimitedError) Localize(l i18n.Lang) string { return tRateLimited.In(l) }

// BranchChangedError is a pull request that is no longer the one linked: of another
// repository's branch (a fork), into another base, of another head. Reason says what
// changed as an error made of a pair (i18n.Errorf, with the values from GitHub made safe by
// the caller), so that it is written in the language of whoever shows it. Why is fixed
// words, used only when Reason is nil.
type BranchChangedError struct {
	Why    string
	Reason error
}

func (e *BranchChangedError) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (Reason in l, or Why as it was made).
func (e *BranchChangedError) Localize(l i18n.Lang) string {
	if e.Reason != nil {
		return tBranchChanged.F(l, i18n.Message(l, e.Reason))
	}
	return tBranchChanged.F(l, e.Why)
}

// ErrOtherPR is the Reason of a BranchChangedError for a pull request that is not the one
// linked (another node id).
var ErrOtherPR = i18n.Errorf(tOtherPR)

// ErrBaseMoved is a change whose pull request's base GitHub changed since it was linked
// (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章): nothing is prepared or sent for it.
var ErrBaseMoved = i18n.Errorf(tBaseMoved)

// BaseDiffers reports whether github, the base GitHub gives for a pull request, is another
// than recorded, the base its change was linked with ("" is no base read: not another).
func BaseDiffers(recorded, github string) bool { return github != "" && github != recorded }

// RemoteBase is GitHub's base of c's pull request as the last sync read it (snap; ok false
// before the first), when the change's base moved: a change not closed (published, or
// another person's, open) whose pull request is open, into another base than the one the
// change records (design-base.md 2 章). No column keeps it: it is read off the two.
func RemoteBase(c Change, snap PRSnapshot, ok bool) (string, bool) {
	if !ok || c.State == StateClosed || snap.State != PROpen || !BaseDiffers(c.BaseBranch, snap.BaseBranch) {
		return "", false
	}
	return snap.BaseBranch, true
}

var (
	// ErrNoPR is a pull request GitHub gave nothing for.
	ErrNoPR = i18n.Errorf(tNoPR)
	// ErrLinkUnverified is a change whose link to its pull request has no valid signature.
	ErrLinkUnverified = i18n.Errorf(tLinkUnverified)
	// ErrNotPublished is a change without a pull request.
	ErrNotPublished = i18n.Errorf(tNotPublished)
)

// CheckSyncable is nil when c's pull request may be read: it is published, or another
// person's open one (closed changes are not read again: their pull request is done with).
func (c *Change) CheckSyncable() error {
	switch {
	case c.State == StatePublished && !c.IsTheirs(), c.State == StateOpen && c.IsTheirs():
		return nil
	case c.State == StateClosed:
		return ErrChangeClosed
	}
	return ErrNotPublished
}

// Synced reports whether c is a change whose pull request the sync reads: a published
// one of one's own, or another person's open one.
func (c *Change) Synced() bool { return c.CheckSyncable() == nil }

// CheckLinkable is nil when c may be linked to a pull request: open, or published without
// a valid link (sigOK false).
func (c *Change) CheckLinkable(sigOK bool) error {
	switch {
	case c.IsTheirs():
		return ErrTheirs // linked when it was started, and never again
	case c.State == StateOpen:
		return nil
	case c.State == StatePublished && !sigOK:
		return nil
	case c.State == StatePublished:
		return i18n.Errorf(tAlreadyLinked)
	}
	return ErrChangeClosed
}

// CloseMerged closes a published change whose pull request was merged on GitHub. A change
// closed already is left as it is (true: closed by now).
func (c *Change) CloseMerged(now time.Time) bool {
	switch c.State {
	case StateClosed:
		return true
	case StatePublished:
		c.State = StateClosed
		c.ClosedBy = ClosedByGitHub
		c.UpdatedAt = now
		return true
	}
	return false
}

// OpenPR is an open pull request of the repository, from its own branch, checked for its
// form: what L and N link (2.5).
type OpenPR struct {
	NodeID      string
	Number      int
	URL         string // made again by yugao
	Title       string
	Head, Base  string
	AuthorLogin string // "" when not of a login's form
	ByViewer    bool   // made by the token's account
	// Stack is GitHub's stack it is in (zero: none; stack.go).
	Stack StackRef
}

// PRRead is what one sync read of a pull request, every value checked (2.3). The
// importer reads it outside any transaction; app.SyncPR writes it.
type PRRead struct {
	ReadAt time.Time
	// LocalStart is this computer's time when the reading began (memory only, set by the
	// sync): what was written here after it may not be in the reading.
	LocalStart time.Time
	// Stack is GitHub's stack the pull request is in (zero: none): the sync writes it on
	// the change (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1).
	Stack        StackRef
	Snapshot     PRSnapshot // without ChangeID and SyncedAt
	Threads      []GHThreadRead
	Conversation []GHCommentRead // the PR's comments and the reviews with a body, oldest first
	// Complete: everything was read (the deletions of 2.4 の 7 are made only then).
	Complete bool
	// ViewerDBID is the number of the viewer's account (0: GitHub gave none): what the REST
	// API calls a user's id, which says whose an artifact is (artifact.go).
	ViewerDBID int64
	// Dropped counts the values not copied for not being of their form.
	Dropped int
	// RequestedTeams are the teams asked to review (memory only: the confirmation screen
	// shows them as asked, openspec/changes/archive/2026-12-05-request-reviewers design.md 2.2).
	RequestedTeams []RequestedTeam
	// OwnerIsUser: the repository's owner is a user, not an organization (it has no teams).
	OwnerIsUser bool
	// Pending is the viewer's pending review (nil: none; memory only: the confirmation
	// screen shows it, and the sync tells the replies stacked on it, openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 2・5 章). Its contents are not copied.
	Pending *PendingReview
	// Theirs is what another person's pull request is reviewed with (nil for one's own).
	Theirs *TheirsRead
	// RawTitle and RawBody are the pull request's title and body exactly as GitHub gave them
	// (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 3.3・4.1): not checked, not made safe, not
	// cut. The sync copies them with CopyPRText; the confirmation screen of a rewrite
	// compares them. The read models and the entry points never read them (archtest).
	RawTitle string
	RawBody  string
	// MergeCommit is the commit the merge made on the base ("" when not merged; memory only:
	// the cleanup after the merge goes to it, #258).
	MergeCommit string
}

// PendingReview is the viewer's pending review as a reading saw it.
type PendingReview struct {
	NodeID    string
	CommitOID string // "" when GitHub's was not of an oid's form
	Comments  int    // how many comments it has
	HasBody   bool   // its body is not empty (a review body is not put on it)
	// CommentIDs are its comments' node ids when all were read (nil: not known).
	CommentIDs []string
}

// Holds reports whether node id is this pending review or one of its comments: false only
// when its comments are known and id is none of them (#43: a pending review made again).
func (p PendingReview) Holds(id string) bool {
	if p.CommentIDs == nil || id == p.NodeID {
		return true
	}
	for _, c := range p.CommentIDs {
		if c == id {
			return true
		}
	}
	return false
}

// GHThreadRead is one review thread as read.
type GHThreadRead struct {
	NodeID     string
	Subject    GHSubject      // line or file
	Anchor     *anchor.Anchor // the original position (nil: none, or GitHub's was not of its form)
	Path       string         // when Anchor is nil: the file's path (termsafe.Visible's when it was not used)
	HeadLine   int            // the line on GitHub's head (0: none, outdated)
	HeadStart  int
	Resolved   bool
	ResolvedBy string // who resolved it: a login of its form ("" not resolved, or not known)
	Outdated   bool
	CanReply   bool
	CanResolve bool
	// Starter is who wrote the thread's first comment on GitHub ("" when that comment was
	// not kept: pending, or not of its form).
	Starter actor.Actor
	// FirstCommentID is the node id of that first comment ("" when it was not kept).
	FirstCommentID string
	Comments       []GHCommentRead
}

// StartedBy reports whether viewer started the thread on GitHub (its first comment is
// viewer's). Only the one who started a thread resolves it (design.md 5.3).
func (t GHThreadRead) StartedBy(viewer string) bool {
	return isViewer(LoginOf(t.Starter), viewer)
}

// GHCommentRead is one GitHub comment as read.
type GHCommentRead struct {
	NodeID      string
	URL         string
	Body        string // cut at MaxImportedBody
	Author      actor.Actor
	AuthorType  string
	Insider     bool
	Kind        string
	ReviewState string
	CreatedAt   time.Time
	EditedAt    time.Time // zero when never edited
	Truncated   bool
	HiddenHTML  bool
}

// Version is the time a comment's text is of: when it was last edited, else made. The
// store keeps it as the comment's updated_at, so that an edit is told by it changing.
func (c GHCommentRead) Version() time.Time {
	if c.EditedAt.IsZero() {
		return c.CreatedAt
	}
	return c.EditedAt
}

// SyncState sets a GitHub thread's state from GitHub (2.4 の 4): resolved when GitHub says
// so; a thread resolved here but not on GitHub opens again (reopened on GitHub), unless
// the outbox resolved it after the reading began (localAt after readAt); an addressed
// thread opens again when this sync brought a new comment of someone other than the
// viewer. It reports whether the state changed.
func (t *Thread) SyncState(resolved, newOthers bool, readAt, now time.Time) bool {
	before := t.State
	switch {
	case resolved:
		t.State = ThreadResolved
	case t.State == ThreadResolved:
		if t.GH.LocalAt.IsZero() || !t.GH.LocalAt.After(readAt) {
			t.State = ThreadOpen
		}
	case t.State == ThreadAddressed && newOthers:
		t.State = ThreadOpen
	}
	if t.State != before {
		t.UpdatedAt = now
		return true
	}
	return false
}

// AwaitingOf is Awaiting for thread t of change c: on another person's pull request only a
// review thread the viewer started counts (openspec/changes/archive/2026-12-06-review-others design-review.md
// 4.1: someone answered the viewer's comment), never the conversation.
func AwaitingOf(c Change, t Thread, comments []Comment, viewerLogin string) bool {
	if c.IsTheirs() && (t.GH.Subject == SubjectConversation || !StartedBy(comments, viewerLogin)) {
		return false
	}
	return Awaiting(t, comments, viewerLogin)
}

// NewPushSince reports whether a GitHub thread the viewer started on another person's pull
// request was made on another commit than head, the change's head now (design-review.md
// 4.1: the author pushed after it). A thread without the commit it was made on is not.
func NewPushSince(t Thread, comments []Comment, viewerLogin, head string) bool {
	if !t.IsGitHub() || t.Anchor == nil || t.Anchor.CommitOID == "" || head == "" || t.GH.Gone || t.State == ThreadResolved {
		return false
	}
	return StartedBy(comments, viewerLogin) && !strings.EqualFold(t.Anchor.CommitOID, head)
}

// Awaiting reports whether a GitHub thread waits for an answer (2.4 の 9): not resolved,
// not gone, and the last of its GitHub comments (oldest first) is by neither the viewer
// nor a bot. In the conversation, a review body that is empty or an approval does not
// count.
func Awaiting(t Thread, comments []Comment, viewerLogin string) bool {
	if t.State == ThreadResolved || t.GH.Gone {
		return false
	}
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if !c.IsGitHub() {
			continue
		}
		if c.GH.Kind == KindReviewBody && (c.GH.ReviewState == "APPROVED" || strings.TrimSpace(c.Body) == "") {
			continue
		}
		login := LoginOf(c.Author)
		return !c.GH.IsBot() && login != "" && !strings.EqualFold(login, viewerLogin)
	}
	return false
}

// AutoAsk is the comment yugao may ask an agent to answer by itself (#257,
// openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2.2 の 1・2): the last word of GitHub thread
// t (comments oldest first) when it waits for an answer, is of one of the repository's
// people (never a bot nor an outsider, even on a thread the user gave the agent), and the
// thread is not held back. False when there is none, or when the viewer is not known (whose
// comment it is cannot be told).
func AutoAsk(t Thread, comments []Comment, viewer string) (Comment, bool) {
	if viewer == "" || !t.IsGitHub() || t.Hold == HoldHold || !Awaiting(t, comments, viewer) {
		return Comment{}, false
	}
	last, ok := lastWord(comments)
	return last, ok && last.GH.Insider && !last.GH.IsBot()
}
