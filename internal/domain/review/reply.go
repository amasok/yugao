package review

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
)

// The round trip after the pull request (openspec/changes/archive/2026-12-04-review-response design.md 4 章):
// which GitHub threads go to the agent (needs_agent and the user's "渡さない"), and the
// replies to GitHub drafted here, which only the user chooses to send.

// Hold is the user's choice of handing a GitHub thread to the agent (design.md 4.2).
type Hold string

const (
	// HoldAuto: handed unless every comment of someone other than the viewer is a bot's or
	// an outsider's.
	HoldAuto Hold = "auto"
	// HoldHold: never handed ("渡さない").
	HoldHold Hold = "hold"
	// HoldGive: handed even when only bots and outsiders wrote.
	HoldGive Hold = "give"
)

// Next is the choice after h, in the order n goes through them: auto → hold → give → auto.
func (h Hold) Next() Hold {
	switch h {
	case HoldHold:
		return HoldGive
	case HoldGive:
		return HoldAuto
	}
	return HoldHold
}

// ValidHold reports whether h is one of the choices.
func ValidHold(h Hold) bool { return h == HoldAuto || h == HoldHold || h == HoldGive }

// GHSide is what a GitHub thread's rules read besides the thread and its comments: its
// reply draft not sent yet (nil: none) and the login of the pull request's viewer ("" when
// no sync read it yet).
type GHSide struct {
	Reply  *GHReply
	Viewer string
	// Stacked is the thread's latest reply stacked on the viewer's pending review and not
	// submitted (OnPending StackedPending; nil: none, openspec/changes/archive/2026-12-06-review-others
	// design-pending.md 5 章): the user answered it.
	Stacked *GHReply
	// Lost is the thread's latest reply when it was stacked and the pending review is gone
	// (OnPending GonePending): shown, not counted as an answer (it never reached).
	Lost *GHReply
	// Posted is a local line thread's draft sent to GitHub as a line comment of the review of
	// another person's pull request (openspec/changes/archive/2026-12-06-review-others design-review.md 3.4).
	Posted *GHReply
	// Head is another person's pull request's head (the change's) the viewer's threads are
	// marked against (openspec/changes/archive/2026-12-06-review-others design-review.md 4.1): "" for one's
	// own.
	Head string
	// Mark is the thread's row of thread_marks (zero: none), for a local thread too, and
	// PRAuthor the pull request's author's login (the viewer's on one's own): what the
	// thread's state as the viewer sees it is read from (ThreadStatus).
	Mark     ThreadMark
	PRAuthor string
	// Talk is the thread's talk with the agent (Talk.Local: a local thread of one's own
	// change, whose state is TalkStateOf's; openspec/changes/archive/2026-12-22-review-layout design-local.md 6 章).
	Talk ThreadTalk
	// Plan is the thread's plan (nil: none; design-thread.md 4 章).
	Plan *ThreadPlan
}

// StatusOf is thread th's state as side's viewer sees it: a local talk thread's from its
// talk (TalkStateOf), the others' from their comments (ThreadStatus).
func (s GHSide) StatusOf(th Thread, comments []Comment) Status {
	return StatusWithTalk(th, comments, s.Mark, s.Viewer, s.PRAuthor, s.Talk)
}

// StatusWithTalk is ThreadStatus, or for a local talk thread (talk.Local) its state worked
// out from its talk: the one place both are chosen (the store's counts use it too).
func StatusWithTalk(th Thread, comments []Comment, mark ThreadMark, viewer, prAuthor string, talk ThreadTalk) Status {
	if talk.Local && !th.IsGitHub() {
		return talkStatus(th, comments, mark, talk)
	}
	return ThreadStatus(th, comments, mark, viewer, prAuthor)
}

func isViewer(login, viewer string) bool { return viewer != "" && strings.EqualFold(login, viewer) }

// StartedBy reports whether viewer started the GitHub thread: the oldest of its comments
// copied from GitHub is viewer's. Only the one who started a thread resolves it (design.md
// 5.3); the store's copy decides what the screens offer, GitHub's reading what is sent.
func StartedBy(comments []Comment, viewer string) bool {
	first := FirstOnGitHub(comments)
	return first != nil && isViewer(LoginOf(first.Author), viewer)
}

// FirstOnGitHub is the oldest of comments copied from GitHub (nil: none).
func FirstOnGitHub(comments []Comment) *Comment {
	var first *Comment
	for i := range comments {
		c := &comments[i]
		if c.IsGitHub() && (first == nil || c.CreatedAt.Before(first.CreatedAt)) {
			first = c
		}
	}
	return first
}

// ResolvesOnSend reports whether the user's choice to resolve the thread on sending holds:
// chosen, and the thread the viewer's (a choice the store has for another's thread, as
// one written into it, counts for nothing).
func ResolvesOnSend(t Thread, comments []Comment, viewer string) bool {
	return t.ResolveOnSend && StartedBy(comments, viewer)
}

// silentReview reports whether c is a review's body that asks nothing: empty, or an
// approval (it does not count as the last word, 2.4 の 9 and 4.2).
func silentReview(c Comment) bool {
	return c.GH.Kind == KindReviewBody && (c.GH.ReviewState == "APPROVED" || strings.TrimSpace(c.Body) == "")
}

// HoldReason is why HoldAuto keeps a GitHub thread from the agent (design.md 4.2 の 2):
// "bot" when every comment of someone other than the viewer is a bot's, "outsider" when
// they are bots' and outsiders' (people who are not the repository's), "" when someone of
// the repository wrote (the thread is not kept). A thread with no such comment (only the
// viewer's, or silent reviews) is kept as "own": there is nothing of another person's to
// answer (#24: the words for it are not an outsider's).
func HoldReason(comments []Comment, viewer string) string {
	others, bots := 0, 0
	for _, c := range comments {
		if !c.IsGitHub() || isViewer(LoginOf(c.Author), viewer) || silentReview(c) {
			continue
		}
		others++
		switch {
		case c.GH.IsBot():
			bots++
		case c.GH.Insider:
			return ""
		}
	}
	switch {
	case others == 0:
		return "own"
	case bots == others:
		return "bot"
	}
	return "outsider"
}

// Held reports whether the user's choice (with HoldAuto, the writers) keeps the thread from
// the agent.
func Held(t Thread, comments []Comment, viewer string) bool {
	switch t.Hold {
	case HoldHold:
		return true
	case HoldGive:
		return false
	}
	return HoldReason(comments, viewer) != ""
}

// HandedComments are the GitHub comments of thread t that a hand-off shows the agent
// (design.md 4.3): the viewer's and those of the repository's people who are not bots;
// a bot's or an outsider's only when the user gave the thread explicitly (HoldGive).
func HandedComments(t Thread, comments []Comment, viewer string) []CommentID {
	var out []CommentID
	for _, c := range comments {
		if !c.IsGitHub() || c.AgentVisible {
			continue
		}
		if t.Hold == HoldGive || isViewer(LoginOf(c.Author), viewer) || (c.GH.Insider && !c.GH.IsBot()) {
			out = append(out, c.ID)
		}
	}
	return out
}

// NeedsAgentGH reports whether a GitHub thread (or the conversation) waits for the agent
// (design.md 4.2): open and not gone; not held; the user has not chosen to answer it (no
// reply draft of the user's, no resolve on sending, no reply stacked on the pending review,
// design-pending.md 5 章); and the last of its sent comments,
// local and GitHub's in time order, is the user's or someone's on GitHub other than the
// viewer and not a bot (a review body that asks nothing does not count).
func NeedsAgentGH(t Thread, comments []Comment, side GHSide) bool {
	if t.State != ThreadOpen || t.GH.Gone || Held(t, comments, side.Viewer) {
		return false
	}
	if ResolvesOnSend(t, comments, side.Viewer) || (side.Reply != nil && side.Reply.WrittenBy.IsUser()) || side.Stacked != nil {
		return false
	}
	order := make([]int, 0, len(comments))
	for i := range comments {
		if comments[i].State == SentLocal && !silentReview(comments[i]) {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return comments[order[a]].CreatedAt.Before(comments[order[b]].CreatedAt) })
	if len(order) == 0 {
		return false
	}
	last := comments[order[len(order)-1]]
	if !last.IsGitHub() {
		return last.Author.IsUser()
	}
	login := LoginOf(last.Author)
	return login != "" && !last.GH.IsBot() && !isViewer(login, side.Viewer)
}

// ReplyState is a reply draft's state.
type ReplyState string

const (
	ReplyDraft  ReplyState = "draft"  // not sent
	ReplyPosted ReplyState = "posted" // sent to GitHub (stage 3)
)

// GHReply is a reply to a GitHub thread (or the conversation) drafted here (design.md 4.4).
// A thread has at most one draft; it reaches GitHub only when the user approves sending it.
type GHReply struct {
	ID        string
	ChangeID  ChangeID
	ThreadID  ThreadID
	Body      string
	WrittenBy actor.Actor // who wrote it last
	Picked    bool        // the user put it in what to send
	// Memo: a local memo (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2): a draft the
	// user took out on the screen to send and approved without, kept and never sent until
	// put back (Picked is then false); also a new line comment of one's own pull request.
	Memo bool
	// AcceptedAt is when the user took an agent's proposal (openspec/changes/archive/2026-12-17-tui-redesign
	// design-agent.md 2 章, draft_proposal.go): zero while it waits, and for the user's own.
	AcceptedAt time.Time
	State      ReplyState
	// PostedNodeID and PostedURL are GitHub's comment, once sent (a review body's: the
	// pending review's node id, design-pending.md 5 章).
	PostedNodeID, PostedURL string
	// OnPending is where a posted reply is on the viewer's pending review.
	OnPending PendingState
	// Version is the draft's version (from 1; openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 3 章): an agent's rewrite of its proposal makes the next one.
	Version int
	// HeadOID is the change's head when the text was last written (WriteDraft), "" when not
	// known; taking, picking and putting it aside keep it (openspec/changes/archive/2026-12-23-review-parity
	// design.md 3.5).
	HeadOID              string
	CreatedAt, UpdatedAt time.Time
}

// OfOldHead reports whether r's text was written at another head than change c's. A draft
// whose head is not known is not.
func (r GHReply) OfOldHead(c Change) bool { return ValidOID(r.HeadOID) && r.HeadOID != c.HeadOID }

// PendingState is where a reply sent to the viewer's pending review is (design-pending.md
// 5 章, the store's gh_replies.on_pending).
type PendingState int

const (
	NotPending     PendingState = 0 // sent at once, or submitted on GitHub
	StackedPending PendingState = 1 // stacked on the pending review, not submitted
	GonePending    PendingState = 2 // the pending review lost it (deleted, say): shown only
)

// MaxReplyBytes is the most a reply may be (GitHub's 65,536, less room for yugao's marker
// and the links to the fix commits, design.md 8 章).
const MaxReplyBytes = 65000

var (
	ErrReplyTooLong    = i18n.Errorf(tReplyTooLong)
	ErrNotGitHubThread = i18n.Errorf(tNotGitHubThread)
	ErrCannotReply     = i18n.Errorf(tCannotReply)
	ErrUserReply       = i18n.Errorf(tUserReply)
	ErrReplySending    = i18n.Errorf(tReplySending)
	ErrNoReply         = i18n.Errorf(tNoReply)
	ErrCannotResolve   = i18n.Errorf(tCannotResolve)
	// ErrNotStarter: the one who started a thread reads the answer and resolves it.
	ErrNotStarter = i18n.Errorf(tNotStarter)
	// ErrStarterUnknown: GitHub's first comment of the thread is not the one yugao recorded
	// as its start (deleted, say, so that a reply heads it now): not resolved.
	ErrStarterUnknown = i18n.Errorf(tStarterUnknown)
)

// ValidateReplyBody checks a reply's body: 1 to 65,000 bytes of valid UTF-8, not only
// white space and characters not seen (blankText).
func ValidateReplyBody(s string) error {
	if len(s) > MaxReplyBytes {
		return ErrReplyTooLong
	}
	if !utf8.ValidString(s) {
		return ErrNotUTF8
	}
	if blankText(s) {
		return ErrBodyEmpty
	}
	return nil
}

// CheckReplyable is nil when the thread may get a reply on GitHub: a GitHub thread (or the
// conversation) that GitHub lets the viewer reply to and that is still there.
func (t Thread) CheckReplyable() error {
	if !t.IsGitHub() {
		return ErrNotGitHubThread
	}
	if !t.GH.CanReply || t.GH.Gone {
		return ErrCannotReply
	}
	return nil
}

// WriteReply writes body as the thread's reply draft by `by` (design.md 4.4): cur is the
// draft there is (nil: none, a new one with id is made). inFlight: an operation sending
// cur is not finished, so it may not change. An agent may not replace the user's draft;
// when it changes the body, the user's choices to send it and to resolve the thread are
// taken back (what the user saw is not what would be sent), and an open thread becomes
// addressed. The user's own edit keeps them. It returns the draft to save; t is changed
// in place.
func WriteReply(t *Thread, cur *GHReply, by actor.Actor, body string, inFlight bool, id string, now time.Time) (GHReply, error) {
	if err := t.CheckReplyable(); err != nil {
		return GHReply{}, err
	}
	return writeDraft(t, cur, by, body, inFlight, id, now)
}

// The drafts of the review of another person's pull request (openspec/changes/archive/2026-12-06-review-others
// design-review.md 1 章): on a local line thread (sent as a line comment of the review, a
// new GitHub thread), and on the conversation (sent as the review's body).
const (
	// MaxLineDrafts is the most line drafts not sent of one change.
	MaxLineDrafts = 100
	// MaxLineDraftsPerApproval is the most line comments one approval sends.
	MaxLineDraftsPerApproval = 50
)

var (
	// ErrTooManyLineDrafts is a line draft past MaxLineDrafts.
	ErrTooManyLineDrafts = i18n.Errorf(tTooManyLineDrafts)
	// ErrNotDraftable is a thread no draft to GitHub may be written on.
	ErrNotDraftable = i18n.Errorf(tNotDraftable)
)

// IsLineDraftThread reports whether t is a local line thread of change c whose draft goes
// to GitHub as a line comment of the review: on another person's pull request, with a
// position, and not made to ask the agent (Question: nothing of it is ever sent).
func (t Thread) IsLineDraftThread(c Change) bool {
	return c.IsTheirs() && !t.IsGitHub() && t.Anchor != nil && t.ChangeID == c.ID && !t.Question
}

// ErrQuestionThread is why a question only thread takes no draft, plan, comment nor mark of
// being dealt with, whoever writes: it is a talk with the agent and never sent.
var ErrQuestionThread = i18n.Errorf(tQuestionThread)

// IsOwnLineThread reports whether t is a local line thread of change c, one's own published
// pull request: its draft is a local memo that is never sent (openspec/changes/archive/2026-12-17-tui-redesign
// design-send.md 1.2, decision 7 A). The local threads of the rounds before the pull request
// are such threads too: only one that carries a draft (made by WriteLineMemo) is a memo's.
func (t Thread) IsOwnLineThread(c Change) bool {
	return !c.IsTheirs() && c.State == StatePublished && !t.IsGitHub() && t.Anchor != nil && t.ChangeID == c.ID
}

// WriteLineMemo writes body as the local memo of thread t of change c (IsOwnLineThread), by
// the user only: a new line comment of one's own pull request, which this change cannot
// send (decision 7 A). It stays a memo (Memo, not Picked) when written again.
func WriteLineMemo(t *Thread, c Change, cur *GHReply, by actor.Actor, body string, inFlight bool, id string, now time.Time) (GHReply, error) {
	if !by.IsUser() || !t.IsOwnLineThread(c) || t.State == ThreadResolved {
		return GHReply{}, ErrNotDraftable
	}
	state := t.State
	r, err := writeDraft(t, cur, by, body, inFlight, id, now)
	t.State = state
	r.Picked, r.Memo = false, true
	return r, err
}

// CheckDraftable is nil when a draft to GitHub may be written on t, a thread of change c:
// a GitHub thread that takes a reply (CheckReplyable; on another person's pull request the
// conversation's draft is the review's body, and a review thread's a reply, design-review.md
// 1 章・4 章); on another person's also a local line thread not resolved (resolved, its
// draft was sent).
func (t Thread) CheckDraftable(c Change) error {
	if !c.IsTheirs() || t.IsGitHub() {
		return t.CheckReplyable()
	}
	if !t.IsLineDraftThread(c) || t.State == ThreadResolved {
		return ErrNotDraftable
	}
	return nil
}

// NewLineDraftThread is the local thread a line draft is written on (design-review.md 1 章):
// no comment, on position a of the diff of change c's head (checked by the caller).
func NewLineDraftThread(id ThreadID, c Change, a anchor.Anchor, by actor.Actor, now time.Time) Thread {
	a.CommitOID = c.HeadOID
	return Thread{ID: id, ChangeID: c.ID, State: ThreadOpen, Anchor: &a, BaseOID: c.BaseOID,
		Current: &Position{Path: a.Path, StartLine: a.StartLine, Line: a.Line}, CreatedBy: by, CreatedAt: now, UpdatedAt: now}
}

// WriteDraft writes body as the draft to GitHub of thread t of change c (CheckDraftable),
// as WriteReply does; a local line thread stays open (it has nothing to answer). The draft
// is of c's head, written again too.
func WriteDraft(t *Thread, c Change, cur *GHReply, by actor.Actor, body string, inFlight bool, id string, now time.Time) (GHReply, error) {
	if err := t.CheckDraftable(c); err != nil {
		return GHReply{}, err
	}
	state := t.State
	r, err := writeDraft(t, cur, by, body, inFlight, id, now)
	if !t.IsGitHub() {
		t.State = state
	}
	if err == nil {
		r.HeadOID = c.HeadOID
	}
	return r, err
}

func writeDraft(t *Thread, cur *GHReply, by actor.Actor, body string, inFlight bool, id string, now time.Time) (GHReply, error) {
	if err := ValidateReplyBody(body); err != nil {
		return GHReply{}, err
	}
	var r GHReply
	if cur != nil {
		if inFlight {
			return GHReply{}, ErrReplySending
		}
		if !by.IsUser() && cur.WrittenBy.IsUser() {
			return GHReply{}, ErrUserReply
		}
		if !by.IsUser() && !cur.AcceptedAt.IsZero() {
			return GHReply{}, ErrAcceptedReply
		}
		r = *cur
		if by.IsUser() && cur.IsProposal() {
			// The user's edit of an agent's proposal takes it (design-agent.md 2 章 e).
			r.AcceptedAt = now
		}
	} else {
		r = GHReply{ID: id, ChangeID: t.ChangeID, ThreadID: t.ID, State: ReplyDraft, CreatedAt: now}
	}
	changed := cur == nil || cur.Body != body
	r.Body, r.WrittenBy, r.UpdatedAt = body, by, now
	if by.IsUser() {
		// The user's draft goes in what to send at first; a memo written again is a draft
		// again (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2, design-store.md 2 章).
		r.Picked, r.Memo = true, false
	}
	if !by.IsUser() {
		if changed {
			r.Picked, r.Memo = false, false
			if t.ResolveOnSend {
				t.ResolveOnSend, t.UpdatedAt = false, now
			}
		}
		if t.State == ThreadOpen {
			t.State, t.UpdatedAt = ThreadAddressed, now
		}
	}
	return r, nil
}

// SetPicked puts the draft in what to send, or takes it out (the user's a, design.md 4.5).
func (r *GHReply) SetPicked(t Thread, on, inFlight bool, now time.Time) error {
	if inFlight {
		return ErrReplySending
	}
	if on {
		if err := t.CheckReplyable(); err != nil {
			return err
		}
	}
	r.pick(on, now)
	return nil
}

// pick puts r in what to send, or takes it out. Putting an agent's proposal in takes it
// (design-agent.md 2 章: the user's a is accepting it).
func (r *GHReply) pick(on bool, now time.Time) {
	if on && r.IsProposal() {
		r.AcceptedAt = now
	}
	r.Picked, r.UpdatedAt = on, now
	if on {
		r.Memo = false
	}
}

// SetPickedDraft is SetPicked for the draft of thread t of change c (CheckDraftable).
func (r *GHReply) SetPickedDraft(t Thread, c Change, on, inFlight bool, now time.Time) error {
	if inFlight {
		return ErrReplySending
	}
	if on {
		if err := t.CheckDraftable(c); err != nil {
			return err
		}
	}
	r.pick(on, now)
	return nil
}

// IsProposal reports whether draft r is an agent's waiting to be taken (design-agent.md 2
// 章): written last by an agent, not accepted, not put in what to send and not a memo.
func (r GHReply) IsProposal() bool {
	return !r.WrittenBy.IsUser() && r.AcceptedAt.IsZero() && !r.Picked && !r.Memo
}

// Settle is what approving a screen to send makes of draft r, which the screen showed
// (design-send.md 2.1): kept in, it is in what to send and no memo (an agent's proposal so
// taken); taken out, the user's draft (or one taken) becomes a local memo, and an agent's
// proposal stays as it is. It reports whether r changed.
func (r *GHReply) Settle(in bool, now time.Time) bool {
	switch {
	case in && (!r.Picked || r.Memo):
		if r.IsProposal() {
			r.AcceptedAt = now // kept in and approved, the proposal is taken (decision 5 A)
		}
		r.Picked, r.Memo = true, false
	case !in && !r.IsProposal() && !r.Memo:
		r.Picked, r.Memo = false, true
	case !in && r.Memo && r.Picked:
		r.Picked = false
	default:
		return false
	}
	r.UpdatedAt = now
	return true
}

// CheckDeletable is nil when the draft may be removed: not while it is being sent.
func (r *GHReply) CheckDeletable(inFlight bool) error {
	if inFlight {
		return ErrReplySending
	}
	return nil
}

// SetResolveOnSend chooses to resolve the GitHub thread when the replies are sent, or not
// (the user's x): a review thread GitHub lets the viewer resolve, still there and not
// resolved, that the viewer started (starter: StartedBy). The conversation cannot be
// resolved; the threads others started are resolved by them (design.md 5.3).
func (t *Thread) SetResolveOnSend(on, starter bool, now time.Time) error {
	if !t.IsGitHub() {
		return ErrNotGitHubThread
	}
	if on {
		switch {
		case t.GH.Subject == SubjectConversation || !t.GH.CanResolve || t.GH.Gone:
			return ErrCannotResolve
		case t.State == ThreadResolved:
			return ErrAlreadyResolved
		case !starter:
			return ErrNotStarter
		}
	}
	t.ResolveOnSend, t.UpdatedAt = on, now
	return nil
}

// SetHold sets the user's choice of handing the GitHub thread to the agent.
func (t *Thread) SetHold(h Hold, now time.Time) error {
	if !t.IsGitHub() {
		return ErrNotGitHubThread
	}
	if !ValidHold(h) {
		return i18n.Errorf(tBadHold)
	}
	t.Hold, t.UpdatedAt = h, now
	return nil
}
