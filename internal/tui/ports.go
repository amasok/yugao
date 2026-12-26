package tui

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The use cases the screens run on, as the screens use them (#147): each screen's small
// interface holds only the methods it calls, and the Options' fields are their sums.
// app's types satisfy them unchanged (the assertions below); a test can give a fake.
//
// nil means "there is none" (Options.Publish nil: no confirmation screen). Give a field
// only a non-nil value: a nil *app.Publish put in it is not nil (cmd/yugao's repoOptions).

// ThreadOps writes a thread's comments and states (the thread and input screens).
type ThreadOps interface {
	AddComment(ctx context.Context, by actor.Actor, in app.CommentInput) (review.Thread, error)
	// StartThread makes a local thread of one's own change whose first word is said to the
	// agent (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章).
	StartThread(ctx context.Context, by actor.Actor, in app.CommentInput) (review.Thread, review.Message, error)
	Reply(ctx context.Context, by actor.Actor, threadRef, body string) (review.Comment, error)
	EditDraft(ctx context.Context, by actor.Actor, commentRef, body string) (review.Comment, error)
	DraftReply(ctx context.Context, by actor.Actor, threadRef, body string) (review.GHReply, error)
	DraftReplyAt(ctx context.Context, by actor.Actor, in app.DraftAtInput) (review.Thread, review.GHReply, error)
	DeleteDraft(ctx context.Context, by actor.Actor, commentRef string) (threadDeleted bool, err error)
	DeleteReply(ctx context.Context, by actor.Actor, threadRef, seen string, seenVersion int) error
	Reopen(ctx context.Context, by actor.Actor, threadRef string) (review.Thread, error)
	Resolve(ctx context.Context, by actor.Actor, threadRef string) (review.Thread, error)
	SetHold(ctx context.Context, by actor.Actor, threadRef string, hold review.Hold) (review.Thread, error)
	SetResolveOnSend(ctx context.Context, by actor.Actor, threadRef string, on bool) (review.Thread, error)
	PickSeen(ctx context.Context, by actor.Actor, threadRef, seen string, seenVersion int, on bool) (review.GHReply, error)
	// The conversation with the agent and its proposals (agent.go, openspec/changes/archive/2026-12-17-tui-redesign
	// design-agent.md 1・2 章).
	Say(ctx context.Context, by actor.Actor, in app.SayInput) (review.Message, error)
	AcceptSeen(ctx context.Context, by actor.Actor, threadRef, seen string, seenVersion int) (review.GHReply, error)
	EditAccept(ctx context.Context, by actor.Actor, threadRef, body string, seenVersion int) (review.GHReply, error)
	Discard(ctx context.Context, by actor.Actor, threadRef string, seenVersion int) error
	// RestoreDraft puts back a line draft the agent withdrew (withdrawn.go), as it was.
	RestoreDraft(ctx context.Context, by actor.Actor, replyID string) (review.GHReply, error)
	// The user's answers to an agent's suggestions to withdraw drafts accepted (suggested.go),
	// as the screen showed them.
	TakeSuggestions(ctx context.Context, by actor.Actor, changeRef string, seen []review.SuggestionSeen) error
	KeepSuggested(ctx context.Context, by actor.Actor, seen review.SuggestionSeen) error
	// The threads' plans (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4.3), as the
	// version read, from the TUI's lane (Options.Lane).
	AcceptPlan(ctx context.Context, by actor.Actor, lane review.Lane, threadRef, seen string, seenVersion int) (review.ThreadPlan, error)
	EditPlan(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string, seen int, body string) (review.ThreadPlan, error)
	// The rewrites of the title and body (#253), as the screen showed them.
	AcceptRewrite(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string, seen review.RewriteSeen) (review.ThreadPlan, error)
	EditRewrite(ctx context.Context, by actor.Actor, lane review.Lane, threadRef string, seen review.RewriteSeen, title, body string) (review.ThreadPlan, error)
	DiscardPlan(ctx context.Context, by actor.Actor, threadRef string, seen int) error
	DiscardAcceptedPlan(ctx context.Context, by actor.Actor, threadRef string, seen int) error
	// What the user asks the agents (ask_agent.go, dash_approvals.go, design-agent.md 3・4 章).
	Request(ctx context.Context, by actor.Actor, in app.RequestInput) (review.Request, error)
	Cancel(ctx context.Context, by actor.Actor, id string) (review.Request, error)
	// A fix's (@f) result: accepted (pushed from the confirmation to send) or thrown away
	// with its worktree; FixNotIgnored: .worktrees/ is not in the repository's .gitignore.
	AcceptFix(ctx context.Context, by actor.Actor, id string) (dirty bool, err error)
	DiscardFix(ctx context.Context, by actor.Actor, id string) error
	FixNotIgnored(ctx context.Context) bool
}

// ChangeOps writes a change itself (the overview, the range view, the publish screen's
// description, a planned branch's start).
type ChangeOps interface {
	StartReview(ctx context.Context, by actor.Actor, in app.StartInput) (review.Change, error)
	// StartStack is StartReview with the layers under it that are not in yugao yet, from
	// the bottom up (started: those started, the change itself left out).
	StartStack(ctx context.Context, by actor.Actor, in app.StartStackInput) (c review.Change, started []string, err error)
	// SetBase changes the base of one's own change before its pull request (set_base.go).
	SetBase(ctx context.Context, by actor.Actor, changeRef, base string) (review.Change, error)
	Close(ctx context.Context, by actor.Actor, changeRef string) error
	TakeBack(ctx context.Context, by actor.Actor, changeRef string) error
	HandOff(ctx context.Context, by actor.Actor, changeRef string) (review.Round, error)
	// The two after a question on the agent's turn, for the round it was asked on
	// (app.ErrRoundMoved: another one now).
	TakeBackRound(ctx context.Context, by actor.Actor, changeRef string, round int) (took bool, err error)
	HandOffAgain(ctx context.Context, by actor.Actor, changeRef string, round int) (review.Round, error)
	Refresh(ctx context.Context, by actor.Actor, changeRef string) ([]string, error)
	// SaveDescription writes the title and body of the input opened on shown.
	SaveDescription(ctx context.Context, by actor.Actor, lane review.Lane, changeRef string, title, body *string, shown app.TextsShown) (review.Change, error)
	DiscardEdit(ctx context.Context, by actor.Actor, changeRef string) error
	// SetRefs writes the change's references outside (prj, asagao; refs.go, #216).
	SetRefs(ctx context.Context, by actor.Actor, changeRef string, in review.RefsInput) (review.Change, error)
	// HandArtifact hands another person's artifact of the pull request to the agents as the
	// screen showed it (seen: its mark), or takes the handing away (artifacts.go).
	HandArtifact(ctx context.Context, by actor.Actor, changeRef string, ghID int64, seen string, on bool) error
	// ProposeArtifact writes the proposal of an artifact on one's own pull request
	// (artifacts.go): the store alone is written. x throws one away with its approvals
	// (ArtifactPutter.DiscardArtifact).
	ProposeArtifact(ctx context.Context, by actor.Actor, in app.ArtifactInput) (readmodel.ArtifactProposed, error)
}

// Threads is Options.Review (*app.Review).
type Threads interface {
	ThreadOps
	ChangeOps
}

// SeenMarker is Options.Seen (*app.Review): what the user looked at (openspec/changes/
// tui-redesign design-review.md 3.3): a thread opened, the head a review screen was opened on.
type SeenMarker interface {
	MarkSeen(ctx context.Context, by actor.Actor, threadRef string) error
	MarkHeadSeen(ctx context.Context, by actor.Actor, changeRef string) (string, error)
	// MarkSendSeen records that the user saw item of what the change sends, as it was shown
	// (send_item.go): shown is its digest.
	MarkSendSeen(ctx context.Context, by actor.Actor, changeRef string, item review.SendItemName, shown string) error
	// ReadConversation marks the change's conversation read up to upTo, forward only
	// (conv_read.go, openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.2).
	ReadConversation(ctx context.Context, by actor.Actor, changeRef string, upTo time.Time) (bool, error)
	// MarkFileSeen marks a file of the diff seen, or takes the mark off (file_seen.go).
	MarkFileSeen(ctx context.Context, by actor.Actor, in app.FileSeenInput) error
}

// Layout is Options.Layout (wire.TUILayout): how wide the left of the overview is, one for
// all the screens of a TUI (openspec/changes/archive/2026-12-23-overview-split design.md 3 章).
type Layout interface {
	OverviewLeft() int       // in percent, from memory
	SetOverviewLeft(pct int) // in memory, at once: no file is touched
	Save() error             // writes the last one to its file; called from a tea.Cmd
}

// Reads is Options.Query (*app.Query): what every screen reads.
type Reads interface {
	Board(ctx context.Context, viewer actor.Actor) ([]readmodel.BoardItem, error)
	Overview(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Overview, error)
	Commits(ctx context.Context, changeRef string) ([]readmodel.Commit, error)
	Diff(ctx context.Context, changeRef, path string) (readmodel.Diff, error)
	DiffRange(ctx context.Context, viewer actor.Actor, in app.DiffInput) (readmodel.Diff, error)
	// DiffSpaces is what changed in spaces only in a diff read (diff_space.go).
	DiffSpaces(ctx context.Context, viewer actor.Actor, in app.DiffSpacesInput) (readmodel.DiffSpaces, error)
	// FileSeen are the files of the change marked seen (file_seen.go).
	FileSeen(ctx context.Context, viewer actor.Actor, changeRef string) (map[[32]byte][32]byte, error)
	// StackMarks are the marks of one file of a layer's diff (diff_stack.go).
	StackMarks(ctx context.Context, viewer actor.Actor, in app.StackMarksInput) (readmodel.StackMarks, error)
	File(ctx context.Context, changeRef, path string, limit int) (app.FileContent, error)
	// Restack is what is to be stacked again seen from the change, and the commands
	// (restack.go; it only reads).
	Restack(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Restack, error)
	// BaseChoices are what one's own change before its pull request may be stacked on
	// (set_base.go; it only reads).
	BaseChoices(ctx context.Context, viewer actor.Actor, changeRef string, sizes bool) (readmodel.BaseChoices, error)
	OriginCode(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.OriginCode, error)
	HeadCode(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.OriginCode, error)
	// FileText is the whole of one file of a diff, for its code's colours (diff_color.go).
	FileText(ctx context.Context, viewer actor.Actor, in app.DiffInput) (readmodel.FileText, error)
	TouchedDiff(ctx context.Context, viewer actor.Actor, threadRef string) (readmodel.TouchedDiff, error)
	FindOpenspec(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Openspec, error)
	OpenspecFile(ctx context.Context, viewer actor.Actor, changeRef, name, file string) (readmodel.OpenspecContent, error)
	Messages(ctx context.Context, viewer actor.Actor, changeRef, after string) (readmodel.Messages, error)
	Drafts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Drafts, error)
	Requests(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Requests, error)
	// WithdrawnDrafts are the line drafts the agents withdrew and the user did not put back.
	WithdrawnDrafts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.WithdrawnDrafts, error)
	// WithdrawSuggestions are the suggestions to withdraw drafts accepted, not answered yet.
	WithdrawSuggestions(ctx context.Context, viewer actor.Actor, changeRef string) ([]readmodel.WithdrawSuggestion, error)
	// ProposalVersions are the versions kept of a thread's proposals (the thread screen's,
	// openspec/changes/archive/2026-12-22-review-layout design-thread.md 3 章).
	ProposalVersions(ctx context.Context, viewer actor.Actor, threadRef string) ([]readmodel.ProposalVersion, error)
	// VersionDiff is what changed in a version of one against the version before it (the
	// response screen's V, openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.5).
	VersionDiff(ctx context.Context, viewer actor.Actor, threadRef string, kind review.ProposalKind, version int) (readmodel.VersionDiff, error)
	// Artifacts are the pull request's artifacts as the sync copied them, without their
	// bodies; Artifact is one with its body (artifacts.go).
	Artifacts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Artifacts, error)
	Artifact(ctx context.Context, viewer actor.Actor, changeRef string, number int) (readmodel.Artifact, error)
	// ArtifactDraft is one proposal of an artifact with its body; ArtifactRedraft the name
	// and body a proposal starts from when one's own artifact is written again.
	ArtifactDraft(ctx context.Context, viewer actor.Actor, changeRef, name string) (readmodel.ArtifactDraft, error)
	ArtifactRedraft(ctx context.Context, viewer actor.Actor, changeRef string, number int) (name, body string, err error)
}

// PRPublisher is the pull request's confirmation screen (publish.go, reviewers.go) and
// the outbox's retry and discard.
type PRPublisher interface {
	Prepare(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.PublishPreview, error)
	Approve(ctx context.Context, by actor.Actor, in app.ApproveInput) ([]outbox.Op, error)
	Send(ctx context.Context) (readmodel.SendResult, error)
	Retry(ctx context.Context, by actor.Actor, changeRef string) error
	Discard(ctx context.Context, by actor.Actor, changeRef string) error
	LookupReviewer(ctx context.Context, by actor.Actor, changeRef, name string) (readmodel.PublishReviewer, error)
	UnreviewedDiff(ctx context.Context, changeRef, from string) (readmodel.Diff, error)
	// FixDiff is the accepted fix's (@f) diff the confirmation to send pushes.
	FixDiff(ctx context.Context, changeRef string) (readmodel.Diff, error)
}

// ReviewSender is the review's confirmation screen (review_send.go).
type ReviewSender interface {
	PrepareReview(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.ReviewPreview, error)
	ApproveReview(ctx context.Context, by actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error)
}

// Responder is the replies' confirmation screen (respond.go).
type Responder interface {
	PrepareRespond(ctx context.Context, by actor.Actor, changeRef string, again bool) (readmodel.RespondPreview, error)
	ApproveRespond(ctx context.Context, by actor.Actor, pv readmodel.RespondPreview) ([]outbox.Op, error)
}

// Merger is the merge's confirmation screen (merge.go).
type Merger interface {
	PrepareMerge(ctx context.Context, by actor.Actor, changeRef string) (readmodel.MergePreview, error)
	ApproveMerge(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error)
	// FollowMerges waits for the merges of a GitHub stack that GitHub is at (merge_stack.go).
	FollowMerges(ctx context.Context) (readmodel.SendResult, error)
}

// Rewriter is the screen of rewriting a published pull request's title and body (edit.go,
// openspec/changes/archive/2026-12-15-pr-edit design-ui.md 1.2).
type Rewriter interface {
	PrepareEdit(ctx context.Context, by actor.Actor, changeRef string) (readmodel.EditPreview, error)
	ApproveEdit(ctx context.Context, by actor.Actor, pv readmodel.EditPreview) ([]outbox.Op, error)
}

// GroupApprover approves an agent's group of approvals at once (group.go, #213,
// openspec/changes/archive/2026-12-19-approval-groups design-approve.md 2.1).
type GroupApprover interface {
	ApproveGroup(ctx context.Context, by actor.Actor, groupID string, rev int, previews []readmodel.Screen) ([]outbox.Op, error)
}

// BaseAligner is the screen of taking the base GitHub changed as the change's
// (align_base.go, #367, openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 8 章).
type BaseAligner interface {
	PrepareAlignBase(ctx context.Context, by actor.Actor, changeRef string) (readmodel.AlignBasePreview, error)
	ApproveAlignBase(ctx context.Context, by actor.Actor, pv readmodel.AlignBasePreview) (readmodel.SyncResult, error)
}

// Publisher is Options.Publish (*app.Publish).
type Publisher interface {
	PRPublisher
	BaseAligner
	ReviewSender
	Responder
	Merger
	Rewriter
	GroupApprover
	ArtifactPutter
	SendLister
}

// SendLister is the screen of everything one's own pull request sends (send.go, #419,
// openspec/changes/send-all design.md 2・3 章): the list, what one y approves of it, and how
// that stands.
type SendLister interface {
	SendList(ctx context.Context, by actor.Actor, changeRef string) (readmodel.SendList, error)
	ApproveAll(ctx context.Context, by actor.Actor, sel app.SendSelection) ([]outbox.Op, error)
	SendProgress(ctx context.Context, by actor.Actor, changeRef string) (readmodel.SendProgress, error)
	StopSending(ctx context.Context, by actor.Actor, changeRef, op string) (int, error)
	// PushDiff is the diff of what the push sends, from and to as the list has them.
	PushDiff(ctx context.Context, by actor.Actor, changeRef, from, to string) (readmodel.Diff, error)
}

// ArtifactPutter sends an approved artifact again, or throws its proposal away
// (artifact_draft.go, #387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 7 章), by its
// name. Its approval is SendLister's.
type ArtifactPutter interface {
	RetryArtifact(ctx context.Context, by actor.Actor, changeRef, name string) error
	DiscardArtifact(ctx context.Context, by actor.Actor, in app.ArtifactDrop) error
}

// Groups is Options.Groups (*app.Groups): an agent's groups of approvals as the user's
// screens read them and change them (group.go, group_band.go; design-ui.md 1.2・1.4).
type Groups interface {
	Screen(ctx context.Context, id string) (readmodel.GroupScreen, error)
	ScreenGroup(ctx context.Context, changeRef, kind string) (*readmodel.ApprovalScreenGroup, error)
	Exclude(ctx context.Context, by actor.Actor, id string, rev, n int) error
	Restore(ctx context.Context, by actor.Actor, id string, rev, n int) error
	Discard(ctx context.Context, by actor.Actor, id string, rev int) error
}

// PRSyncer syncs the change's pull request and links one to it (github.go, response.go).
type PRSyncer interface {
	SyncPR(ctx context.Context, by actor.Actor, changeRef string, opt app.SyncOptions) (readmodel.SyncResult, error)
	HeadRelation(ctx context.Context, changeRef string) (app.HeadRelation, error)
	FindLink(ctx context.Context, by actor.Actor, changeRef string) (app.LinkChoices, error)
	LinkPR(ctx context.Context, by actor.Actor, cand app.LinkCandidate) (readmodel.SyncResult, error)
	AutoLink(ctx context.Context, by actor.Actor, changeRef string, force bool) (app.AutoLinkResult, error)
	AutoLinkedPR(ctx context.Context, by actor.Actor, changeRef string) (app.LinkedPRScreen, error)
	UnlinkPR(ctx context.Context, by actor.Actor, scr app.LinkedPRScreen) error
	MarkSeen(ctx context.Context, by actor.Actor, threadRef string) error
	// AutoFollow aligns the bases of the changes with no one asked (auto_follow.go).
	AutoFollow(ctx context.Context, by actor.Actor, changeIDs []string) ([]app.AutoFollowed, error)
	// FollowHeads brings the branches of the changes the user touched to GitHub's heads
	// (follow_head.go).
	FollowHeads(ctx context.Context, by actor.Actor, changeIDs []string) ([]app.HeadFollowed, error)
}

// PRStarter starts a review from a pull request on GitHub (github.go).
type PRStarter interface {
	StartCandidates(ctx context.Context, by actor.Actor) ([]review.OpenPR, error)
	StartFromPR(ctx context.Context, by actor.Actor, pr review.OpenPR) (review.Change, readmodel.SyncResult, error)
	StartMine(ctx context.Context, by actor.Actor, in app.StartMineInput) (review.Change, readmodel.SyncResult, error)
}

// TheirsSyncer reads and takes in the other people's pull requests (theirs.go).
type TheirsSyncer interface {
	Others(ctx context.Context) (readmodel.Others, error)
	TheirsSettings(ctx context.Context) ([]string, []outbox.PushRun, error)
	FetchTheirs(ctx context.Context, by actor.Actor, changeRef string, confirm *app.TheirsConfirm) (readmodel.SyncResult, error)
	StartTheirsOf(ctx context.Context, by actor.Actor, lane review.Lane, number int, expect string, confirm *app.TheirsConfirm) (review.Change, readmodel.SyncResult, error)
}

// LinkApprover is the screen of an agent's proposal of linking the change to the user's own
// pull request (link.go, openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 1 章).
type LinkApprover interface {
	PrepareLink(ctx context.Context, by actor.Actor, changeRef string) (readmodel.LinkPreview, error)
	ApproveLink(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview) (readmodel.SyncResult, error)
	DiscardLinkProposal(ctx context.Context, by actor.Actor, changeRef string) error
}

// Syncer is Options.Sync (*app.Sync).
type Syncer interface {
	PRSyncer
	PRStarter
	TheirsSyncer
	LinkApprover
}

// FastForwarder is Options.FastForward (*app.FastForward, fastforward.go).
type FastForwarder interface {
	PrepareFastForward(ctx context.Context, by actor.Actor, changeRef string) (readmodel.FFPreview, error)
	RunFastForward(ctx context.Context, by actor.Actor, p readmodel.FFPreview) (readmodel.FFResult, error)
}

// Cleaner is Options.Cleanup (*app.Cleanup): what is removed on this computer after a merge
// (merge_cleanup.go, #258).
type Cleaner interface {
	Prepare(ctx context.Context, by actor.Actor, pv readmodel.MergePreview) (*readmodel.CleanupPlan, error)
	Run(ctx context.Context, by actor.Actor) (readmodel.CleanupResult, error)
	// Left says that the TUI no longer has the repository's work tree open.
	Left()
	// PrepareRetry is what of a change's cleanup was left, by its signed approval, and
	// RetryCleanup tries that again, everything looked at again (X, dash_merged.go).
	PrepareRetry(ctx context.Context, by actor.Actor, change string) (readmodel.RetryPlan, error)
	RetryCleanup(ctx context.Context, by actor.Actor, plan readmodel.RetryPlan) (readmodel.CleanupResult, error)
}

// CrossRegistry reads and writes the cross-repo view's registration (cross_pick.go,
// cross_keys.go, cross_planned.go).
type CrossRegistry interface {
	Registration(ctx context.Context) (app.Registration, error)
	Candidates(ctx context.Context) (app.Candidates, error)
	Register(ctx context.Context, by actor.Actor, repos []app.RegisteredRepo) error
	Unregister(ctx context.Context, by actor.Actor, key string) error
	SetWorktrees(ctx context.Context, by actor.Actor, dir string) error
	CheckRepoWorktrees(ctx context.Context, by actor.Actor, key string, places []string) (app.PlaceCheck, error)
	SetRepoWorktrees(ctx context.Context, by actor.Actor, key string, places []string) error
}

// CrossReads reads the registered repositories and the pull requests (cross.go,
// cross_planned.go).
type CrossReads interface {
	Peek(ctx context.Context, name string) readmodel.CrossRepo
	Others(ctx context.Context) (readmodel.Others, error)
	OthersTryOrg(ctx context.Context) (readmodel.Others, error)
	Planned(ctx context.Context) (readmodel.StatusPlanned, error)
}

// CrossSyncer syncs the user's own pull requests (cross.go, cross_render.go).
type CrossSyncer interface {
	SyncOwn(ctx context.Context, by actor.Actor, force bool) (readmodel.CrossSync, error)
	SyncNotes() []readmodel.CrossSyncNote
	SyncProgress() (done, total int)
}

// CrossRepos is CrossOptions.Cross (*app.Cross).
type CrossRepos interface {
	CrossRegistry
	CrossReads
	CrossSyncer
}

// RepoRegistrar is the registration screen's GitHub tab and the fetch with ghq get
// (cross_register.go): wire.ReposServices.
type RepoRegistrar interface {
	Search(ctx context.Context, query string, withArchived bool) (readmodel.OwnerRepos, error)
	Look(ctx context.Context, ghs []string) ([]app.RepoLook, error)
	OwnerOf(ctx context.Context, dir string) string
	Unmovable() error
	RegisterRepos(ctx context.Context, adds []app.RepoAdd, leave bool) error
	SetFound(ctx context.Context, gh, path string, leave bool) error
	PlanGet(ctx context.Context, gh string) (app.RepoGet, error)
	Fetched(ctx context.Context, g app.RepoGet, runErr error) (string, error)
}

var (
	_ Threads       = (*app.Review)(nil)
	_ Reads         = (*app.Query)(nil)
	_ SeenMarker    = (*app.Review)(nil)
	_ Publisher     = (*app.Publish)(nil)
	_ Syncer        = (*app.Sync)(nil)
	_ FastForwarder = (*app.FastForward)(nil)
	_ Cleaner       = (*app.Cleanup)(nil)
	_ CrossRepos    = (*app.Cross)(nil)
	_ Groups        = (*app.Groups)(nil)
)
