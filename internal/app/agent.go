package app

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The agents' side of the use cases (#143): what the agents' entry points (internal/cli,
// internal/mcpserver) are given. They never get *Review, *Sync, *Publish or the other
// writing use cases whole, so that no approval, confirmation screen, send or user-only
// operation (ReadForSend, LinkPR, Close, …) can be reached from them; the user's side
// (the TUI and the web screen) keeps the concrete types. internal/archtest
// (agentface_test.go) checks the entry points by type and pins these method sets.

// AgentReview are the review's writes an agent may make: start a review, write comments,
// replies and drafts of replies, mark a thread addressed, propose reviewers, ask for a
// review and change the description.
type AgentReview interface {
	StartReview(ctx context.Context, by actor.Actor, in StartInput) (review.Change, error)
	AddComment(ctx context.Context, by actor.Actor, in CommentInput) (review.Thread, error)
	Reply(ctx context.Context, by actor.Actor, threadRef, body string) (review.Comment, error)
	DraftReply(ctx context.Context, by actor.Actor, threadRef, body string) (review.GHReply, error)
	DraftReplyAt(ctx context.Context, by actor.Actor, in DraftAtInput) (review.Thread, review.GHReply, error)
	MarkAddressed(ctx context.Context, by actor.Actor, threadRef string, commits []string, body string) (review.Thread, error)
	ProposeReviewers(ctx context.Context, by actor.Actor, changeRef string, names []string) (review.Change, error)
	// RequestReview, UpdateDescription, ProposeReview and AgentSync.StartTheirs take the
	// lane (#221; "" for none) put on the change they make wait for approval.
	RequestReview(ctx context.Context, by actor.Actor, lane review.Lane, changeRef, message string) (review.Change, []string, error)
	UpdateDescription(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, title, body *string) (review.Change, error)
	// ProposeStack puts the proposal of what becomes of GitHub's stack when the pull request
	// is made, or takes it away, with the title and body when given (#413): only what is in at
	// first on the user's list of what to send; nothing is sent.
	ProposeStack(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, in ProposeStackInput) (review.Change, error)
	// SetRefs puts or takes away the change's references outside (any keys; #216):
	// never a key the user wrote or cleared (refs.go).
	SetRefs(ctx context.Context, by actor.Actor, changeRef string, in review.RefsInput) (review.Change, error)
	// SetBase changes the base of one's own change before its pull request (set_base.go):
	// refused with one, and while an approval of the change is not finished.
	SetBase(ctx context.Context, by actor.Actor, changeRef, base string) (review.Change, error)
	// DiscardEdit takes away the proposal of rewriting the pull request's title and body
	// (openspec/changes/archive/2026-12-15-pr-edit design.md 3.2): it sends nothing.
	DiscardEdit(ctx context.Context, by actor.Actor, changeRef string) error
	// ProposeReview puts the proposal of the kind and the way of sending the review of
	// another person's pull request, and DiscardReviewProposal takes it away (#168): only
	// the confirmation screen's first choice; nothing is sent.
	ProposeReview(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, in ProposeReviewInput) (review.ReviewProposal, error)
	DiscardReviewProposal(ctx context.Context, by actor.Actor, changeRef string) (review.ChangeID, error)
	// Say writes in the conversation with the user (openspec/changes/archive/2026-12-17-tui-redesign
	// design-agent.md 1 章). Accepting and discarding proposals are not here: the user's.
	Say(ctx context.Context, by actor.Actor, in SayInput) (review.Message, error)
	// DraftReplyFor is DraftReply with the thread's plan (body or plan, or both in one
	// transaction; openspec/changes/archive/2026-12-22-review-layout design-thread.md 4.2), tied to a request
	// the agent took ("" for none); Take and Finish take a request the user queued and end
	// it (design-agent.md 3.1). Asking and canceling, and accepting and discarding a plan,
	// are not here: the user's.
	DraftReplyFor(ctx context.Context, by actor.Actor, threadRef, body, plan, request string) (review.GHReply, error)
	// DraftRewrite puts a rewrite of the pull request's title and body on a thread about them
	// (#253, openspec/changes/archive/2026-12-23-body-threads design.md 4 章): it waits for the user, who alone
	// accepts it. It writes neither.
	DraftRewrite(ctx context.Context, by actor.Actor, in RewriteInput) error
	// WithdrawDraft takes back the agent's own line draft of an earlier head, still waiting,
	// in a review it took (#316, ADR 0121): the user reads it on and puts it back. Putting it
	// back (RestoreDraft) is not here: the user's. Of one the user accepted, the withdrawing
	// is only suggested (suggested; #318, ADR 0122); answering that is not here either.
	WithdrawDraft(ctx context.Context, by actor.Actor, in WithdrawInput) (suggested bool, err error)
	Take(ctx context.Context, by actor.Actor, id string) (review.Request, error)
	Finish(ctx context.Context, by actor.Actor, in FinishInput) (review.Request, error)
	// GroupApprovals puts a group of screens to approve together with the reason the agent
	// asks for them (#213, openspec/changes/archive/2026-12-19-approval-groups design-store.md 3 章): it reads
	// the store and git only, sends nothing and approves nothing. Excluding, restoring,
	// discarding and approving are the user's.
	GroupApprovals(ctx context.Context, by actor.Actor, in GroupInput) (readmodel.GroupCreated, error)
	// ProposeArtifact and WithdrawArtifact put and take away the proposal of an artifact on
	// one's own pull request (artifact_propose.go; #387): the store alone is written.
	// Approving and sending one are not here: the user's.
	ProposeArtifact(ctx context.Context, by actor.Actor, in ArtifactInput) (readmodel.ArtifactProposed, error)
	WithdrawArtifact(ctx context.Context, by actor.Actor, changeRef, name string) (readmodel.ArtifactProposed, error)
}

// AgentQuery are the reads an agent may make.
type AgentQuery interface {
	Changes(ctx context.Context, viewer actor.Actor) ([]readmodel.ChangeSummary, error)
	Summary(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.ChangeSummary, error)
	Detail(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.ChangeDetail, error)
	// Restack is what is to be stacked again seen from the change, and the commands that do
	// it (restack.go; it only reads).
	Restack(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Restack, error)
	// BaseChoices are what the change may be stacked on (base_candidates.go; it only reads).
	BaseChoices(ctx context.Context, viewer actor.Actor, changeRef string, sizes bool) (readmodel.BaseChoices, error)
	// Describe is update_description's result: the change and the proposal of rewriting its
	// pull request (openspec/changes/archive/2026-12-15-pr-edit).
	Describe(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.DescribeResult, error)
	Threads(ctx context.Context, viewer actor.Actor, changeRef string, f ThreadFilter) ([]readmodel.Thread, error)
	Thread(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.Thread, error)
	DiffRange(ctx context.Context, viewer actor.Actor, in DiffInput) (readmodel.Diff, error)
	AskText(ctx context.Context, viewer actor.Actor, in AskInput) (string, error)
	AskPoint(ctx context.Context, viewer actor.Actor, t AskTarget) (AskPoint, error)
	Wait(ctx context.Context, viewer actor.Actor, changeRef string, timeout time.Duration, opt WaitOptions) (readmodel.WaitResult, error)
	// FindOpenspec and OpenspecFile read the openspec changes the review names
	// (get_openspec, yugao openspec; openspec/changes/archive/2026-12-17-tui-redesign design-review.md 7 章).
	FindOpenspec(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Openspec, error)
	OpenspecFile(ctx context.Context, viewer actor.Actor, changeRef, name, file string) (readmodel.OpenspecContent, error)
	// Messages and Drafts read the conversation and the drafts (without what is not the
	// agent's to see, converse.go); the messages of one thread with threadRef.
	ThreadMessages(ctx context.Context, viewer actor.Actor, changeRef, threadRef, after string) (readmodel.Messages, error)
	// WaitThreadMessages waits for the user's message (list_messages' wait_sec, design-wait.md
	// 2 章), on thread threadRef when it is not "".
	WaitThreadMessages(ctx context.Context, viewer actor.Actor, changeRef, threadRef, after string, timeout time.Duration) (readmodel.Messages, error)
	Drafts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Drafts, error)
	// Requests, RequestTaken and WaitRequests read what the user asked (requests.go).
	Requests(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Requests, error)
	RequestTaken(ctx context.Context, viewer actor.Actor, id string) (readmodel.RequestTaken, error)
	WaitRequests(ctx context.Context, viewer actor.Actor, f RequestFilter, timeout time.Duration) (readmodel.RequestWait, error)
	// Artifacts and Artifact read the pull request's artifacts (artifacts.go): an agent gets
	// its user's own and those the user handed to it. Handing one is not here: the user's.
	Artifacts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Artifacts, error)
	Artifact(ctx context.Context, viewer actor.Actor, changeRef string, number int) (readmodel.Artifact, error)
	// ArtifactDraft reads one proposal of an artifact with its body (artifact_propose.go).
	ArtifactDraft(ctx context.Context, viewer actor.Actor, changeRef, name string) (readmodel.ArtifactDraft, error)
}

// AgentSync are the syncs an agent may run (sync_reviews and start_review {pr}): never
// the reading for a send (ReadForSend) nor the linking of a pull request (LinkPR), which
// are the user's.
type AgentSync interface {
	SyncPR(ctx context.Context, by actor.Actor, changeRef string, opt SyncOptions) (readmodel.SyncResult, error)
	StartTheirs(ctx context.Context, by actor.Actor, lane review.Lane, number int, confirm *TheirsConfirm) (review.Change, readmodel.SyncResult, error)
}

// Agent is the agents' side of one repository's use cases. Sync is nil when the entry
// point has no sync (the CLI).
type Agent struct {
	Review AgentReview
	Query  AgentQuery
	Sync   AgentSync
}

var (
	_ AgentReview = (*Review)(nil)
	_ AgentQuery  = (*Query)(nil)
	_ AgentSync   = (*Sync)(nil)
)
