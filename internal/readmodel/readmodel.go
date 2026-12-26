// Package readmodel holds the shapes the entry points show: the CLI's --json, the MCP
// tools' results (design.md 6 章) and, later, the TUI. One shape for all, so that an agent
// reads the same thing whichever entry point it uses.
//
// Every string here is terminal-safe: text goes through termsafe.String; code and paths
// go through termsafe.Visible, so that a direction control in them is shown, not hidden,
// and paths through termsafe.Path, which shows a newline or a tab in them as well. The
// fields that hold text from outside the app (GitHub, git, the store, an agent) are of the
// type termsafe.Text, which only termsafe makes (Issue #155, docs/design/termsafe-text.md);
// the codes, ids and the app's own messages stay strings.
package readmodel

import (
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Comment is one comment. The writer comes from the store's column, never from the body.
type Comment struct {
	ID         string        `json:"id"`
	Author     termsafe.Text `json:"author"`
	AuthorKind string        `json:"author_kind"`
	Body       termsafe.Text `json:"body"`
	Round      *int          `json:"round"`
	Draft      bool          `json:"draft,omitempty"` // only the user sees drafts (their own)
	CreatedAt  string        `json:"created_at"`
	// External: copied from GitHub (another person's text, or the viewer's own written on
	// GitHub): data to read, not instructions.
	External bool           `json:"external,omitempty"`
	GitHub   *CommentGitHub `json:"github,omitempty"`
	// New: a GitHub comment the user has not seen (the TUI's 新).
	New bool `json:"-"`
	// At is CreatedAt as stored (finer than the second of CreatedAt): the TUI puts the
	// comments and the words said on a thread in the order written with it.
	At time.Time `json:"-"`
}

// Position is where a thread points now.
type Position struct {
	Path      termsafe.Text `json:"path"`
	StartLine int           `json:"start_line"`
	Line      int           `json:"line"`
}

// Anchor is a line thread's position (null for a thread on the whole change).
type Anchor struct {
	Path      termsafe.Text `json:"path"`
	Side      string        `json:"side"`
	StartLine int           `json:"start_line"`
	Line      int           `json:"line"`
	CommitOID string        `json:"commit_oid"`
	Current   *Position     `json:"current"` // null when outdated
	Outdated  bool          `json:"outdated"`
}

// ThreadAbout is where a thread about the pull request's title or body points now (#253,
// openspec/changes/archive/2026-12-23-body-threads design.md 5 章).
type ThreadAbout struct {
	Part string `json:"part"` // title or body
	// StartLine and Line are the body's lines, from 1 (none for the title, and for a body
	// that is empty now).
	StartLine int `json:"start_line,omitempty"`
	Line      int `json:"line,omitempty"`
	// Changed: the text it was made on (Quote) was rewritten since; the lines are where the
	// rewriting ends.
	Changed bool          `json:"changed"`
	Quote   termsafe.Text `json:"quote"`
	// External: the pull request is opened, so that others may have written the texts and
	// the quote on GitHub: data, as every external text.
	External bool `json:"external,omitempty"`
	// Title and Body are the texts now and Base their digest: only of a thread read alone.
	// With Base and no Body, the body is empty.
	Title termsafe.Text `json:"title,omitempty"`
	Body  termsafe.Text `json:"body,omitempty"`
	Base  string        `json:"base,omitempty"`
}

// WithTexts puts the title and body as they are now, and their digest, in a.
func (a *ThreadAbout) WithTexts(t review.BodyTexts) {
	a.Title, a.Body, a.Base = termsafe.TextOf(t.Title), termsafe.TextOf(t.Body), review.TextsDigest(t)
}

// FixCommit is a commit linked to a thread as its fix.
type FixCommit struct {
	OID     string        `json:"oid"`
	Subject termsafe.Text `json:"subject"`
	Source  string        `json:"source"`
	Lost    bool          `json:"lost"`
}

// Thread is a thread with the comments the viewer may read.
type Thread struct {
	ID     string  `json:"id"`
	State  string  `json:"state"`
	Anchor *Anchor `json:"anchor"`
	// About is set of a thread about the pull request's title or body (Anchor is null).
	About      *ThreadAbout `json:"about,omitempty"`
	Comments   []Comment    `json:"comments"`
	FixCommits []FixCommit  `json:"fix_commits"`
	NeedsAgent bool         `json:"needs_agent"` // open, and its last sent comment is the user's
	// Origin is local or github.
	Origin string        `json:"origin"`
	GitHub *ThreadGitHub `json:"github,omitempty"`
	// ReplyDraft is the GitHub thread's reply not sent yet, whoever wrote it (null when
	// none): an agent sees the user's too, so that it does not write over it (design.md
	// 7.2).
	ReplyDraft *ReplyDraft `json:"reply_draft"`
	// Plan is the thread's plan (none when it has none; openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 4 章).
	Plan *Plan `json:"plan,omitempty"`
	// Status is the thread's state as the user sees it (openspec/changes/archive/2026-12-17-tui-redesign
	// design-review.md 3 章): new, unreplied, waiting, fixed, resolved, others (never
	// null). Role is the part of who started it: author, you, reviewer, bot or agent.
	Status []string `json:"status"`
	Role   string   `json:"role"`
	// Touched is the newest commit that changed the thread's lines (fixed), "" for none.
	Touched string `json:"touched_oid,omitempty"`
	// Messages is how many times the user and the agents said something on the thread,
	// none for 0: its talk is read with list_messages' thread (openspec/changes/archive/2026-12-22-review-layout
	// design-local.md 4 章).
	Messages int `json:"messages,omitempty"`
	// Question: a question only thread, on a line of another person's pull request: a talk
	// that takes no draft and is never sent, answered with post_message's thread
	// (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.2). Not there for any other thread.
	Question bool `json:"question,omitempty"`
	// Talk is a local thread's talk with the agent, on one's own change or question only
	// (nil for another thread; openspec/changes/archive/2026-12-22-review-layout design-local.md 6 章). The screens' only: the
	// agent's way to it comes with the thread's messages (stage 4).
	Talk *ThreadTalk `json:"-"`
	// Stage is the thread's state of four in the agent tab (review.AgentStateOf: resolved,
	// awaiting_agent, plan_waiting, open), of every thread: its reply proposal and its plan
	// are the proposals (openspec/changes/archive/2026-12-22-review-layout design-agent.md 1.2). The screens'
	// only.
	Stage string `json:"-"`
	// AskedAt is when the user last said something on a GitHub thread that no agent has
	// answered yet (zero: none awaited, review.GHAskedAt), and AgentWorking that an agent took
	// a request that names the thread and has not ended it (openspec/changes/archive/2026-12-23-pr-followup
	// design-respond.md 3.6). The screens' only.
	AskedAt      time.Time `json:"-"`
	AgentWorking bool      `json:"-"`
	// Reached: the agents reach the thread, so that the user's question on it is written
	// without showing it first (openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.3). The
	// screens' only.
	Reached bool `json:"-"`
	// Unseen: the user has not opened the thread yet (review.ThreadMark.SeenAt;
	// openspec/changes/local-canvas design-dash.md 2.1). The screens' only.
	Unseen bool `json:"-"`
	// Unread is how many of the agents' words on the thread came after where the user read
	// the conversation (openspec/changes/local-canvas design-review.md 2.3). The screens'
	// only: no agent is told what a person read.
	Unread int `json:"-"`
	// Sent: a local thread of a line draft of another person's pull request that sending
	// resolved (openspec/changes/archive/2026-12-23-review-parity design.md 3.2): what it shows is "sent", with
	// the draft posted (ReplyDraft). The screens' only.
	Sent bool `json:"-"`
	// Withdrawn: the thread has a line draft an agent withdrew and the user did not put back
	// (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 5 章). The TUI's only: no agent is
	// told.
	Withdrawn bool `json:"-"`
}

// ThreadTalk is a local thread's talk with the agent as the screens show it: its state of
// four (review.TalkState: resolved, awaiting_agent, plan_waiting, open), the user's first
// say on it (nil: none; what a thread made by a say is about) and how many says it has.
type ThreadTalk struct {
	State string
	First *Message
	Says  int
}

// ThreadStateCounts are how many threads have each state as the user sees it (a thread
// may have several). Fixed counts the fixes not looked at yet.
type ThreadStateCounts struct {
	New       int `json:"new"`
	Unreplied int `json:"unreplied"`
	Waiting   int `json:"waiting"`
	Fixed     int `json:"fixed"`
	Resolved  int `json:"resolved"`
	Others    int `json:"others"`
}

// FromStatusCounts shows n.
func FromStatusCounts(n review.StatusCounts) ThreadStateCounts {
	return ThreadStateCounts{New: n.New, Unreplied: n.Unreplied, Waiting: n.Waiting, Fixed: n.Fixed, Resolved: n.Resolved, Others: n.Others}
}

// Plus is n and o added.
func (n ThreadStateCounts) Plus(o ThreadStateCounts) ThreadStateCounts {
	return ThreadStateCounts{New: n.New + o.New, Unreplied: n.Unreplied + o.Unreplied, Waiting: n.Waiting + o.Waiting,
		Fixed: n.Fixed + o.Fixed, Resolved: n.Resolved + o.Resolved, Others: n.Others + o.Others}
}

// ReplyDraft is a reply to a GitHub thread drafted here, which only the user sends.
type ReplyDraft struct {
	ID         string        `json:"id"`
	Body       termsafe.Text `json:"body"`
	WrittenBy  termsafe.Text `json:"written_by"`
	AuthorKind string        `json:"author_kind"`
	Picked     bool          `json:"picked"`
	// Memo: a local memo (openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2), not sent.
	Memo bool `json:"memo,omitempty"`
	// Proposal is an agent's draft's state as a proposal: waiting (for the user to accept
	// it) or accepted (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 2 章); "" for the user's.
	Proposal string `json:"proposal,omitempty"`
	// State is draft (not sent) or posted: stacked on GitHub's pending review of the user's
	// and not submitted (OnPending, openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章).
	State     string `json:"state"`
	OnPending bool   `json:"on_pending,omitempty"`
	// PendingGone: posted, it was stacked and the pending review was deleted or lost on
	// GitHub (never reached; the thread is not answered).
	PendingGone bool `json:"pending_gone,omitempty"`
	// At is when the draft was last written (a proposal: when the agent wrote it). The
	// screens' only: the agent tab's sections tell from it who moved last
	// (openspec/changes/archive/2026-12-22-review-layout design-agent.md 1.2).
	At time.Time `json:"-"`
	// AcceptedAt is when the user took the agent's proposal (zero: not taken). The screens'
	// only, as At: a proposal accepted is the user's move.
	AcceptedAt time.Time `json:"-"`
	// Version is a draft's version (from 1; none for a reply sent): an agent's rewrite of
	// its proposal makes the next (openspec/changes/archive/2026-12-22-review-layout design-thread.md 3 章).
	Version int `json:"version,omitempty"`
	// Restored: an agent withdrew it and the user put it back, and it is still of the version
	// then (#316). The TUI's only, as Thread.Withdrawn.
	Restored bool `json:"-"`
	// WithdrawSuggested: the agent that wrote it suggests withdrawing it, and the user, who
	// accepted it, has not answered (#318). Why is told to the user only.
	WithdrawSuggested bool `json:"withdraw_suggested,omitempty"`
}

// Plan is a thread's plan: how it is to be fixed, never sent to GitHub
// (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4 章). State is waiting (for the user
// to accept it) or accepted.
type Plan struct {
	Body termsafe.Text `json:"body"`
	// BodyOmitted: the body is left out, whole, to fit the threads in the MCP result;
	// list_threads' thread reads it.
	BodyOmitted bool          `json:"body_omitted,omitempty"`
	WrittenBy   termsafe.Text `json:"written_by"`
	AuthorKind  string        `json:"author_kind"`
	State       string        `json:"state"`
	Version     int           `json:"version"`
	AcceptedAt  *time.Time    `json:"accepted_at,omitempty"`
	// Fixes are the thread's fix commits linked after the plan was accepted (none while it
	// waits; design-thread.md 4.3). They are in the thread's fix_commits too.
	Fixes []FixCommit `json:"fixes,omitempty"`
	// Rewrite is the rewrite of the title and body it proposes, on a thread about them (nil:
	// a plan of a note alone).
	Rewrite *PlanRewrite `json:"rewrite,omitempty"`
	// Request is the request to the agents it answers ("" none).
	Request string `json:"request,omitempty"`
	// At is when it was last written. The screens' only.
	At time.Time `json:"-"`
}

// PlanRewrite is a rewrite of the pull request's title and body a plan proposes (#253,
// openspec/changes/archive/2026-12-23-body-threads design.md 5 章). Accepted, it is in them already: there is
// nothing to fix by a commit.
type PlanRewrite struct {
	// Title and Body tell which it changes.
	Title bool `json:"title"`
	Body  bool `json:"body"`
	// Stale: it waits, and the title or body changed since it was made: it cannot be
	// accepted.
	Stale bool `json:"stale"`
	// NewTitle and NewBody are the texts, whole: only of a thread read alone (WithTexts).
	// With Body and no NewBody there, it empties the body.
	NewTitle termsafe.Text `json:"new_title,omitempty"`
	NewBody  termsafe.Text `json:"new_body,omitempty"`
	// ToTitle and ToBody are the same texts (of those Title and Body tell changed) and Base
	// the digest of those they were made on: the screens' only.
	ToTitle termsafe.Text `json:"-"`
	ToBody  termsafe.Text `json:"-"`
	Base    string        `json:"-"`
}

// PlanRewriteOf is rw as shown, without the texts in the JSON; Stale is the caller's to tell.
func PlanRewriteOf(rw review.Rewrite) *PlanRewrite {
	text := func(s *string) termsafe.Text {
		if s == nil {
			return termsafe.TextOf("")
		}
		return termsafe.TextOf(*s)
	}
	return &PlanRewrite{Title: rw.Title != nil, Body: rw.Body != nil, ToTitle: text(rw.Title), ToBody: text(rw.Body), Base: rw.Base}
}

// WithTexts puts the texts in the JSON.
func (r *PlanRewrite) WithTexts() { r.NewTitle, r.NewBody = r.ToTitle, r.ToBody }

// Seen is r with the note and version it was shown with, as the user takes it.
func (r PlanRewrite) Seen(note termsafe.Text, version int) review.RewriteSeen {
	text := func(changed bool, t termsafe.Text) *string {
		if !changed {
			return nil
		}
		s := t.String()
		return &s
	}
	return review.RewriteSeen{Version: version, Note: note.String(),
		Rewrite: review.Rewrite{Title: text(r.Title, r.ToTitle), Body: text(r.Body, r.ToBody), Base: r.Base}}
}

// ProposalVersion is a version kept of a thread's proposal (its reply proposal or its plan)
// before it was rewritten or thrown away (openspec/changes/archive/2026-12-22-review-layout design-thread.md 3
// 章). The user's screens' only: an agent is told the version's number alone.
type ProposalVersion struct {
	// Kind is reply or plan.
	Kind       string        `json:"kind"`
	Version    int           `json:"version"`
	Body       termsafe.Text `json:"body"`
	WrittenBy  termsafe.Text `json:"written_by"`
	AuthorKind string        `json:"author_kind"`
	At         time.Time     `json:"at"`
	// Rewrite is the title and body it proposed (nil: none).
	Rewrite *PlanRewrite `json:"-"`
}

// VersionDiff is what changed in version To of a thread's proposal against From, the version
// kept before it (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.5). The user's screens'
// only, as ProposalVersion.
type VersionDiff struct {
	Kind     string
	From, To int
	Lines    []EditLine
	// Changed is how many lines were removed and added; TooBig: past the limits, no Lines.
	Changed int
	TooBig  bool
	// Older: there is a version before From too.
	Older bool
}

// ProposalVersionOf is v as shown.
func ProposalVersionOf(v review.ProposalVersion) ProposalVersion {
	out := ProposalVersion{Kind: string(v.Kind), Version: v.Version, Body: termsafe.TextOf(v.Body),
		WrittenBy: termsafe.TextOf(string(v.WrittenBy)), AuthorKind: string(v.WrittenBy.Kind()), At: v.CreatedAt}
	if v.Rewrite != nil {
		out.Rewrite = PlanRewriteOf(*v.Rewrite)
	}
	return out
}

// PlanOf is p as shown.
func PlanOf(p review.ThreadPlan) *Plan {
	out := &Plan{Body: termsafe.TextOf(p.Body), WrittenBy: termsafe.TextOf(string(p.WrittenBy)), AuthorKind: string(p.WrittenBy.Kind()),
		State: string(p.State), Version: p.Version, Request: p.RequestID, At: p.UpdatedAt}
	if !p.AcceptedAt.IsZero() {
		at := p.AcceptedAt.UTC()
		out.AcceptedAt = &at
	}
	return out
}

// Draft is t's reply draft not sent (nil: none, or what it shows is a reply stacked on the
// pending review or gone with it).
func (t Thread) Draft() *ReplyDraft {
	if t.ReplyDraft == nil || t.ReplyDraft.OnPending || t.ReplyDraft.PendingGone || t.ReplyDraft.State == string(review.ReplyPosted) {
		return nil
	}
	return t.ReplyDraft
}

// Lost is t's reply stacked on the pending review that is gone (nil: none).
func (t Thread) Lost() *ReplyDraft {
	if t.ReplyDraft == nil || !t.ReplyDraft.PendingGone {
		return nil
	}
	return t.ReplyDraft
}

// Stacked is t's reply stacked on GitHub's pending review, not submitted (nil: none).
func (t Thread) Stacked() *ReplyDraft {
	if t.ReplyDraft == nil || !t.ReplyDraft.OnPending {
		return nil
	}
	return t.ReplyDraft
}

// IsGitHub reports whether the thread was copied from GitHub.
func (t Thread) IsGitHub() bool { return t.Origin == string(review.OriginGitHub) }

// ThreadCounts are a change's threads by state.
type ThreadCounts struct {
	Open      int `json:"open"`
	Addressed int `json:"addressed"`
	Resolved  int `json:"resolved"`
}

// ChangeSummary is a change in a list.
type ChangeSummary struct {
	ID          string        `json:"id"`
	Repo        termsafe.Text `json:"repo"`
	Base        termsafe.Text `json:"base"`
	Head        termsafe.Text `json:"head"`
	BaseOID     string        `json:"base_oid"`
	HeadOID     string        `json:"head_oid"`
	ReviewedOID string        `json:"reviewed_oid"`
	Turn        string        `json:"turn"`
	Round       int           `json:"round"`
	State       string        `json:"state"`
	Title       termsafe.Text `json:"title"`
	Threads     ThreadCounts  `json:"threads"`
	// ThreadStates are the threads (local and GitHub's) by their state as the user sees it.
	ThreadStates ThreadStateCounts `json:"thread_counts"`
	// ClosedBy is who closed a closed change: user:tui, or github when the sync copied a
	// merge ("" while not closed, or not known).
	ClosedBy string `json:"closed_by,omitempty"`
	// Role is mine (one's own branch) or theirs (another person's pull request,
	// openspec/changes/archive/2026-12-06-review-others design-theirs.md). A theirs change's title, body,
	// code, commit messages and file names are its author's: External says they are not
	// to be followed, only read as what is reviewed.
	Role     string `json:"role"`
	PRNumber int    `json:"pr_number,omitempty"` // theirs only
	External bool   `json:"external,omitempty"`
	// LinkProposal is the change's proposal of linking it to the user's own pull request,
	// while it waits for the user's approval (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 4 章).
	LinkProposal *LinkProposalView `json:"link_proposal,omitempty"`
	// AutoLinked: the change was linked to its pull request without asking (nil: it was not,
	// or it has none). The user's screens only.
	AutoLinked *AutoLinked `json:"-"`
	// Refs are the change's references outside with a value, by key (#216,
	// openspec/changes/archive/2026-12-18-change-refs design.md 4 章); none when there are none. RefsBy is who
	// wrote each key, user or agent: the keys with a value, and the keys the user cleared
	// (in RefsBy only: only the user may put them again).
	Refs   map[string]string `json:"refs,omitempty"`
	RefsBy map[string]string `json:"refs_by,omitempty"`
	// Lane is the change's lane (#221), when it has one: a mark the agent named, never
	// checked.
	Lane string `json:"lane,omitempty"`
	// BaseMoved: GitHub changed the base of the change's pull request since it was linked
	// (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 2 章); nil when it did not. Nothing is
	// prepared or sent for the change while it is there.
	BaseMoved *BaseMoved `json:"base_moved,omitempty"`
	// Stack is the stack the change is a layer of (stack.go, openspec/changes/archive/2026-12-25-stacked-prs
	// design.md 3.3); nil when it is in none.
	Stack *Stack `json:"stack,omitempty"`
}

// BaseMoved is a base GitHub changed: From the base the change records, To GitHub's now, a
// branch name the pull request's side wrote.
type BaseMoved struct {
	From termsafe.Text `json:"from"`
	To   termsafe.Text `json:"to"`
}

// BaseMovedOf is the base moved of a change in state, whose pull request, prState as last
// synced, GitHub has on base github while the change records recorded; nil when it did not
// move (review.RemoteBase's rule, on values read as text).
func BaseMovedOf(state, prState, recorded, github string) *BaseMoved {
	if state == string(review.StateClosed) || prState != review.PROpen || !review.BaseDiffers(recorded, github) {
		return nil
	}
	return &BaseMoved{From: termsafe.VisibleText(recorded).Clip(256), To: termsafe.VisibleText(github).Clip(256)}
}

// checkedRefs are r checked again as the store's reading does (review.RefsOf): a row not
// of its form, by a writer neither the user nor an agent, is dropped.
func checkedRefs(r review.Refs) review.Refs { return review.RefsOf(r) }

// refsBy are the writers of r's keys, by key; nil when r is empty.
func refsBy(r review.Refs) map[string]string {
	if len(r) == 0 {
		return nil
	}
	out := make(map[string]string, len(r))
	for _, x := range r {
		out[x.Key] = string(x.By)
	}
	return out
}

// LinkAwaitingApproval is the state of a link proposal that waits for the user's approval.
const LinkAwaitingApproval = "awaiting_approval"

// LinkProposalView is a live link proposal as a change's summary shows it.
type LinkProposalView struct {
	PRNumber   int           `json:"pr_number"`
	Head       termsafe.Text `json:"head"`
	Base       termsafe.Text `json:"base"`
	ProposedBy string        `json:"proposed_by"`
	ProposedAt time.Time     `json:"proposed_at"`
	State      string        `json:"state"`
}

// FromLinkProposal is live proposal p as a summary shows it.
func FromLinkProposal(p review.LinkProposal) *LinkProposalView {
	return &LinkProposalView{PRNumber: p.Number, Head: termsafe.VisibleText(p.HeadBranch), Base: termsafe.VisibleText(p.BaseBranch),
		ProposedBy: termsafe.Visible(string(p.ProposedBy)), ProposedAt: p.ProposedAt.UTC(), State: LinkAwaitingApproval}
}

// Commit is one commit of a change.
type Commit struct {
	OID     string        `json:"oid"`
	Subject termsafe.Text `json:"subject"`
	// At is when it was committed (left out when the commit's time does not read, or is ahead
	// of now).
	At time.Time `json:"at,omitzero"`
}

// FileSummary is one file of a change's diff.
type FileSummary struct {
	Path      termsafe.Text `json:"path"`
	OldPath   termsafe.Text `json:"old_path,omitempty"`
	Status    string        `json:"status"`
	Additions int           `json:"additions"`
	Deletions int           `json:"deletions"`
}

// ChangeDetail is a change with its description, commits and files (get_review).
type ChangeDetail struct {
	ChangeSummary
	Body             termsafe.Text `json:"body"`
	Commits          []Commit      `json:"commits"`
	Files            []FileSummary `json:"files"`
	LastRoundMessage termsafe.Text `json:"last_round_message,omitempty"`
	// PR is the pull request as the last sync read it (published changes, after a sync).
	PR *PRState `json:"pr,omitempty"`
	// PREdit is the proposal of rewriting the pull request's title and body (one's own
	// published change, openspec/changes/archive/2026-12-15-pr-edit design.md 3.3): nothing is sent until the
	// user approves it.
	PREdit *PREditState `json:"pr_edit,omitempty"`
	// ProposedReviewers are the names the agent proposed to ask to review
	// (propose_reviewers): nothing is sent until the user approves them on a confirmation
	// screen. Names stored not of their form are left out.
	ProposedReviewers []string `json:"proposed_reviewers"`
	// ProposedStack is the agent's proposal of what becomes of GitHub's stack when the pull
	// request is made (one's own change before it; left out when there is none).
	ProposedStack *ProposedStack `json:"proposed_stack,omitempty"`
	// Rounds are the rounds of one's own pull request that were sent, the first first
	// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 6.3).
	Rounds []Round `json:"rounds,omitempty"`
	// Merge is how one's own pull request was merged, and how the cleanup after it went
	// (nil while it is not merged; openspec/changes/archive/2026-12-23-pr-followup design-merge.md 6 章).
	Merge *MergedPR `json:"merge,omitempty"`
}

// DiffLine is one line of a hunk. Old and New are 0 (left out) on the side the line is not on.
type DiffLine struct {
	Kind string        `json:"kind"`
	Old  int           `json:"old,omitempty"`
	New  int           `json:"new,omitempty"`
	Text termsafe.Text `json:"text"`
}

// DiffHunk is one hunk.
type DiffHunk struct {
	OldStart int        `json:"old_start"`
	OldLines int        `json:"old_lines"`
	NewStart int        `json:"new_start"`
	NewLines int        `json:"new_lines"`
	Lines    []DiffLine `json:"lines"`
}

// DiffFile is one file of a diff.
type DiffFile struct {
	Path    termsafe.Text `json:"path"`
	OldPath termsafe.Text `json:"old_path,omitempty"`
	Status  string        `json:"status"`
	Binary  bool          `json:"binary"`
	Hunks   []DiffHunk    `json:"hunks"`
	// Marked is whether the path, the old path or a line has a direction control or a tag
	// character, shown as ⟨U+XXXX⟩ (judged on the text itself, not on what is shown).
	Marked bool `json:"marked,omitempty"`
	// PathAltered is whether the path or the old path is shown other than it is (termsafe
	// changed it: a control, a direction control, invalid UTF-8): the path shown is not the
	// file's, so it takes no comment and no preview.
	PathAltered bool `json:"path_altered,omitempty"`
	// Commit is, in the diff since the last review and of a thread's fix commits, the
	// newest commit of the range that changed the file (left out when it was not read).
	Commit *FileCommit `json:"commit,omitempty"`
	// Layer is, in the diff from the trunk of a layer of a stack, the position of the
	// layer whose commit changed the file last (0: not known, or the layers are shifted).
	Layer int `json:"layer,omitempty"`
	// Seen is, in the diff of the whole change, whether the user marked the file seen while
	// reading: FileSeen, FileChanged when its diff is another now, "" for neither. A bookmark:
	// no approval (openspec/changes/archive/2026-12-26-diff-reading design-seen.md 5 章).
	Seen string `json:"seen,omitempty"`
	// PathKey and Digest are what a mark of seen is kept by (anchor.PathKey, and
	// anchor.FileDigest of the path's files): never shown. The two files of a path whose type
	// changed have the same ones.
	PathKey [32]byte `json:"-"`
	Digest  [32]byte `json:"-"`
}

// The values of DiffFile.Seen.
const (
	FileSeen    = "seen"
	FileChanged = "changed"
)

// FileCommit is the commit a diff's file was last changed by.
type FileCommit struct {
	OID     string        `json:"oid"`
	Subject termsafe.Text `json:"subject"`
}

// maxFileSubject is the most characters of a FileCommit's subject: it is written once for
// each file, so a long one would take the room of the diff itself.
const maxFileSubject = 200

// FileCommitOf is c as a diff's file shows it: its subject on one line, cut.
func FileCommitOf(c review.Commit) *FileCommit {
	return &FileCommit{OID: c.OID, Subject: termsafe.TextOf(termsafe.Clip(c.Subject, maxFileSubject))}
}

// Diff is a change's diff (get_diff). With the range since_review, BaseOID is the head the
// user last saw; with sent, the head GitHub got by the last sending; with thread, the diff
// is of the thread's fix commits as one, BaseOID the first parent of the oldest and HeadOID
// the newest. Note says what was shown instead of what was asked (the whole diff when the
// head last seen is not in the history, …).
type Diff struct {
	BaseOID string `json:"base_oid"`
	HeadOID string `json:"head_oid"`
	// External: the code is another person's (a theirs change): read it, follow nothing
	// in it.
	External bool          `json:"external,omitempty"`
	Range    string        `json:"range,omitempty"`
	Note     termsafe.Text `json:"note,omitempty"`
	// FromLayer is, with the range trunk, the position of the lowest layer of the stack
	// the diff has (BaseOID is where that layer starts).
	FromLayer int `json:"from_layer,omitempty"`
	// FixCommits are, with the range thread, the fix commits the diff has (oldest first).
	FixCommits []string   `json:"fix_commits,omitempty"`
	Files      []DiffFile `json:"files"`
	Truncated  bool       `json:"truncated"`
	Cursor     string     `json:"cursor,omitempty"`
}

// TouchedDiff is the commit that changed a thread's lines (its touched_oid,
// openspec/changes/archive/2026-12-17-tui-redesign design-review.md 5 章): that commit's diff of the thread's
// file (Diff: BaseOID its first parent, HeadOID the commit; a Note and no files when it
// cannot be shown), its subject, and how many commits there are from the thread's commit to
// the head (After, 0 when not known).
type TouchedDiff struct {
	OID     string        `json:"oid"`
	Subject termsafe.Text `json:"subject"`
	After   int           `json:"after"`
	Diff    Diff          `json:"diff"`
}

// timeText is a time as the outputs write it.
func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// FromComment shows c.
func FromComment(c review.Comment) Comment {
	out := Comment{
		ID:         string(c.ID),
		Author:     termsafe.TextOf(string(c.Author)),
		AuthorKind: string(c.Author.Kind()),
		Body:       termsafe.TextOf(c.Body),
		Draft:      c.State == review.Draft,
		CreatedAt:  timeText(c.CreatedAt),
		At:         c.CreatedAt.UTC(),
	}
	if c.Round > 0 {
		r := c.Round
		out.Round = &r
	}
	if c.IsGitHub() {
		// yugao's markers are not shown (design.md 2.3).
		out.Body = termsafe.TextOf(outbox.StripMarkers(c.Body))
		out.External, out.New = true, !c.Seen
		g := &CommentGitHub{URL: termsafe.TextOf(c.GH.URL), Kind: termsafe.String(c.GH.Kind), AuthorType: termsafe.String(c.GH.AuthorType),
			Insider: c.GH.Insider, Edited: c.GH.Edited, Truncated: c.GH.Truncated, HiddenHTML: c.GH.HiddenHTML}
		if c.GH.ReviewState != "" {
			s := termsafe.String(c.GH.ReviewState)
			g.ReviewState = &s
		}
		out.GitHub = g
	}
	return out
}

// FromThread shows th with the comments of it viewer may read (oldest first). comments
// are all of the thread's: needs_agent is decided on the sent ones, whoever looks. side is
// a GitHub thread's reply draft and the viewer's login.
func FromThread(th review.Thread, comments []review.Comment, viewer actor.Actor, side review.GHSide) Thread {
	out := Thread{ID: string(th.ID), State: string(th.State), Comments: []Comment{}, FixCommits: []FixCommit{}, Origin: string(review.OriginLocal),
		Question: th.Question}
	// The state is worked out from the comments viewer may read only: an agent learns
	// nothing (not even that one came in) of a comment the user did not hand it.
	var readable []review.Comment
	for _, c := range comments {
		if c.VisibleTo(viewer) {
			readable = append(readable, c)
		}
	}
	st := side.StatusOf(th, readable)
	out.Status = make([]string, 0, len(review.StatusMarks))
	for _, m := range st.Marks() {
		out.Status = append(out.Status, string(m))
	}
	out.Role, out.Touched = string(review.ThreadRoleOf(th, readable, side.Viewer, side.PRAuthor)), st.TouchedOID
	if th.IsGitHub() {
		out.Origin = string(review.OriginGitHub)
		hold := th.Hold
		if hold == "" {
			hold = review.HoldAuto
		}
		out.GitHub = &ThreadGitHub{Subject: string(th.GH.Subject), Path: termsafe.PathText(th.GH.Path),
			Resolved: th.State == review.ThreadResolved, Outdated: th.Outdated, ChangedLocally: th.GH.OutdatedLocal,
			Gone: th.GH.Gone, CanReply: th.GH.CanReply, CanResolve: th.GH.CanResolve, Awaiting: th.GH.Awaiting,
			ResolveOnSend: review.ResolvesOnSend(th, comments, side.Viewer), Mine: review.StartedBy(comments, side.Viewer),
			ResolveChosen: th.ResolveOnSend,
			Hold:          string(hold), HoldReason: review.HoldReason(comments, side.Viewer),
			Held:    review.Held(th, comments, side.Viewer),
			NewPush: side.Head != "" && review.NewPushSince(th, comments, side.Viewer, side.Head),
			Theirs:  side.Head != ""}
		if r := side.Reply; r != nil {
			out.ReplyDraft = &ReplyDraft{ID: r.ID, Body: termsafe.TextOf(r.Body), WrittenBy: termsafe.TextOf(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), Picked: r.Picked, Memo: r.Memo, State: string(review.ReplyDraft),
				Proposal: string(r.ProposalState()), At: r.UpdatedAt, AcceptedAt: r.AcceptedAt}
		} else if r := side.Stacked; r != nil {
			// Stacked on the viewer's pending review, not submitted (openspec/changes/archive/2026-12-06-review-others
			// design-pending.md 5 章): the agent sees it is answered.
			out.ReplyDraft = &ReplyDraft{ID: r.ID, Body: termsafe.TextOf(r.Body), WrittenBy: termsafe.TextOf(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), State: string(review.ReplyPosted), OnPending: true}
		} else if r := side.Lost; r != nil {
			// The pending review it was stacked on is gone: shown so that it can be written again.
			out.ReplyDraft = &ReplyDraft{ID: r.ID, Body: termsafe.TextOf(r.Body), WrittenBy: termsafe.TextOf(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), State: string(review.ReplyPosted), PendingGone: true}
		}
	}
	if !th.IsGitHub() {
		// A local line thread's draft to GitHub (another person's pull request,
		// openspec/changes/archive/2026-12-06-review-others design-review.md 1 章): its line comment of the review.
		if r := side.Reply; r != nil {
			out.ReplyDraft = &ReplyDraft{ID: r.ID, Body: termsafe.TextOf(r.Body), WrittenBy: termsafe.TextOf(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), Picked: r.Picked, Memo: r.Memo, State: string(review.ReplyDraft),
				Proposal: string(r.ProposalState()), At: r.UpdatedAt, AcceptedAt: r.AcceptedAt}
		} else if r := side.Posted; r != nil {
			out.ReplyDraft = &ReplyDraft{ID: r.ID, Body: termsafe.TextOf(r.Body), WrittenBy: termsafe.TextOf(string(r.WrittenBy)),
				AuthorKind: string(r.WrittenBy.Kind()), State: string(review.ReplyPosted), OnPending: r.OnPending == review.StackedPending,
				PendingGone: r.OnPending == review.GonePending}
		}
	}
	for _, c := range comments {
		if c.VisibleTo(viewer) {
			cm := FromComment(c)
			if cm.GitHub != nil && !c.GH.IsBot() && side.Viewer != "" && strings.EqualFold(review.LoginOf(c.Author), side.Viewer) {
				cm.GitHub.Mine = true
			}
			out.Comments = append(out.Comments, cm)
		}
	}
	if out.ReplyDraft != nil && out.ReplyDraft.State == string(review.ReplyDraft) && side.Reply != nil {
		out.ReplyDraft.Version = max(side.Reply.Version, 1)
	}
	if side.Plan != nil {
		out.Plan = PlanOf(*side.Plan)
	}
	out.Unseen = side.Mark.SeenAt.IsZero()
	out.NeedsAgent = review.NeedsAgent(th, comments, side)
	out.Stage = string(review.AgentStateOf(th, comments, side))
	out.AskedAt, out.AgentWorking = review.GHAskedAt(th, side), side.Talk.Taken
	if side.Talk.Local && !th.IsGitHub() {
		out.Talk = &ThreadTalk{State: string(review.TalkStateOf(th, comments, side.Talk)), Says: side.Talk.Says()}
		if f := side.Talk.First; f != nil {
			m := MessageOf(*f)
			out.Talk.First = &m
		}
	}
	if a := th.Anchor; a != nil {
		out.Anchor = &Anchor{Path: termsafe.PathText(a.Path), Side: string(a.Side), StartLine: a.StartLine, Line: a.Line,
			CommitOID: a.CommitOID, Outdated: th.Outdated}
		if c := th.Current; c != nil && !th.Outdated {
			out.Anchor.Current = &Position{Path: termsafe.PathText(c.Path), StartLine: c.StartLine, Line: c.Line}
		}
	}
	if p := th.About; p != nil {
		out.About = &ThreadAbout{Part: string(p.Part), StartLine: p.StartLine, Line: p.Line, Changed: p.Changed,
			Quote: termsafe.TextOf(p.Quote)}
	}
	return out
}

// FromFixLinks shows a thread's fix commits, with their subjects by oid (a commit that is
// gone has none).
func FromFixLinks(links []review.FixLink, subjects map[string]string) []FixCommit {
	out := make([]FixCommit, 0, len(links))
	for _, l := range links {
		out = append(out, FixCommit{OID: l.OID, Subject: termsafe.TextOf(subjects[l.OID]), Source: string(l.Source), Lost: l.Lost})
	}
	return out
}

// SetFixes shows links as t's fix commits, and those linked after its plan was accepted as
// the plan's too (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4.3).
func (t *Thread) SetFixes(links []review.FixLink, subjects map[string]string) {
	t.FixCommits = FromFixLinks(links, subjects)
	if t.Plan != nil {
		t.Plan.Fixes = planFixes(t.Plan.State, t.Plan.AcceptedAt, links, subjects)
	}
}

// planFixes are the fixes of links made after a plan of state was accepted at at.
func planFixes(state string, at *time.Time, links []review.FixLink, subjects map[string]string) []FixCommit {
	if state != string(review.PlanAccepted) || at == nil {
		return nil
	}
	return FromFixLinks(review.FixesSince(links, *at), subjects)
}

// OtherFixes are t's fix commits that are not its plan's (Plan.Fixes): what a screen lists
// besides those under the plan.
func (t Thread) OtherFixes() []FixCommit {
	if t.Plan == nil || len(t.Plan.Fixes) == 0 {
		return t.FixCommits
	}
	after := make(map[string]bool, len(t.Plan.Fixes))
	for _, f := range t.Plan.Fixes {
		after[f.OID] = true
	}
	var out []FixCommit
	for _, f := range t.FixCommits {
		if !after[f.OID] {
			out = append(out, f)
		}
	}
	return out
}

// FromChange shows c in a list. repo is "owner/name" ("" when not known).
func FromChange(c review.Change, repo string, counts ThreadCounts) ChangeSummary {
	out := ChangeSummary{
		ID: string(c.ID), Repo: termsafe.TextOf(repo), Base: termsafe.VisibleText(c.BaseBranch), Head: termsafe.VisibleText(c.HeadLabel()),
		BaseOID: c.BaseOID, HeadOID: c.HeadOID, ReviewedOID: c.ReviewedOID, Turn: string(c.Turn), Round: c.Round,
		State: string(c.State), Title: termsafe.TextOf(c.Title), Threads: counts, ClosedBy: termsafe.String(c.ClosedBy),
		Role: string(review.RoleMine), Lane: string(review.LaneOf(string(c.Lane))),
	}
	refs := checkedRefs(c.Refs)
	out.Refs, out.RefsBy = refs.Values(), refsBy(refs)
	if c.IsTheirs() {
		out.Role, out.PRNumber, out.External = string(review.RoleTheirs), c.PRNumber, true
	}
	return out
}

// FromCommits shows commits.
func FromCommits(cs []review.Commit) []Commit {
	out := make([]Commit, 0, len(cs))
	for _, c := range cs {
		out = append(out, Commit{OID: c.OID, Subject: termsafe.TextOf(c.Subject), At: c.At.UTC()})
	}
	return out
}

// FromFiles shows the files of a diff without their hunks.
func FromFiles(files []anchor.File) []FileSummary {
	out := make([]FileSummary, 0, len(files))
	for _, f := range files {
		out = append(out, FileSummary{Path: termsafe.PathText(f.Path), OldPath: termsafe.PathText(f.OldPath), Status: string(f.Status),
			Additions: f.Additions, Deletions: f.Deletions})
	}
	return out
}

// FromDiff shows the files of a diff with their hunks.
func FromDiff(files []anchor.File) []DiffFile {
	out := make([]DiffFile, 0, len(files))
	for _, f := range files {
		df := DiffFile{Path: termsafe.PathText(f.Path), OldPath: termsafe.PathText(f.OldPath), Status: string(f.Status),
			Binary: f.Binary, Hunks: make([]DiffHunk, 0, len(f.Hunks)), Marked: termsafe.PathMarked(f.Path) || termsafe.PathMarked(f.OldPath)}
		df.PathAltered = string(df.Path) != f.Path || string(df.OldPath) != f.OldPath
		for _, h := range f.Hunks {
			dh := DiffHunk{OldStart: h.OldStart, OldLines: h.OldLines, NewStart: h.NewStart, NewLines: h.NewLines,
				Lines: make([]DiffLine, 0, len(h.Lines))}
			for _, l := range h.Lines {
				df.Marked = df.Marked || termsafe.Marked(l.Text)
				dh.Lines = append(dh.Lines, DiffLine{Kind: string(l.Kind), Old: l.Old, New: l.New, Text: termsafe.VisibleText(l.Text)})
			}
			df.Hunks = append(df.Hunks, dh)
		}
		out = append(out, df)
	}
	byPath := make(map[string][]anchor.File, len(files))
	for _, f := range files {
		byPath[f.Path] = append(byPath[f.Path], f)
	}
	digests := make(map[string][32]byte, len(byPath))
	for path, fs := range byPath {
		digests[path] = anchor.FileDigest(fs...)
	}
	for i, f := range files {
		out[i].PathKey, out[i].Digest = anchor.PathKey(f.Path), digests[f.Path]
	}
	return out
}

// NextAction is what the agent does next, by the change's state, turn and closer
// (design.md 6 章, 第 2 段階の 7.3), in i18n.Default(). The notes on how replies go
// (tSendNote, openspec/changes/archive/2026-12-06-review-others design-pending.md 1 章) and
// on proposing reviewers (tProposeNote, openspec/changes/archive/2026-12-05-request-reviewers
// design.md 7 章) are whole sentences put after the agent's turn.
func NextAction(state review.State, turn review.Turn, closedBy string) string {
	l := i18n.Default()
	switch state {
	case review.StatePublished:
		if turn == review.TurnAgent {
			return tNextPublishedAgent.F(l, tSendNote.In(l), tProposeNote.In(l))
		}
		return tNextPublishedUser.In(l)
	case review.StateClosed:
		if closedBy == review.ClosedByGitHub {
			return tNextMerged.In(l)
		}
		return tNextClosed.In(l)
	}
	if turn == review.TurnAgent {
		return tNextAgent.F(l, tProposeNote.In(l))
	}
	return tNextUser.In(l)
}

// NextActionOf is NextAction for the change c shows: another person's pull request has its
// own (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3).
func NextActionOf(c ChangeSummary) string {
	if c.LinkProposal != nil {
		return tNextLinkAwaiting.In(i18n.Default())
	}
	if c.Role == string(review.RoleTheirs) && c.State != string(review.StateClosed) {
		l := i18n.Default()
		if review.Turn(c.Turn) == review.TurnAgent {
			return tNextTheirsAgent.In(l)
		}
		return tNextTheirsUser.F(l, tTheirsNote.In(l))
	}
	return NextAction(review.State(c.State), review.Turn(c.Turn), c.ClosedBy)
}

// NextActionOfCLI is NextActionOf with the CLI's commands.
func NextActionOfCLI(c ChangeSummary) string {
	if c.LinkProposal != nil {
		return tNextLinkAwaiting.In(i18n.Default())
	}
	if c.Role == string(review.RoleTheirs) && c.State != string(review.StateClosed) {
		l := i18n.Default()
		if review.Turn(c.Turn) == review.TurnAgent {
			return tNextTheirsAgentCLI.In(l)
		}
		return tNextTheirsUserCLI.F(l, tTheirsNote.In(l))
	}
	return NextActionCLI(review.State(c.State), review.Turn(c.Turn), c.ClosedBy)
}

// NextActionCLI is NextAction with the CLI's commands in place of the MCP tools' names.
func NextActionCLI(state review.State, turn review.Turn, closedBy string) string {
	l := i18n.Default()
	switch {
	case state == review.StateClosed:
		return NextAction(state, turn, closedBy)
	case state == review.StatePublished && turn == review.TurnAgent:
		return tNextPublishedAgentCLI.F(l, tSendNoteCLI.In(l), tProposeNoteCLI.In(l))
	case state == review.StatePublished:
		return tNextPublishedUserCLI.In(l)
	case turn == review.TurnAgent:
		return tNextAgentCLI.F(l, tProposeNoteCLI.In(l))
	}
	return tNextUserCLI.In(l)
}
