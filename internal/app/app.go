// Package app holds the use cases (ADR 0005): every entry point (TUI, CLI, MCP) writes and
// reads the local review through Review and Query, with the writer the entry point decides
// (ADR 0101). The store, git and the clock are ports defined here; the wiring hands in the
// adapters.
//
// Where to begin (each file's first comment says the rest):
//   - approval_core.go: an approval's operations are signed and queued (queue), and made
//     outbox.Verified before they are sent (verify); webapprove.go and webprover.go: the
//     browser's approval, its challenge a part for each repository (ADR 0114).
//   - sender.go: what is approved is sent, by the table opHandlers of (kind of approval,
//     kind of operation); a kind not in the table is refused, not sent.
//   - sync.go, sync_plan.go: the sync, as a pure plan (planSync) and its writing (writeOps);
//     sync_link.go the link to a pull request, sync_pause.go the pause.
//   - agent.go: the agents' face, all that the CLI and the MCP server are given besides the
//     readers Status, ApprovalShow, ApprovalList and Events (archtest/agentface_test.go).
package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Clock is the time the use cases write.
type Clock interface{ Now() time.Time }

// SystemClock is the computer's clock.
type SystemClock struct{}

// Now is the time now.
func (SystemClock) Now() time.Time { return time.Now() }

// Git reads the repository (gitrepo.Repo).
type Git interface {
	CurrentBranch(ctx context.Context) (string, error)
	CheckBranch(ctx context.Context, name string) error
	BranchOID(ctx context.Context, name string) (string, error)
	DefaultRemote(ctx context.Context) (string, error)
	DefaultBranch(ctx context.Context, remote string) string
	// CheckBase refuses a base someone names in another case than its branch. MergeBase
	// may find that branch all the same (a base recorded so before is still read).
	CheckBase(ctx context.Context, remote, base string) error
	// MergeBase's error is a *review.NoMergeBaseError when there is none, and any other when
	// git failed.
	MergeBase(ctx context.Context, remote, base, headOID string) (string, error)
	Identity(ctx context.Context, remote string) (owner, name string)
	Diff(ctx context.Context, base, head string) ([]anchor.File, error)
	Commits(ctx context.Context, base, head string) ([]review.Commit, error)
	// FileSize and File read path in commit oid as git keeps it (the Markdown preview).
	FileSize(ctx context.Context, oid, path string) (int64, error)
	File(ctx context.Context, oid, path string, limit int) ([]byte, error)
	// Log is base..head with the parents and the Yugao-Thread trailers of each commit.
	Log(ctx context.Context, base, head string) ([]review.LogCommit, error)
	// LastTouched is the newest commit of base..head that changed each file, by its path as
	// git keeps it. It reads a limited number of commits: a file may be left out.
	LastTouched(ctx context.Context, base, head string) (map[string]review.Commit, error)
	// Blame is, for each line of path at head (the first at 0), the commit that put it
	// there, as far back as base (an older line has a commit not of base..head). To show
	// only.
	Blame(ctx context.Context, base, head, path string) ([]string, error)
	IsAncestor(ctx context.Context, a, b string) (bool, error)
	// Tips are the heads of the branches headOID's history has, the local ones and
	// remote's as last fetched (base_candidates.go). A name is not checked yet.
	Tips(ctx context.Context, remote, headOID string) ([]review.BranchTip, error)
	HasCommit(ctx context.Context, oid string) (bool, error)
	// ResolveCommit is the whole oid of a commit named by a whole oid or its start.
	ResolveCommit(ctx context.Context, rev string) (string, error)
	// Subjects are the subjects of the commits the repository has (a gone one is left out).
	Subjects(ctx context.Context, oids []string) (map[string]string, error)
	// Tree is what commit oid has under dir, from git's objects (the openspec tab): at
	// most depth levels down, limit entries (more: there were more).
	Tree(ctx context.Context, oid, dir string, depth, limit int) (entries []review.TreeEntry, more bool, err error)
	// TrackingOID is refs/remotes/<remote>/<branch> (refs/heads/<branch> in a bare
	// repository with no remote-tracking refs), and whether there is one.
	TrackingOID(ctx context.Context, remote, branch string) (string, bool, error)
}

// ReadStore runs read transactions on the local store (store.Store, and store.ReadOnly
// opened only to read): what it hands fn has no function that writes
// (openspec/changes/archive/2026-12-07-approval-show design.md 2 章).
type ReadStore interface {
	View(ctx context.Context, fn func(ReadTx) error) error
}

// Store runs transactions on the local store. Update holds the write lock for all of fn,
// so what fn reads stays true until it returns.
type Store interface {
	ReadStore
	Update(ctx context.Context, fn func(Tx) error) error
}

// ReadTx is the reading functions of a transaction (store.ReadTx). Missing rows are
// review.ErrNotFound.
type ReadTx interface {
	RepoMeta() (review.RepoMeta, bool, error)
	// EventEpoch is the store's epoch, made with it: 12 hexadecimal digits.
	EventEpoch() (string, error)

	Change(id review.ChangeID) (review.Change, error)
	LiveChangeByHead(branch string) (review.Change, bool, error) // one's own only
	// Other people's pull requests (openspec/changes/archive/2026-12-06-review-others design-theirs.md 1 章).
	LiveTheirs(number int) (review.Change, bool, error)
	OpenTheirsCount() (int, error)
	Changes() ([]review.Change, error)
	// ChangesByHead are the changes of the head branch, in any state and of either role:
	// the layers a change of that base may sit on (openspec/changes/archive/2026-12-25-stacked-prs design.md 2.1).
	ChangesByHead(branch string) ([]review.Change, error)
	FindIDs(prefix, suffix string) ([]string, error)

	Thread(id review.ThreadID) (review.Thread, error)
	Threads(changeID review.ChangeID) ([]review.Thread, error)
	// BodyTexts are the title and body the stored lines of the change's threads about them
	// are of (#253; false before its first such thread).
	BodyTexts(changeID review.ChangeID) (review.BodyTexts, bool, error)

	Comment(id review.CommentID) (review.Comment, error)
	Comments(threadID review.ThreadID) ([]review.Comment, error)
	CommentsOfChange(changeID review.ChangeID) ([]review.Comment, error)

	OpenRound(changeID review.ChangeID) (review.Round, bool, error)
	LastClosedRound(changeID review.ChangeID) (review.Round, bool, error)
	LastRequestedRound(changeID review.ChangeID) (review.Round, bool, error)

	Op(id string) (outbox.Op, error)
	OpsOfChange(changeID review.ChangeID) ([]outbox.Op, error)
	OpsOfApproval(approvalID string) ([]outbox.Op, error)
	OpsInState(states ...outbox.State) ([]outbox.Op, error)
	// OpStatesOfDone are the operations of every approval with one done and not settled
	// (Tx.SettleRevokes, #237), with only their id, approval, approval kind, seq, kind and
	// state (#231).
	OpStatesOfDone() ([]outbox.Op, error)
	// WebApproval is the passkey's result an approval in the browser was made with (false:
	// not made in the browser).
	WebApproval(approvalID string) (outbox.WebApproval, bool, error)
	FixLinks(threadID review.ThreadID) ([]review.FixLink, error)
	FixLinksOfChange(changeID review.ChangeID) ([]review.FixLink, error)
	// ThreadMarks are the marks of the change's threads (openspec/changes/archive/2026-12-17-tui-redesign
	// design-store.md 1 章), by thread.
	ThreadMarks(changeID review.ChangeID) (map[review.ThreadID]review.ThreadMark, error)
	// SeenHead is the head the user last opened the change's review screen on ("" for none).
	SeenHead(changeID review.ChangeID) (string, error)

	// The pull request's side (openspec/changes/archive/2026-12-04-review-response design.md 3.1).
	LiveChangesOfPR(number int) ([]review.Change, error)
	PRSnapshot(changeID review.ChangeID) (review.PRSnapshot, bool, error)
	// The pull request's artifacts as last copied, in the order of their numbers, and how
	// the last reading of them ended (false: never read; openspec/changes/archive/2026-12-25-pr-artifacts).
	Artifacts(changeID review.ChangeID) ([]review.Artifact, error)
	ArtifactRead(changeID review.ChangeID) (review.ArtifactReadState, bool, error)
	// ArtifactCounts counts the copies without reading their bodies: all of them, and those
	// that are not the viewer's (the account's database id) and were never handed.
	ArtifactCounts(changeID review.ChangeID, viewer int64) (total, notHanded int, err error)
	// ArtifactDrafts are the artifacts the change proposes to put on its pull request, in
	// the order of their names (design-write.md 3 章); CountArtifactDrafts how many.
	ArtifactDrafts(changeID review.ChangeID) ([]review.ArtifactDraft, error)
	CountArtifactDrafts(changeID review.ChangeID) (int, error)
	Backoff() (until time.Time, sec int, ok bool, err error)
	// Cleanups are the steps of change changeID's cleanup after its merge, and CleanupsToDo
	// those of every change pending or running (#258): how they went, never what they are
	// on (the signed payload of the merge says that).
	Cleanups(changeID review.ChangeID) ([]review.CleanupRow, error)
	CleanupsToDo() ([]review.CleanupRow, error)
	// CleanupsLeft are the steps on this computer kept or failed, of every change.
	CleanupsLeft() ([]review.CleanupRow, error)
	// PREdit is the proposal of rewriting the pull request's title and body (#166).
	PREdit(changeID review.ChangeID) (review.PREdit, bool, error)
	// LinkProposal is the change's proposal of linking it to the user's own pull request
	// (#169), approved or not; LiveLinkProposalsOfPR are the ones waiting for approval
	// (review.LinkProposal.Live) that point at the pull request. Not trusted.
	LinkProposal(changeID review.ChangeID) (review.LinkProposal, bool, error)
	LiveLinkProposalsOfPR(number int) ([]review.LinkProposal, error)
	// ReviewProposal is an agent's proposal of the kind and the way of sending the review
	// of another person's pull request (#168): only the screen's first choice. A row not of
	// a proposal's form is none.
	ReviewProposal(changeID review.ChangeID) (review.ReviewProposal, bool, error)
	// StackProposal is an agent's proposal of what becomes of GitHub's stack when the pull
	// request is made (#413): only what is in at first on the list of what to send. A row not
	// of a proposal's form is none.
	StackProposal(changeID review.ChangeID) (review.StackProposal, bool, error)
	// SendSeen is the record that the user saw item of the change (#419, send_seen.go): not
	// trusted, sendSeenOf checks it.
	SendSeen(changeID review.ChangeID, item review.SendItemName) (review.SendSeen, bool, error)
	// AutoLink is the record that the change was linked to the pull request of that node id
	// without asking, taken off or not, and AutoLinkUndone whether the user took that pull
	// request off any change (#419, auto_link.go). Not trusted: they guard nothing.
	AutoLink(changeID review.ChangeID, nodeID string) (review.AutoLink, bool, error)
	AutoLinkUndone(nodeID string) (bool, error)
	// AutoFollows are what yugao moved by itself to be as on GitHub, the newest first, at
	// most review.MaxAutoFollows (#419, auto_follow.go): only to show.
	AutoFollows(changeID review.ChangeID) ([]review.AutoFollow, error)
	// SeenFiles are the files of the change's diff the user marked seen (#432, file_seen.go):
	// the digest of each then (anchor.FileDigest), by anchor.PathKey. Not trusted: a bookmark,
	// which only the readings of the diff show.
	SeenFiles(changeID review.ChangeID) (map[[32]byte][32]byte, error)

	// The round trip after the pull request (design.md 3.2, 4 章).
	LiveReply(threadID review.ThreadID) (review.GHReply, bool, error)
	RepliesOfChange(changeID review.ChangeID) ([]review.GHReply, error)
	PostedReplyNodes(changeID review.ChangeID) (map[string]bool, error)
	Reply(id string) (review.GHReply, bool, error)
	// The line drafts an agent withdrew (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 3
	// 章): one, put back or not; a change's, all of them without their texts; and those not put
	// back, the newest first, at most limit, with how many there are. Not trusted: a row not
	// of its form is none.
	Withdrawn(replyID string) (review.WithdrawnDraft, bool, error)
	WithdrawnMarks(changeID review.ChangeID) ([]review.WithdrawnDraft, error)
	WithdrawnOfChange(changeID review.ChangeID, limit int) ([]review.WithdrawnDraft, int, error)
	// An agent's suggestion to withdraw a draft the user accepted (#318, openspec/changes/
	// archive/2026-12-24-withdraw-accepted design.md 3 章), by the draft's id: not trusted
	// either (standingSuggestion). The other two tell of a row of any form.
	Suggestion(replyID string) (review.WithdrawSuggestion, bool, error)
	HasSuggestionRow(replyID string) (has, kept bool, err error)
	HasWithdrawnRow(replyID string) (bool, error)

	// The threads' plans and the proposals' versions (openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 3・4・6 章): a thread's plan, a change's by thread, the largest version
	// a thread had of a kind (0: none; a reply sent too) and those it keeps, the oldest first.
	Plan(threadID review.ThreadID) (review.ThreadPlan, bool, error)
	PlansOfChange(changeID review.ChangeID) (map[review.ThreadID]review.ThreadPlan, error)
	LastVersion(threadID review.ThreadID, kind review.ProposalKind) (int, error)
	ProposalVersions(threadID review.ThreadID, kind review.ProposalKind) ([]review.ProposalVersion, error)

	// Messages are the change's conversation with the agent in the order said (after: only
	// those after the message of that id; review.ErrNoMessage when there is none of it).
	Messages(changeID review.ChangeID, after string) ([]review.Message, error)
	// Message is the message of that id, of whichever change (review.ErrNoMessage when there
	// is none that reads).
	Message(id string) (review.Message, error)
	// The same read from a position (rowid), for a wait that reads on though the message it
	// started after is removed (design-wait.md 2.4): the position of a message
	// (review.ErrNoMessage when there is none), the last message's position and id (0 and ""
	// for none; the id is the last of a writer shown says yes to), and the messages after a
	// position (all for 0).
	MessageRow(changeID review.ChangeID, id string) (int64, error)
	LastMessageRow(changeID review.ChangeID, shown func(actor.Actor, review.ThreadID) bool) (int64, string, error)
	MessagesAfterRow(changeID review.ChangeID, row int64) ([]review.Message, error)
	// ConversationMarks are the change's unread words of the agents, since when the user
	// waits for an answer and where the user read (openspec/changes/archive/2026-12-22-agent-watch
	// design-status.md 11.1).
	ConversationMarks(changeID review.ChangeID) (review.ConversationMarks, error)
	// UnreadByThread is how many of the unread words of the agents are on each thread (the
	// user's screens only; a thread named may not be the change's).
	UnreadByThread(changeID review.ChangeID) (map[review.ThreadID]int, error)
	// ThreadTalks are the talks with the agent of the change's threads, by thread (the says,
	// the open requests that name a thread, the fixes' times; talkOf makes
	// each of its thread's kind (review.ThreadTalk.OfKind),
	// openspec/changes/archive/2026-12-22-review-layout design-local.md 6 章).
	ThreadTalks(changeID review.ChangeID) (map[review.ThreadID]review.ThreadTalk, error)

	// What the user asked the agents (openspec/changes/archive/2026-12-17-tui-redesign design-store.md 4 章):
	// one (review.ErrNoRequest when there is none), a change's or all ("") in the order
	// asked, and the request a reply draft is tied to ("" for none).
	Request(id string) (review.Request, error)
	Requests(changeID review.ChangeID) ([]review.Request, error)
	ReplyRequest(replyID string) (string, error)

	// The agent's proposals of reviewers (openspec/changes/archive/2026-12-05-request-reviewers design.md 6
	// 章): as stored, checked by the caller (review.FilterReviewers) before use.
	ProposedReviewers(id review.ChangeID) (names []string, unread bool, err error)

	// An agent's groups of approvals (#213): a group (false when there is none), its
	// items, the items of a change that wait in a group not discarded (the newest group's
	// first), and how many groups are live. A row not of its form is left out.
	Group(id review.GroupID) (review.Group, bool, error)
	GroupItems(id review.GroupID) ([]review.GroupItem, error)
	LiveGroupItemsFor(id review.ChangeID) ([]review.GroupItem, error)
	CountLiveGroups() (int, error)
	// ListedGroups are the groups the list of approvals shows, the newest first (the web's
	// sections, #213 stage 4).
	ListedGroups() ([]review.GroupID, error)
}

// Tx is one write transaction (store.Tx): the reading functions and the writing ones.
type Tx interface {
	ReadTx

	InitRepoMeta(m review.RepoMeta) error

	InsertChange(c review.Change) error
	InsertTheirs(c review.Change) error                                          // with its link's signature
	UpdateChange(c review.Change) error                                          // not the title and description
	SetDescription(id review.ChangeID, title, body *string, now time.Time) error // each only when given
	SetHeadRepo(id review.ChangeID, repo string) error                           // another person's only
	SetChangeLane(id review.ChangeID, lane review.Lane) error                    // review.ErrBadLane when not of its form
	// SetRefs writes the references from cur (as read) to next, only while still cur
	// (review.ErrRefsChanged when not).
	SetRefs(id review.ChangeID, cur, next review.Refs) error
	SetChangeHead(m review.HeadMove, now time.Time) (bool, error)
	// SetChangeUnder writes the lower layer's head last seen in the change's history, only
	// while the change's head is still head; SetChangeStack GitHub's stack as a sync read it
	// (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1).
	SetChangeUnder(id review.ChangeID, head, under string) (bool, error)
	// SetUnderRewritten writes whether the lower layer's history has the recorded lower
	// head under no more, only while the change still records under.
	SetUnderRewritten(id review.ChangeID, under string, rewritten bool) error
	SetChangeStack(id review.ChangeID, s review.StackRef) error

	InsertThread(th review.Thread) error
	UpdateThread(th review.Thread) error
	// MoveBodyThread and PutBodyTexts write, together, where the threads about the title and
	// body point on the texts now, and those texts (moveBodyThreads).
	MoveBodyThread(id review.ThreadID, p review.BodyPlace) error
	PutBodyTexts(changeID review.ChangeID, t review.BodyTexts, now time.Time) error
	DeleteThread(id review.ThreadID) error
	// PutSeen records that the user opened the thread; PutTouched that its commits were
	// checked up to checked, touched ("" keeps it) the newest that changed its lines.
	PutSeen(id review.ThreadID, at time.Time) error
	PutTouched(id review.ThreadID, touched, checked string) error
	// PutSeenHead records the head the user opened the change's review screen on.
	PutSeenHead(id review.ChangeID, oid string) error

	InsertComment(c review.Comment) error
	UpdateComment(c review.Comment) error
	DeleteComment(id review.CommentID) error

	InsertRound(r review.Round) error
	UpdateRound(r review.Round) error

	InsertOp(o outbox.Op) error
	UpdateOp(o outbox.Op) error // the state, verify, tries, first sent and result
	// SettleRevokes marks approvals whose every operation is finished and whose revocations
	// are made: OpStatesOfDone does not read them again (#237).
	SettleRevokes(approvalIDs ...string) error
	// UseProposals empties change id's proposals of reviewers when one of them was asked, by
	// the review request of a layer (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4.3).
	UseProposals(id review.ChangeID, asked []string) error
	// InsertWebApproval keeps the passkey's result of an approval in the browser.
	InsertWebApproval(w outbox.WebApproval) error
	SetPublished(p review.PRCreated, now time.Time) error
	InsertFixLink(l review.FixLink) error // a link of the same thread and commit stays as it is
	DeleteFixLink(threadID review.ThreadID, oid string) error
	SetFixLinkLost(threadID review.ThreadID, oid string, lost bool) error

	// Only the sync writes the rows of origin github.
	InsertGHThread(th review.Thread) error
	UpdateGHThread(th review.Thread) error
	InsertGHComment(c review.Comment) error
	UpdateGHComment(c review.Comment) error
	SetPRLink(l review.SignedPRLink, now time.Time) error
	SetPRLinkSig(changeID review.ChangeID, sig string) error
	PutPRSnapshot(s review.PRSnapshot) error
	// PutArtifacts writes a reading of the artifacts: its result always, the copies when it
	// succeeded (keeping what was handed), the deletions when it saw them all.
	PutArtifacts(changeID review.ChangeID, read review.ArtifactsRead, viewer int64, at time.Time) error
	// PutArtifactCopy writes the copy of the one artifact the user put (artifact_send.go).
	PutArtifactCopy(changeID review.ChangeID, a review.Artifact) error
	// SetArtifactHanded records the user's handing of an artifact to the agent (mark "":
	// takes it away).
	SetArtifactHanded(changeID review.ChangeID, ghID int64, mark string, at time.Time) error
	// PutArtifactDraft writes a proposal in the place of the one of its name;
	// DeleteArtifactDraft takes one away (none: review.ErrNotFound).
	PutArtifactDraft(d review.ArtifactDraft) error
	DeleteArtifactDraft(changeID review.ChangeID, name string) error
	PutPREdit(e review.PREdit) error
	DeletePREdit(changeID review.ChangeID) error
	// The link proposal (#169): put while not approved, approved once, deleted only while
	// not approved.
	PutLinkProposal(p review.LinkProposal) error
	ApproveLinkProposal(changeID review.ChangeID, approvalID string, by actor.Actor, at time.Time, fingerprint string) error
	DeleteLinkProposal(changeID review.ChangeID) error
	// The review's proposal (#168): replaced when put again; deleting none is nothing.
	PutReviewProposal(p review.ReviewProposal) error
	DeleteReviewProposal(changeID review.ChangeID) error
	// The stack's proposal (#413): replaced when put again; taking away none is nothing. The
	// link of the change to a pull request (SetPublished, SetPRLink) takes it away too.
	PutStackProposal(p review.StackProposal) error
	ClearStackProposal(changeID review.ChangeID, now time.Time) error
	// The record of what the user saw: one an item, replaced; deleting none is nothing.
	PutSendSeen(s review.SendSeen) error
	DeleteSendSeen(changeID review.ChangeID, item review.SendItemName) error
	// PutAutoLink records a link made without asking, ForgetAutoLinks takes away what is
	// recorded of a pull request (the user linked it), and UnlinkPR takes such a link off,
	// with all that was copied of and made for the pull request.
	PutAutoLink(a review.AutoLink) error
	ForgetAutoLinks(nodeID string) error
	UnlinkPR(a review.AutoLink, now time.Time) error
	// AddAutoFollow records f, and drops the change's oldest past review.MaxAutoFollows.
	AddAutoFollow(f review.AutoFollow) error
	// PutSeenFile marks a file seen, in the place of the mark it has; DeleteSeenFile takes the
	// mark off (none: nothing).
	PutSeenFile(changeID review.ChangeID, pathKey, digest [32]byte) error
	DeleteSeenFile(changeID review.ChangeID, pathKey [32]byte) error
	SetBackoff(until time.Time, sec int) error
	ClearBackoff() error

	SetThreadChoices(th review.Thread) error // resolve_on_send and hold of a GitHub thread
	InsertReply(r review.GHReply) error
	UpdateReply(r review.GHReply) error
	DeleteReply(id string) error
	// An agent's withdrawn draft kept, marked put back by the user (once), and put among the
	// drafts again as it was.
	PutWithdrawn(w review.WithdrawnDraft) error
	MarkRestored(replyID string, at time.Time) error
	PutBackReply(w review.WithdrawnDraft) error
	// An agent's suggestion kept (one a draft), and the user's answer to it (once).
	PutSuggestion(s review.WithdrawSuggestion) error
	DecideSuggestion(replyID string, d review.SuggestionDecision, at time.Time) error
	// A thread's plan put, written over and removed, and a version of a proposal kept (the
	// oldest past review.MaxProposalVersions go).
	InsertPlan(p review.ThreadPlan) error
	UpdatePlan(p review.ThreadPlan) error
	DeletePlan(threadID review.ThreadID) error
	KeepVersion(v review.ProposalVersion) error
	// InsertMessage adds a message to the conversation (the oldest an agent said goes past
	// the limit; review.ErrTooManyMessages when none can).
	InsertMessage(m review.Message) error
	// ReadConversation moves where the user read the change's conversation forward to upTo,
	// writing only then (false when it was there or later already, design-status.md 11.2).
	ReadConversation(changeID review.ChangeID, upTo time.Time) (bool, error)
	// The requests' writes: each move is a conditional update, false when the request was
	// not in the state expected (taken by another agent, canceled, ended).
	InsertRequest(r review.Request) error
	// AddRequestThreads gives a queued request of yugao's own (actor.UserAuto) the threads
	// ths (all it has then): false when it is not queued, or not yugao's.
	AddRequestThreads(id string, ths []review.ThreadID, now time.Time) (bool, error)
	TakeRequest(id string, by actor.Actor, now time.Time) (bool, error)
	FinishRequest(id string, by actor.Actor, state review.RequestState, note, resultOID string, now time.Time) (bool, error)
	// ReleaseRequest puts a request taken by `by` back in the queue (false when it is not
	// taken by by, or something was tied to it since it was taken).
	ReleaseRequest(id string, by actor.Actor, note string, now time.Time) (bool, error)
	// The fixes' (@f): the worktree made, the commit accepted, the worktree thrown away.
	SetRequestWorktree(id, path string) error
	AcceptFix(id, oid string, now time.Time) (bool, error)
	FixPushed(id, oid string, now time.Time) error
	DropFixWorktree(changeID review.ChangeID, path string, now time.Time) error
	CancelRequest(id string, now time.Time) (bool, error)
	TouchRequest(id string, by actor.Actor, now time.Time) error
	SetReplyRequest(replyID, requestID string) error
	ShowGitHubComments(threadID review.ThreadID, ids []review.CommentID) error
	PostReply(p review.PostedReply, now time.Time) (bool, error)
	SetReplyPending(id string, s review.PendingState, now time.Time) error
	AddPostedComment(c review.Comment) error

	SetProposedReviewers(id review.ChangeID, names []string, now time.Time) error

	// AddEvent writes an event for the tools outside (#197, events.go): in the transaction
	// of the move it tells, so that a move rolled back leaves none.
	AddEvent(e review.Event) error
	// The cleanup after a merge (#258): a step written, taken by one process at a time
	// (false: another has it, or it is done), and ended by the one that took it.
	PutCleanup(r review.CleanupRow) error
	TakeCleanup(changeID review.ChangeID, approvalID string, step review.CleanupStep, owner string, now, lease time.Time) (bool, error)
	EndCleanup(r review.CleanupRow, owner string) (bool, error)
	// RetakeCleanup is TakeCleanup of a step kept or failed too: the user's word only.
	RetakeCleanup(changeID review.ChangeID, approvalID string, step review.CleanupStep, owner string, now, lease time.Time) (bool, error)

	// An agent's groups of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups
	// design-store.md 1 章): written whole when made; the user excludes, restores,
	// discards and approves items, each adding one to the group's rev (BumpGroupRev);
	// ReapproveGroupItem points an approved item at a screen's approval made again alone;
	// PruneGroups deletes the old ones.
	InsertGroup(g review.Group, items []review.GroupItem) error
	SetGroupItemsExcluded(id review.GroupID, ns []int, by actor.Actor, at time.Time, on bool) error
	DiscardGroup(id review.GroupID, by actor.Actor, at time.Time) error
	BumpGroupRev(id review.GroupID) error
	MarkGroupItemsApproved(id review.GroupID, ns []int, approvalIDs []string, at time.Time) error
	ReapproveGroupItem(id review.ChangeID, kind, approvalID string) error
	PruneGroups(now time.Time) (int, error)
}

// InputError is an input that is wrong, with the name of its field ("title", "body",
// "head", "path", "line", "change", "thread", …): the entry point words it its own way
// (--title, the MCP argument's name).
type InputError struct {
	Field string
	Err   error
}

func (e *InputError) Error() string { return e.Err.Error() }
func (e *InputError) Unwrap() error { return e.Err }

// Localize writes the error in l (the wrapped error's words).
func (e *InputError) Localize(l i18n.Lang) string { return i18n.Message(l, e.Err) }

func inputErr(field string, err error) error { return &InputError{Field: field, Err: err} }

// ExistsError is why a review is not started: the head branch has a live one, ID.
type ExistsError struct{ ID string }

func (e *ExistsError) Error() string { return e.Localize(i18n.Default()) }
func (e *ExistsError) Unwrap() error { return review.ErrChangeExists }

// Localize writes the error in l.
func (e *ExistsError) Localize(l i18n.Lang) string {
	return fmt.Sprintf("%s (%s)", i18n.Message(l, review.ErrChangeExists), e.ID)
}

var (
	ErrChangeNotFound  = i18n.Errorf(tChangeNotFound)
	ErrThreadNotFound  = i18n.Errorf(tThreadNotFound)
	ErrCommentNotFound = i18n.Errorf(tCommentNotFound)
	ErrAmbiguous       = i18n.Errorf(tAmbiguous)
	ErrHeadMoved       = i18n.Errorf(tHeadMoved)
)

// deps are what the use cases and the queries share.
type deps struct {
	store Store
	git   Git
	clock Clock
	rand  io.Reader
}

// Review is the use cases that write.
type Review struct {
	deps
	// verify checks the PR links' signatures (closing a published change whose link does
	// not check out, design.md 4.1). Never nil: NoLinkKey when there is no key.
	verify LinkVerifier
	// prRefs removes the refs of another person's pull request when its change is closed
	// (nil: they stay until the sync's next look).
	prRefs interface {
		DropPRRefs(ctx context.Context, number int) error
	}
	// prLock is the send lock, held while the refs are removed: a fetch of the pull
	// request (which holds it too) does not run meanwhile (#43). Set with prRefs.
	prLock SendLock
	// fix makes and checks the fixes' worktrees (@f; nil: a fix is refused).
	fix FixGit
	// groups makes an agent's groups of approvals (#213; nil: refused).
	groups *Groups
	// noArtifacts: the settings turn the artifacts off (WithoutArtifacts): no proposal of
	// one is taken.
	noArtifacts bool
	// seen signs what the user saw of what is to be sent, and pushRuns reads what runs on a
	// push for it (WithSendSeen; nil: nothing is recorded).
	seen     SeenSigner
	pushRuns PushRunsReader
}

// WithPRRefs makes closing another person's pull request remove its refs with g, holding
// lock (the send lock, required).
func (r *Review) WithPRRefs(g interface {
	DropPRRefs(ctx context.Context, number int) error
}, lock SendLock) *Review {
	mustHave("WithPRRefs", "the send lock", lock)
	r.prRefs, r.prLock = g, lock
	return r
}

// Query is the use cases that read.
type Query struct {
	deps
	verify LinkVerifier // checks the PR links' signatures (never nil: NoLinkKey when there is no key)
	// sendMode is the settings' [review] send, shown to the agents as pr.send_mode
	// (openspec/changes/archive/2026-12-06-review-others design-pending.md 1 章).
	sendMode string
	// waitPoll is how often Wait looks (New: a second).
	waitPoll time.Duration
	// diffs keeps the last diff DiffRange read from git (nil: none is kept).
	diffs *diffMemo
	// touchedWait is the longest DiffRange waits for the files' commits (0: touchedWaitMax).
	touchedWait time.Duration
	// marks keeps what StackMarks and the diff from the trunk last read from git (nil:
	// nothing is kept).
	marks *marksMemo
	// pushes keeps the commits of the pushes the rounds read (nil: none are kept).
	pushes *pushMemo
	// watch keeps who waits (WithWatch; nil: nothing is written), watchLane the MCP
	// server's lane written with it.
	watch     WatchLog
	watchLane review.Lane
	// noArtifacts: the settings turn the artifacts off (WithoutArtifacts): none is shown.
	noArtifacts bool
}

// WithSendMode makes get_review show how the user's approval sends the replies at first.
func (q *Query) WithSendMode(mode string) *Query {
	q.sendMode = sendModeOf(mode)
	return q
}

// New makes the use cases on store and git, checking the PR links' signatures with verify
// (required: NoLinkKey when there is no key, and then no link checks out).
func New(store Store, git Git, clock Clock, verify LinkVerifier) (*Review, *Query) {
	mustHave("New", "the link verifier", verify)
	d := newDeps(store, git, clock)
	return &Review{deps: d, verify: verify}, &Query{deps: d, verify: verify, waitPoll: time.Second, diffs: &diffMemo{},
		marks: &marksMemo{}, pushes: &pushMemo{}}
}

func newDeps(store Store, git Git, clock Clock) deps {
	return deps{store: store, git: git, clock: clock, rand: rand.Reader}
}

// mustHave stops at a dependency the safety rests on that was not given (a wiring
// mistake): without it a check would be skipped silently (#130). A nil pointer (map,
// func, ...) held by the interface is not given either (#128): its methods would fail
// only when the check is reached.
func mustHave(fn, what string, v any) {
	if v == nil {
		panic("app." + fn + ": " + what + " is nil")
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface, reflect.UnsafePointer:
		if rv.IsNil() {
			panic("app." + fn + ": " + what + " is a nil " + rv.Type().String())
		}
	}
}

func (d *deps) now() time.Time { return d.clock.Now().UTC() }

// crockford is the alphabet of ULIDs.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// newID is prefix and a ULID: 48 bits of the time in milliseconds, 80 random bits.
func (d *deps) newID(prefix string) (string, error) {
	var b [16]byte
	ms := uint64(d.clock.Now().UnixMilli())
	for i := 0; i < 6; i++ {
		b[i] = byte(ms >> (8 * (5 - i)))
	}
	if _, err := io.ReadFull(d.rand, b[6:]); err != nil {
		return "", err
	}
	return prefix + encodeULID(b), nil
}

// encodeULID is the 128 bits b written as a ULID's 26 characters.
func encodeULID(b [16]byte) string {
	hi, lo := uint64(0), uint64(0)
	for i := 0; i < 8; i++ {
		hi = hi<<8 | uint64(b[i])
		lo = lo<<8 | uint64(b[8+i])
	}
	out := make([]byte, 26)
	// 26 characters of 5 bits are 130 bits: the 128 bits with 2 zero bits on top.
	for i := 0; i < 26; i++ {
		shift := uint(125 - 5*i)
		var v uint64
		switch {
		case shift >= 64:
			v = hi >> (shift - 64)
		case shift == 0:
			v = lo
		default:
			v = lo>>shift | hi<<(64-shift)
		}
		out[i] = crockford[v&31]
	}
	return string(out)
}

// idGen makes a new id with a prefix (deps.newID).
type idGen = func(prefix string) (string, error)

// newChangeID, newThreadID and newCommentID are a new id of their kind from gen, checked
// as every id of the type is (review.ParseChangeID, …).
func newChangeID(gen idGen) (review.ChangeID, error) {
	s, err := gen(review.PrefixChange)
	if err != nil {
		return "", err
	}
	return review.ParseChangeID(s)
}

func newThreadID(gen idGen) (review.ThreadID, error) {
	s, err := gen(review.PrefixThread)
	if err != nil {
		return "", err
	}
	return review.ParseThreadID(s)
}

func newCommentID(gen idGen) (review.CommentID, error) {
	s, err := gen(review.PrefixComment)
	if err != nil {
		return "", err
	}
	return review.ParseCommentID(s)
}

// storedChange and storedThread are the change and the thread an approved operation or
// its payload names (kept as text in the outbox): one not of an id's form names nothing,
// as no row of the store has it (review.ErrNotFound).
func storedChange(s string) (review.ChangeID, error) {
	id, err := review.ParseChangeID(s)
	if err != nil {
		return "", review.ErrNotFound
	}
	return id, nil
}

func storedThread(s string) (review.ThreadID, error) {
	id, err := review.ParseThreadID(s)
	if err != nil {
		return "", review.ErrNotFound
	}
	return id, nil
}

// storedThreadOf is the thread s names (storedThread), read in tx.
func storedThreadOf(tx ReadTx, s string) (review.Thread, error) {
	id, err := storedThread(s)
	if err != nil {
		return review.Thread{}, err
	}
	return tx.Thread(id)
}

func (d *deps) newChangeID() (review.ChangeID, error)   { return newChangeID(d.newID) }
func (d *deps) newThreadID() (review.ThreadID, error)   { return newThreadID(d.newID) }
func (d *deps) newCommentID() (review.CommentID, error) { return newCommentID(d.newID) }

// resolveID finds the id that ref names: a whole id with prefix, or its last 6
// characters when only one id ends in them. The id becomes its type through parse (the
// entry points' refs and the ids found in the store both pass it).
func resolveID[T ~string](tx ReadTx, prefix, ref string, notFound error, parse func(string) (T, error)) (T, error) {
	switch {
	case review.ValidID(prefix, ref):
		return parse(ref)
	case review.ValidSuffix(ref):
		ids, err := tx.FindIDs(prefix, ref)
		if err != nil {
			return "", err
		}
		switch len(ids) {
		case 0:
			return "", notFound
		case 1:
			return parse(ids[0])
		}
		return "", ErrAmbiguous
	}
	return "", notFound
}

// changeRef finds the change ref names, or the live change of the current branch when
// ref is "". It reads git outside any transaction.
func (d *deps) changeID(ctx context.Context, ref string) (review.ChangeID, error) {
	return changeIDOf(ctx, d.store, d.git, ref)
}

// changeIDOf is changeID on st and git (reading only).
func changeIDOf(ctx context.Context, st ReadStore, git Git, ref string) (review.ChangeID, error) {
	if n, ok := strings.CutPrefix(ref, "pr:"); ok {
		// Another person's pull request by its number: its open change
		// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3).
		num, err := strconv.Atoi(n)
		if err != nil || !review.ValidPRNumber(num) || n != strconv.Itoa(num) {
			return "", inputErr("change", review.ErrBadPRNumber)
		}
		var id review.ChangeID
		err = st.View(ctx, func(tx ReadTx) error {
			c, ok, err := tx.LiveTheirs(num)
			if err != nil {
				return err
			}
			if !ok {
				return inputErr("change", ErrChangeNotFound)
			}
			id = c.ID
			return nil
		})
		return id, err
	}
	if ref != "" {
		var id review.ChangeID
		err := st.View(ctx, func(tx ReadTx) error {
			var err error
			id, err = resolveID(tx, review.PrefixChange, ref, ErrChangeNotFound, review.ParseChangeID)
			if errors.Is(err, ErrChangeNotFound) && !review.ValidID(review.PrefixChange, ref) {
				// A branch's name: its open or published change (design.md 4.6).
				c, ok, err := tx.LiveChangeByHead(ref)
				if err != nil {
					return err
				}
				if !ok {
					return ErrChangeNotFound
				}
				id = c.ID
				return nil
			}
			if err != nil {
				return err
			}
			_, err = tx.Change(id)
			return err
		})
		if errors.Is(err, review.ErrNotFound) || errors.Is(err, ErrChangeNotFound) {
			return "", inputErr("change", ErrChangeNotFound)
		}
		if errors.Is(err, ErrAmbiguous) {
			return "", inputErr("change", err)
		}
		return id, err
	}
	branch, err := git.CurrentBranch(ctx)
	if err != nil {
		return "", inputErr("change", err)
	}
	var id review.ChangeID
	err = st.View(ctx, func(tx ReadTx) error {
		c, ok, err := tx.LiveChangeByHead(branch)
		if err != nil {
			return err
		}
		if !ok {
			return inputErr("change", i18n.Errorf(tNoBranchReview, branch))
		}
		id = c.ID
		return nil
	})
	return id, err
}

// threadID finds the thread ref names.
func threadID(tx ReadTx, ref string) (review.ThreadID, error) {
	id, err := resolveID(tx, review.PrefixThread, ref, ErrThreadNotFound, review.ParseThreadID)
	if err != nil {
		return "", inputErr("thread", err)
	}
	return id, nil
}

// loadThread is the thread ref names, with its change.
func loadThread(tx ReadTx, ref string) (review.Thread, review.Change, error) {
	id, err := threadID(tx, ref)
	if err != nil {
		return review.Thread{}, review.Change{}, err
	}
	th, err := tx.Thread(id)
	if errors.Is(err, review.ErrNotFound) {
		return th, review.Change{}, inputErr("thread", ErrThreadNotFound)
	}
	if err != nil {
		return th, review.Change{}, err
	}
	c, err := tx.Change(th.ChangeID)
	return th, c, err
}
