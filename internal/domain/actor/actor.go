// Package actor is who writes: the entry point decides it (ADR 0101). The TUI writes as the
// user (user:tui), the browser approval as the user too (user:web, ADR 0112: the approvals
// and their preparation only), the CLI always as an agent (agent:cli), the MCP server as an
// agent named after its client (agent:mcp:<name>). No argument, body or environment variable changes it:
// the use cases take an Actor from the entry point, never from the input.
//
// Can is the table of what each kind of writer may do. The use cases check it first.
package actor

import (
	"strings"

	"github.com/amasok/yugao/internal/i18n"
)

// Actor is a writer as it is recorded ("user:tui", "agent:cli", "agent:mcp:<name>",
// "github:<login>").
type Actor string

const (
	// UserTUI is the user, writing in the TUI. Only the TUI may use it.
	UserTUI Actor = "user:tui"
	// UserWeb is the user, approving in the browser with a passkey (`yugao web`, ADR 0112).
	// Only internal/webui may use it, and it may do only webOps.
	UserWeb Actor = "user:web"
	// UserChrome is the user, asking the agent from the Chrome extension
	// (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.4). Only internal/chromehost may use it, and it
	// may do only chromeOps.
	UserChrome Actor = "user:chrome"
	// AgentCLI is an agent (or a script) writing through the CLI.
	AgentCLI Actor = "agent:cli"
	// UserAuto is yugao itself, asking an agent for reply drafts because the user's setting
	// [agent] auto_request says so (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md
	// 2.3). It is not the user: IsUser is false, and it may do OpAutoRequest only. Only
	// internal/app writes as it, after a sync; no entry point does.
	UserAuto Actor = "user:auto"
)

const (
	mcpPrefix    = "agent:mcp:"
	githubPrefix = "github:"
	// MaxNameLen is the longest MCP client name kept in agent:mcp:<name>.
	MaxNameLen = 64
)

// AgentMCP is an agent writing through the MCP server, named after the client's name
// (clientInfo.name of initialize), cleaned by CleanName.
func AgentMCP(clientName string) Actor { return Actor(mcpPrefix + CleanName(clientName)) }

// CleanName keeps only [A-Za-z0-9._-] of name, at most MaxNameLen characters, and is
// "unknown" when nothing is left. Control characters, spaces, ':' and every character
// outside ASCII are dropped, so a name can never read as another kind of writer.
func CleanName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if b.Len() >= MaxNameLen {
			break
		}
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

// Kind is the kind of a writer.
type Kind string

const (
	KindUser   Kind = "user"
	KindAgent  Kind = "agent"
	KindGitHub Kind = "github"
	// KindAuto is yugao asking by the user's setting (UserAuto only).
	KindAuto Kind = "auto"
	// KindUnknown is a value that is none of the known forms (never written by yugao).
	KindUnknown Kind = "unknown"
)

// Kind is the kind of a: user only for exactly UserTUI, UserWeb or UserChrome.
func (a Actor) Kind() Kind {
	s := string(a)
	switch {
	case a == UserTUI, a == UserWeb, a == UserChrome:
		return KindUser
	case a == UserAuto:
		return KindAuto
	case a == AgentCLI:
		return KindAgent
	case strings.HasPrefix(s, mcpPrefix) && len(s) > len(mcpPrefix) && CleanName(s[len(mcpPrefix):]) == s[len(mcpPrefix):]:
		return KindAgent
	case strings.HasPrefix(s, githubPrefix) && len(s) > len(githubPrefix):
		return KindGitHub
	}
	return KindUnknown
}

// IsUser reports whether a is the user (user:tui, user:web or user:chrome). It is a writer's
// kind, for reading records; what user:web and user:chrome may do is Can's (webOps,
// chromeOps), not this.
func (a Actor) IsUser() bool { return a.Kind() == KindUser }

// IsChrome reports whether a is the user writing from the Chrome extension, for the entry
// points that show who wrote (they may not name UserChrome: archtest).
func (a Actor) IsChrome() bool { return a == UserChrome }

// IsAgent reports whether a is an agent (agent:cli or agent:mcp:<name>).
func (a Actor) IsAgent() bool { return a.Kind() == KindAgent }

// Op is an operation whose writer Can decides.
type Op string

const (
	OpStartReview       Op = "start_review"
	OpUpdateDescription Op = "update_description"
	OpComment           Op = "comment" // a new thread or a reply
	OpEditDraft         Op = "edit_draft"
	OpDeleteDraft       Op = "delete_draft"
	OpMarkAddressed     Op = "mark_addressed"
	OpHandOff           Op = "hand_off"
	OpTakeBack          Op = "take_back"
	OpRequestReview     Op = "request_review"
	OpResolve           Op = "resolve"
	OpReopen            Op = "reopen"
	OpClose             Op = "close"
	// OpPrepare makes a confirmation screen of any kind, reading what it shows (the head and
	// the pull request again): the user only, in the TUI and the browser. Nothing is approved.
	OpPrepare Op = "prepare"
	// OpApprove, OpApproveRespond, OpApproveMerge, OpApproveReview, OpApproveEdit and
	// OpApproveLink are the approval of a screen of their kind, whoever of the user's writes:
	// what an operation queued may be approved by, and what the browser does with its
	// passkey's proof (app's ApproveVerified). A use case that approves with no proof checks
	// OpApproveInTUI (OpApproveLinkInTUI) instead, and what is no approval has its own
	// operation: user:web may do these. OpApprove is the publishing of a pull request.
	OpApprove Op = "approve"
	// OpApproveInTUI approves a screen of any kind with no passkey's proof: the TUI's user
	// only. The browser is refused with ErrWebApproveNeedsProof. OpApproveLinkInTUI is the
	// same of link_pr's screen alone, refused as every operation of the TUI's.
	OpApproveInTUI     Op = "approve_in_tui"
	OpApproveLinkInTUI Op = "approve_link_in_tui"
	// OpLookupReviewer looks up a name typed on a confirmation screen: the TUI's user only,
	// as choosing what to send is.
	OpLookupReviewer Op = "lookup_reviewer"
	// OpRetry sends the failed operations of an approval again, and OpDiscardApproval drops
	// the held and failed ones: the TUI's user only.
	OpRetry           Op = "retry"
	OpDiscardApproval Op = "discard_approval"
	// OpDiscardLink takes away an agent's proposal to link a change (OpProposeLink): the
	// TUI's user only (ADR 0112 の 2).
	OpDiscardLink Op = "discard_link"
	// OpCleanup shows and does the cleanup on this computer after a merge (#258): the user
	// only, in the TUI and the browser. It approves nothing: what is done is only what an
	// approval signed.
	OpCleanup Op = "cleanup"
	// OpRefresh reads the head again and moves the threads and their fix commits to it.
	OpRefresh Op = "refresh"
	// OpSyncPR reads the pull request on GitHub and copies it because the writer asks for it
	// (openspec/changes/archive/2026-12-04-review-response design.md 2.1): the TUI and the MCP server, not
	// the CLI (which runs inside the sandbox, without a token), nor the browser.
	OpSyncPR Op = "sync_pr"
	// OpSync is the same reading as a part of an approval (the change link_pr has just
	// linked): the browser's too.
	OpSync Op = "sync"
	// OpLinkPR links a change to a pull request made outside yugao (design.md 2.5).
	OpLinkPR Op = "link_pr"
	// OpMarkSeen marks the GitHub comments of a thread seen (design.md 5.2: the user opened
	// it).
	OpMarkSeen Op = "mark_seen"
	// OpFastForward moves the local branch forward to GitHub's (design.md 5.7).
	OpFastForward Op = "fast_forward"
	// OpDraftReply writes a reply to a GitHub thread to send later (design.md 4.4): both,
	// but an agent may not replace the user's.
	OpDraftReply Op = "draft_reply"
	// OpPickReply is the user's choices of what reaches GitHub: putting a reply in what to
	// send, resolving on sending, holding a thread from the agent, removing a reply.
	OpPickReply Op = "pick_reply"
	// OpApproveRespond approves sending replies, comments, resolves and review requests to
	// GitHub (openspec/changes/archive/2026-12-04-review-response design.md 5.4, 6 章).
	OpApproveRespond Op = "approve_respond"
	// OpApproveMerge approves merging the pull request (openspec/changes/archive/2026-12-04-review-response
	// design.md 5.5, 6.6).
	OpApproveMerge Op = "approve_merge"
	// OpRegisterRepo registers or unregisters a repository of a folder for the cross-repo
	// view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 3.3): the TUI's a and x only.
	OpRegisterRepo Op = "register_repo"
	// OpProposeReviewers puts the names an agent proposes to ask to review on a change
	// (openspec/changes/archive/2026-12-05-request-reviewers design.md 7 章): nothing is sent; the user picks
	// on the confirmation screen.
	OpProposeReviewers Op = "propose_reviewers"
	// OpApproveReview approves sending the review of another person's pull request
	// (openspec/changes/archive/2026-12-06-review-others design-review.md 2・3 章): the user only, who also
	// chooses its kind (comment, approve, request changes).
	OpApproveReview Op = "approve_review"
	// OpApproveEdit approves rewriting a pull request's title and body after it is opened
	// (#166, openspec/changes/archive/2026-12-15-pr-edit design.md 4.1・5.1): the user only (the TUI and the
	// browser). An agent only puts the proposal (OpUpdateDescription).
	OpApproveEdit Op = "approve_edit"
	// OpApproveArtifact approves putting an artifact on one's own pull request (#387,
	// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 5 章): the TUI's user only, neither the
	// browser nor a group. An agent only puts the proposal (OpProposeArtifact).
	OpApproveArtifact Op = "approve_artifact"
	// OpProposeLink puts an agent's proposal to link a change to the user's own pull request
	// (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 3 章): nothing is linked until the user
	// approves it (OpApproveLink).
	OpProposeLink Op = "propose_link"
	// OpApproveLink approves linking a change to the user's own pull request as an agent
	// proposed (#169, design.md 4.2・5.1): the user only (the TUI and the browser).
	OpApproveLink Op = "approve_link"
	// OpApproveAlignBase approves taking the base GitHub changed a pull request to as the
	// change's (#367, openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章): the link is signed again,
	// so the user only (the TUI and the browser), on one's own pull request and another
	// person's. Nothing is sent to GitHub.
	OpApproveAlignBase Op = "approve_align_base"
	// OpProposeReview puts an agent's proposal of the kind and the way of sending the review
	// of another person's pull request (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks
	// design.md 3.1): nothing is sent; it is only the confirmation screen's first choice,
	// and the user approves (OpApproveReview).
	OpProposeReview Op = "propose_review"
	// OpMarkHeadSeen records the head the user opened a change's review screen on
	// (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 3.3): the user's state, the TUI's only.
	OpMarkHeadSeen Op = "mark_head_seen"
	// OpSay writes in the conversation with the agent of a change (openspec/changes/archive/2026-12-17-tui-redesign
	// design-agent.md 1 章): the user and the agents, each as its entry point records it.
	OpSay Op = "say"
	// OpAcceptProposal takes an agent's proposal (a draft to GitHub) as the user's, as it is
	// or edited (design-agent.md 2 章): the user's only.
	OpAcceptProposal Op = "accept_proposal"
	// OpDiscardProposal throws an agent's proposal away, kept in the conversation only
	// (design-agent.md 2 章): the user's only (an agent withdraws its own by other means).
	OpDiscardProposal Op = "discard_proposal"
	// OpRequest asks an agent for a reply, a fix or a review, and OpCancelRequest takes the
	// request back (design-agent.md 3 章): the user's only (the TUI's @, c).
	OpRequest       Op = "request"
	OpCancelRequest Op = "cancel_request"
	// OpTakeRequest takes a queued request and OpFinishRequest ends the one taken
	// (design-agent.md 3.1): the agents' only.
	OpTakeRequest   Op = "take_request"
	OpFinishRequest Op = "finish_request"
	// OpSetRefs puts or takes away a change's references outside (prj, asagao; #216,
	// openspec/changes/archive/2026-12-18-change-refs design.md 2 章): the user and the agents, but an agent
	// may not change a key the user wrote (review.PlanRefs). Not the browser's.
	OpSetRefs Op = "set_refs"
	// OpSetBase changes the base branch of one's own change before its pull request (#368,
	// openspec/changes/archive/2026-12-25-stacked-prs design.md 12 章 A): the user's in the TUI and an agent's.
	// Neither GitHub nor anything signed is touched.
	OpSetBase Op = "set_base"
	// OpGroupApprovals puts an agent's group of approvals with the reason it asks for them
	// (#213, openspec/changes/archive/2026-12-19-approval-groups design-store.md 3 章): the agents only.
	OpGroupApprovals Op = "group_approvals"
	// OpExcludeGroupItem excludes an item of a group (and those of its label) or restores
	// it, and OpDiscardGroup discards a group (design-approve.md 3 章): the user only, in
	// the TUI and the browser, as they only narrow what is approved.
	OpExcludeGroupItem Op = "exclude_group_item"
	OpDiscardGroup     Op = "discard_group"
	// OpReadConversation moves where the user has read a change's conversation to
	// (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.2): the user's only, the TUI's (a
	// mark of what a person read, no agent's).
	OpReadConversation Op = "read_conversation"
	// OpStartThread makes a local thread of one's own change whose first word is said to the
	// agent (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章): the user's only (an agent
	// makes its threads with OpComment).
	OpStartThread Op = "start_thread"
	// OpAcceptPlan accepts an agent's plan of a thread (how it is to be fixed), as it is or
	// edited, and OpDiscardPlan throws it away (openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 4 章): the user's only, the TUI's. Putting and rewriting a plan is
	// OpDraftReply's.
	OpAcceptPlan  Op = "accept_plan"
	OpDiscardPlan Op = "discard_plan"
	// OpAutoRequest asks an agent for replies to the new comments of a sync, by the user's
	// setting (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2.3): UserAuto's only.
	OpAutoRequest Op = "auto_request"
	// OpWithdrawDraft takes away a line draft the agent wrote at an earlier head, while it
	// reviews another person's pull request again (#316, ADR 0121): the agents' only (the
	// user discards: OpDiscardProposal). OpRestoreDraft puts it back among the proposals
	// waiting: the user's only, the TUI's.
	OpWithdrawDraft Op = "withdraw_draft"
	OpRestoreDraft  Op = "restore_draft"
	// OpDecideWithdraw answers an agent's suggestion to withdraw a draft the user accepted
	// (#318, ADR 0122), withdrawing or keeping it: the user's only, the TUI's. Suggesting is
	// OpWithdrawDraft's.
	OpDecideWithdraw Op = "decide_withdraw"
	// OpHandArtifact hands an artifact of a pull request that another person wrote to the
	// agents, or takes the handing away (#387, openspec/changes/archive/2026-12-25-pr-artifacts design.md 5 章):
	// the user's only, the TUI's. An agent reads no other person's artifact before it.
	OpHandArtifact Op = "hand_artifact"
	// OpProposeArtifact puts, replaces or withdraws the proposal of an artifact on one's own
	// pull request (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 3 章): the user's in
	// the TUI and an agent's. Nothing of it is sent before the user approves it.
	OpProposeArtifact Op = "propose_artifact"
	// OpMarkSendSeen records that the user saw what is to be sent, as it is to be sent (#419,
	// openspec/changes/archive/2026-12-26-send-all design-approve.md 1 章): the user's only, the TUI's (not
	// OpMarkSeen, a thread opened). An agent that could would put its own text in.
	OpMarkSendSeen Op = "mark_send_seen"
	// OpApproveAll approves several screens at once, all or none, each thing sent seen (#419,
	// openspec/changes/archive/2026-12-26-send-all design-approve.md 2 章), and opens the screens for it: the
	// TUI's user only. The approval of each screen's kind is checked besides.
	OpApproveAll Op = "approve_all"
	// OpAutoLink links an open change to the user's own pull request without asking, when
	// every condition holds (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 4 章), and
	// OpUnlinkPR takes such a link off again: the TUI's user only.
	OpAutoLink Op = "auto_link"
	OpUnlinkPR Op = "unlink_pr"
	// OpAutoFollow takes the base GitHub changed as the change's with no one asked, when no
	// approval is thrown away (#419, openspec/changes/archive/2026-12-26-send-all design-follow.md 1・2 章): the
	// TUI's user only, as it signs the link again.
	OpAutoFollow Op = "auto_follow"
	// OpMarkFileSeen marks a file of a change's diff seen, or takes the mark off (#432,
	// openspec/changes/archive/2026-12-26-diff-reading design-seen.md 5 章): the TUI's user only. It is a bookmark
	// for reading: not OpMarkSendSeen, and no approval asks for it.
	OpMarkFileSeen Op = "mark_file_seen"
	// OpProposeStack puts, replaces or takes away an agent's proposal of what becomes of
	// GitHub's stack when one's own pull request is made (#413, openspec/changes/archive/2026-12-26-stack-add-one
	// design-agent.md): the agents' only. Nothing is sent: it is only whether the row of the
	// stack is in at first, and the user approves.
	OpProposeStack Op = "propose_stack"
)

// Ops are all the operations, for the tests of the table.
var Ops = []Op{
	OpStartReview, OpUpdateDescription, OpComment, OpEditDraft, OpDeleteDraft, OpMarkAddressed,
	OpHandOff, OpTakeBack, OpRequestReview, OpResolve, OpReopen, OpClose, OpApprove, OpRefresh,
	OpSync, OpLinkPR, OpMarkSeen, OpFastForward, OpDraftReply, OpPickReply, OpApproveRespond,
	OpApproveMerge, OpRegisterRepo, OpProposeReviewers, OpApproveReview, OpApproveEdit,
	OpProposeLink, OpApproveLink, OpApproveAlignBase, OpProposeReview, OpMarkHeadSeen, OpSay, OpAcceptProposal,
	OpDiscardProposal, OpRequest, OpCancelRequest, OpTakeRequest, OpFinishRequest, OpSetRefs,
	OpSetBase, OpGroupApprovals, OpExcludeGroupItem, OpDiscardGroup, OpReadConversation, OpStartThread,
	OpAcceptPlan, OpDiscardPlan, OpAutoRequest, OpWithdrawDraft, OpRestoreDraft,
	OpDecideWithdraw, OpPrepare, OpApproveInTUI, OpApproveLinkInTUI, OpLookupReviewer, OpRetry,
	OpDiscardApproval, OpDiscardLink, OpCleanup, OpSyncPR, OpHandArtifact, OpProposeArtifact,
	OpApproveArtifact, OpMarkSendSeen, OpApproveAll,
	OpAutoLink, OpUnlinkPR, OpAutoFollow,
	OpMarkFileSeen, OpProposeStack,
}

// table is ADR 0101's: which kinds may do each operation. Drafts are the user's only in
// the first stage (an agent's comments are sent as soon as written), so editing and
// deleting a draft is the user's; the agent's own drafts come with the third stage.
var table = map[Op][]Kind{
	OpStartReview:       {KindUser, KindAgent},
	OpUpdateDescription: {KindUser, KindAgent},
	OpComment:           {KindUser, KindAgent},
	OpEditDraft:         {KindUser},
	OpDeleteDraft:       {KindUser},
	OpMarkAddressed:     {KindAgent},
	OpHandOff:           {KindUser},
	OpTakeBack:          {KindUser},
	OpRequestReview:     {KindAgent},
	OpResolve:           {KindUser},
	OpReopen:            {KindUser},
	OpClose:             {KindUser},
	OpPrepare:           {KindUser},
	OpApprove:           {KindUser},
	OpApproveInTUI:      {KindUser},
	OpApproveLinkInTUI:  {KindUser},
	OpLookupReviewer:    {KindUser},
	OpRetry:             {KindUser},
	OpDiscardApproval:   {KindUser},
	OpDiscardLink:       {KindUser},
	OpCleanup:           {KindUser},
	OpRefresh:           {KindUser, KindAgent},
	OpSyncPR:            {KindUser, KindAgent}, // not agent:cli (notFromCLI)
	OpSync:              {KindUser, KindAgent}, // not agent:cli (notFromCLI)
	OpLinkPR:            {KindUser},
	OpMarkSeen:          {KindUser},
	OpFastForward:       {KindUser},
	OpDraftReply:        {KindUser, KindAgent},
	OpPickReply:         {KindUser},
	OpApproveRespond:    {KindUser},
	OpApproveMerge:      {KindUser},
	OpRegisterRepo:      {KindUser},
	OpProposeReviewers:  {KindAgent},
	OpApproveReview:     {KindUser},
	OpApproveEdit:       {KindUser},
	OpProposeLink:       {KindAgent},
	OpApproveLink:       {KindUser},
	OpApproveAlignBase:  {KindUser},
	OpProposeReview:     {KindAgent},
	OpMarkHeadSeen:      {KindUser},
	OpSay:               {KindUser, KindAgent},
	OpAcceptProposal:    {KindUser},
	OpDiscardProposal:   {KindUser},
	OpRequest:           {KindUser},
	OpCancelRequest:     {KindUser},
	OpTakeRequest:       {KindAgent},
	OpFinishRequest:     {KindAgent},
	OpSetRefs:           {KindUser, KindAgent},
	OpSetBase:           {KindUser, KindAgent},
	OpGroupApprovals:    {KindAgent},
	OpExcludeGroupItem:  {KindUser},
	OpDiscardGroup:      {KindUser},
	OpReadConversation:  {KindUser},
	OpStartThread:       {KindUser},
	OpAcceptPlan:        {KindUser},
	OpDiscardPlan:       {KindUser},
	OpAutoRequest:       {KindAuto},
	OpWithdrawDraft:     {KindAgent},
	OpRestoreDraft:      {KindUser},
	OpDecideWithdraw:    {KindUser},
	OpHandArtifact:      {KindUser},
	OpProposeArtifact:   {KindUser, KindAgent},
	OpApproveArtifact:   {KindUser}, // the TUI's only: not in webOps
	OpMarkSendSeen:      {KindUser}, // the TUI's only: neither in webOps nor in chromeOps
	OpApproveAll:        {KindUser}, // the TUI's only: the same
	OpAutoLink:          {KindUser}, // the TUI's only: the same
	OpUnlinkPR:          {KindUser}, // the TUI's only: the same
	OpAutoFollow:        {KindUser}, // the TUI's only: the same
	OpMarkFileSeen:      {KindUser}, // the TUI's only: the same
	OpProposeStack:      {KindAgent},
}

// webOps are all user:web may do (ADR 0112, openspec/changes/archive/2026-12-07-web-approval design.md 2 章):
// the confirmation screens, their approvals with the passkey's proof (the rewriting of a
// pull request's title and body too, #166), the sync that is a part of one (OpSync) and the
// cleanup an approval signed. Every other operation of the user's is the TUI's: the
// approvals with no proof, and what is no approval's preparation (the TUI's g, F, retry,
// discard, ...). OpRefresh is still here though no use case lets the browser do it: the
// only one that checks it (app's Refresh, the TUI's R) refuses the browser itself. A new one
// must too.
var webOps = map[Op]bool{
	OpPrepare:        true,
	OpCleanup:        true,
	OpApprove:        true,
	OpApproveRespond: true,
	OpApproveMerge:   true,
	OpApproveReview:  true,
	OpApproveEdit:    true,
	OpApproveLink:    true, // not OpLinkPR: the TUI's L and N stay the TUI's (#169)
	// The base GitHub changed taken as the change's (#367): with the passkey's proof.
	OpApproveAlignBase: true,
	OpRefresh:          true,
	OpSync:             true,
	// A group's items excluded, restored and the group discarded (#213 design.md 3 章):
	// they narrow what is approved, and are the browser's too, under /api/'s gate.
	OpExcludeGroupItem: true,
	OpDiscardGroup:     true,
}

// webRefusals are why user:web may not do an operation of the user's, where it is not
// ErrTUIOnly.
var webRefusals = map[Op]error{
	OpApproveInTUI: ErrWebApproveNeedsProof,
}

// notFromCLI are the operations that read GitHub: agent:cli may not do them, though an
// agent may (ErrNoSyncFromCLI).
var notFromCLI = map[Op]bool{
	OpSyncPR: true,
	OpSync:   true,
}

// chromeOps are all user:chrome may do (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.4): ask the
// agent on a line, and go on with the conversation. It approves, sends, accepts, resolves
// and syncs nothing, and shows no comment to the agent (app's Say refuses its Show).
var chromeOps = map[Op]bool{
	OpStartThread: true,
	OpSay:         true,
}

// mineOnly are the operations of one's own pull request: they are refused on another
// person's (a change of role theirs, openspec/changes/archive/2026-12-06-review-others design-theirs.md 1.1),
// whoever the writer is. The drafts to GitHub and the user's picks of them are not: on
// another person's pull request they are the review sent with OpApproveReview
// (openspec/changes/archive/2026-12-06-review-others design-review.md 1 章), which only theirs has.
var mineOnly = map[Op]bool{
	OpUpdateDescription: true,
	OpProposeReviewers:  true,
	OpProposeStack:      true,
	OpApprove:           true, // publishing a pull request
	OpApproveMerge:      true,
	OpFastForward:       true,
	OpSetBase:           true,
	OpLinkPR:            true,
	OpApproveRespond:    true,
	OpApproveEdit:       true,
	OpProposeLink:       true,
	OpApproveLink:       true,
	OpAutoRequest:       true,
	OpProposeArtifact:   true,
	OpApproveArtifact:   true,
	OpAutoLink:          true,
	OpUnlinkPR:          true,
}

// MineOnly reports whether op is an operation of one's own pull request only (the domain's
// Change.CheckOp refuses it on another person's).
func MineOnly(op Op) bool { return mineOnly[op] }

// theirsOnly are mineOnly's other side: the operations of another person's pull request
// only (the review sent to it, an agent's proposal of that review's kind, #168
// design.md 3.1, and the withdrawing and restoring of its line drafts, #316, #318). They are
// refused on one's own, whoever the writer is.
var theirsOnly = map[Op]bool{
	OpApproveReview:  true,
	OpProposeReview:  true,
	OpWithdrawDraft:  true,
	OpRestoreDraft:   true,
	OpDecideWithdraw: true,
}

// TheirsOnly reports whether op is an operation of another person's pull request only (the
// domain's Change.CheckOp refuses it on one's own).
func TheirsOnly(op Op) bool { return theirsOnly[op] }

// ErrNoSyncFromCLI is why the CLI may not sync: it runs inside the sandbox, without a token.
var ErrNoSyncFromCLI = i18n.Errorf(tNoSyncFromCLI)

// Can reports whether a may do op.
func (a Actor) Can(op Op) bool {
	if notFromCLI[op] && a == AgentCLI {
		return false
	}
	if a == UserWeb && !webOps[op] {
		return false
	}
	if a == UserChrome && !chromeOps[op] {
		return false
	}
	k := a.Kind()
	for _, ok := range table[op] {
		if ok == k {
			return true
		}
	}
	return false
}

var (
	// ErrUserOnly is why an agent may not do an operation of the user's.
	ErrUserOnly = i18n.Errorf(tUserOnly)
	// ErrAgentOnly is why the user may not do an operation of the agent's.
	ErrAgentOnly = i18n.Errorf(tAgentOnly)
	// ErrTUIOnly is why the browser (user:web) may not do an operation of the user's that is
	// no approval nor its preparation (ADR 0112).
	ErrTUIOnly = i18n.Errorf(tTUIOnly)
	// ErrWebApproveNeedsProof is why the browser may not approve as the TUI does: it approves
	// only through the passkey's check (openspec/changes/archive/2026-12-07-web-approval design.md 2 章・4.3,
	// ADR 0112).
	ErrWebApproveNeedsProof = i18n.Errorf(tWebApproveNeedsProof)
	// ErrNotFromChrome is why the Chrome extension (user:chrome) may not do an operation of
	// the user's besides asking the agent.
	ErrNotFromChrome = i18n.Errorf(tNotFromChrome)
	// ErrAutoOnly is why no one but yugao itself, by the user's setting, may do an operation
	// of UserAuto's.
	ErrAutoOnly = i18n.Errorf(tAutoOnly)
	// ErrUnknownActor is why a writer of no known kind may do nothing.
	ErrUnknownActor = i18n.Errorf(tUnknownActor)
)

// Check is nil when a may do op, else the error that says why not.
func Check(a Actor, op Op) error {
	if a.Can(op) {
		return nil
	}
	if notFromCLI[op] && a == AgentCLI {
		return ErrNoSyncFromCLI
	}
	kinds := table[op]
	if len(kinds) == 1 && kinds[0] == KindAuto {
		return ErrAutoOnly
	}
	agentOnly := len(kinds) == 1 && kinds[0] == KindAgent
	if a == UserWeb && !agentOnly {
		if err, ok := webRefusals[op]; ok {
			return err
		}
		return ErrTUIOnly
	}
	if a == UserChrome && !agentOnly {
		return ErrNotFromChrome
	}
	switch {
	case len(kinds) == 1 && kinds[0] == KindUser:
		return ErrUserOnly
	case len(kinds) == 1 && kinds[0] == KindAgent:
		return ErrAgentOnly
	}
	return ErrUnknownActor
}
