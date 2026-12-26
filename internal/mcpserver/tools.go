package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The inputs of the tools. None has a writer: the server decides it.

type StartReviewInput struct {
	RepoArg
	LaneArg
	Head  string `json:"head,omitempty" jsonschema:"head"`
	Base  string `json:"base,omitempty" jsonschema:"base"`
	Title string `json:"title,omitempty" jsonschema:"title_start"`
	Body  string `json:"body,omitempty" jsonschema:"body_start"`
	PR    int    `json:"pr,omitempty" jsonschema:"pr"`
}

// RepoArg is the repository a tool works on (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 1
// 章): one the user allowed, by owner/name. Left out, the server's own. The schema has it
// only when [mcp] repos is not empty (addTool).
type RepoArg struct {
	Repo string `json:"repo,omitempty" jsonschema:"repo"`
}

// LaneArg is the lane put on what a tool makes wait for the user's approval (#221,
// openspec/changes/archive/2026-12-19-approval-lane design.md 3.2): only the tools that may make one wait
// have it, never the reading ones. Left out, the server's (yugao mcp --lane). Checked
// before the face is opened; a mark only, never in what is approved.
type LaneArg struct {
	Lane string `json:"lane,omitempty" jsonschema:"lane"`
}

// lane is the lane of a call: the argument's, checked (an argument error naming lane, for
// any tool, whether or not the call makes anything wait), else the server's.
func (s *Server) lane(a LaneArg) (review.Lane, error) {
	if a.Lane == "" {
		return s.Lane, nil
	}
	if !review.ValidLane(a.Lane) {
		return "", &app.InputError{Field: "lane", Err: review.ErrBadLane}
	}
	return review.Lane(a.Lane), nil
}

type ChangeInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change"`
}

// SyncInput is sync_reviews's input: the change, of the server's own repository or of one
// the user allowed (repo).
type SyncInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change"`
}

type ListThreadsInput struct {
	RepoArg
	Change     string `json:"change,omitempty" jsonschema:"change"`
	State      string `json:"state,omitempty" jsonschema:"state"`
	NeedsAgent *bool  `json:"needs_agent,omitempty" jsonschema:"needs_agent"`
	Origin     string `json:"origin,omitempty" jsonschema:"origin"`
	// Thread reads that thread alone, whatever its state unless state is given (#259).
	Thread string `json:"thread,omitempty" jsonschema:"only_thread"`
}

type GetDiffInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change"`
	Range  string `json:"range,omitempty" jsonschema:"range"`
	Thread string `json:"thread,omitempty" jsonschema:"range_thread"`
	Path   string `json:"path,omitempty" jsonschema:"path_diff"`
	Cursor string `json:"cursor,omitempty" jsonschema:"cursor"`
}

type AddCommentInput struct {
	RepoArg
	Change    string `json:"change,omitempty" jsonschema:"change"`
	Body      string `json:"body" jsonschema:"body"`
	Path      string `json:"path,omitempty" jsonschema:"comment_path"`
	Line      int    `json:"line,omitempty" jsonschema:"comment_line"`
	StartLine int    `json:"start_line,omitempty" jsonschema:"start_line"`
	Side      string `json:"side,omitempty" jsonschema:"side"`
}

type ReplyInput struct {
	RepoArg
	Thread string `json:"thread" jsonschema:"thread"`
	Body   string `json:"body" jsonschema:"body"`
}

type MarkAddressedInput struct {
	RepoArg
	Thread  string   `json:"thread" jsonschema:"thread"`
	Commits []string `json:"commits,omitempty" jsonschema:"commits"`
	Body    string   `json:"body,omitempty" jsonschema:"addressed_body"`
}

type RequestReviewInput struct {
	RepoArg
	LaneArg
	Change  string `json:"change,omitempty" jsonschema:"change"`
	Message string `json:"message,omitempty" jsonschema:"message"`
}

type WaitInput struct {
	RepoArg
	Change     string `json:"change,omitempty" jsonschema:"change"`
	TimeoutSec *int   `json:"timeout_sec,omitempty" jsonschema:"timeout_review"`
	// AfterPublish waits on a published change too (design.md 7.1).
	AfterPublish bool `json:"after_publish,omitempty" jsonschema:"after_publish"`
}

type DraftReplyInput struct {
	RepoArg
	Thread string `json:"thread,omitempty" jsonschema:"draft_thread"`
	Body   string `json:"body,omitempty" jsonschema:"draft_body"`
	// Plan is the thread's plan (openspec/changes/archive/2026-12-22-review-layout design-thread.md 4.2): body
	// or plan is needed, both are written together.
	Plan string `json:"plan,omitempty" jsonschema:"draft_plan"`
	// NewTitle, NewBody and Base make plan a rewrite of the pull request's title and body, on
	// a thread about them (#253, openspec/changes/archive/2026-12-23-body-threads design.md 5 章).
	NewTitle *string `json:"new_title,omitempty" jsonschema:"rewrite_title"`
	NewBody  *string `json:"new_body,omitempty" jsonschema:"rewrite_body"`
	Base     string  `json:"base,omitempty" jsonschema:"rewrite_base"`
	// The place of a line comment of the review of another person's pull request
	// (openspec/changes/archive/2026-12-06-review-others design-review.md 1 章): a local thread is made there.
	Change    string `json:"change,omitempty" jsonschema:"change_place"`
	Path      string `json:"path,omitempty" jsonschema:"draft_path"`
	Line      int    `json:"line,omitempty" jsonschema:"draft_line"`
	StartLine int    `json:"start_line,omitempty" jsonschema:"draft_start_line"`
	Side      string `json:"side,omitempty" jsonschema:"draft_side"`
	Request   string `json:"request,omitempty" jsonschema:"request_draft"`
	// Discard withdraws the caller's own line draft of an earlier head, for Reason, in the
	// review Request (#316, openspec/changes/archive/2026-12-24-withdraw-proposals design.md 7.1).
	Discard bool   `json:"discard,omitempty" jsonschema:"withdraw_draft"`
	Reason  string `json:"reason,omitempty" jsonschema:"withdraw_reason"`
}

var (
	tDiscardNeeds   = i18n.New("discard には thread・reason・request が要ります", "discard needs thread, reason and request")
	errDiscardNeeds = i18n.Errorf(tDiscardNeeds)
	tDiscardAlone   = i18n.New("discard は、body・plan・new_title・new_body・base や位置 (path・line) とは一緒に渡せません",
		"discard cannot be given with body, plan, new_title, new_body, base or a place (path, line)")
	errDiscardAlone = i18n.Errorf(tDiscardAlone)
	tReasonAlone    = i18n.New("reason は discard: true と一緒に渡します", "reason goes with discard: true")
	errReasonAlone  = i18n.Errorf(tReasonAlone)
)

var (
	tThreadAndPlace = i18n.New("thread と位置 (path・line) は一緒に渡せません。どちらか 1 つにしてください",
		"thread and a place (path, line) cannot be given together. Give one of them")
	errThreadAndPlace = i18n.Errorf(tThreadAndPlace)
	tPlanAndPlace     = i18n.New("plan はスレッドに置きます。位置 (path・line) とは一緒に渡せません",
		"plan is put on a thread: it cannot be given with a place (path, line)")
	errPlanAndPlace = i18n.Errorf(tPlanAndPlace)
	tRewriteAlone   = i18n.New("new_title・new_body・base は、題・本文のスレッドに plan と一緒に渡します。body や位置 (path・line) とは一緒に渡せません",
		"new_title, new_body and base go with plan on a thread about the title or the body: not with body or a place (path, line)")
	errRewriteAlone = i18n.Errorf(tRewriteAlone)
)

// draftRefusals are draft_reply's words for each refusal of app.DraftUseOf.
var draftRefusals = map[app.DraftRefusal]error{
	app.DraftReasonAlone:    errReasonAlone,
	app.DraftDiscardAlone:   errDiscardAlone,
	app.DraftDiscardNeeds:   errDiscardNeeds,
	app.DraftRewriteAlone:   errRewriteAlone,
	app.DraftThreadAndPlace: errThreadAndPlace,
	app.DraftPlanAndPlace:   errPlanAndPlace,
}

// draftRefused is the error of a refusal (not app.DraftTaken), never nil: one without its
// words in draftRefusals is app.ErrDraftRefused.
func draftRefused(why app.DraftRefusal) error {
	if err := draftRefusals[why]; err != nil {
		return err
	}
	return app.ErrDraftRefused
}

type UpdateDescriptionInput struct {
	RepoArg
	LaneArg
	Change string  `json:"change,omitempty" jsonschema:"change"`
	Title  *string `json:"title,omitempty" jsonschema:"new_title"`
	Body   *string `json:"body,omitempty" jsonschema:"new_body"`
	// Discard takes the proposal of rewriting the pull request away (openspec/changes/archive/2026-12-15-pr-edit
	// design-ui.md 5 章): not with title, body or stack.
	Discard bool `json:"discard,omitempty" jsonschema:"discard_edit"`
	// Stack is what the change's pull request is to be in on GitHub (openspec/changes/archive/2026-12-26-stack-add-one
	// design-agent.md 2 章): add, new, none, or clear to take the proposal away.
	Stack *string `json:"stack,omitempty" jsonschema:"stack"`
}

// errDiscardWithText is discard given with title, body or stack.
var (
	tDiscardWithText   = i18n.New("discard と title・body・stack は一緒に渡せません", "discard cannot be given with title, body or stack")
	errDiscardWithText = i18n.Errorf(tDiscardWithText)
)

// ProposeReviewersInput is propose_reviewers' input (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 7 章).
type ProposeReviewersInput struct {
	RepoArg
	Change    string   `json:"change,omitempty" jsonschema:"change"`
	Reviewers []string `json:"reviewers" jsonschema:"reviewers"`
}

// ProposeReviewInput is propose_review's input (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks
// design.md 7 章): only what is given is in the proposal ("" is left out); discard takes it
// away and is not given with the others. It takes no writer.
type ProposeReviewInput struct {
	RepoArg
	LaneArg
	Change   string `json:"change,omitempty" jsonschema:"change_propose"`
	Event    string `json:"event,omitempty" jsonschema:"event"`
	SendMode string `json:"send_mode,omitempty" jsonschema:"send_mode"`
	Reason   string `json:"reason,omitempty" jsonschema:"reason"`
	Body     string `json:"body,omitempty" jsonschema:"review_body"`
	Discard  bool   `json:"discard,omitempty" jsonschema:"discard_proposal"`
	Request  string `json:"request,omitempty" jsonschema:"request_proposal"`
}

var (
	tDiscardWithProposal   = i18n.New("discard と event・send_mode・reason・body は一緒に渡せません", "discard cannot be given with event, send_mode, reason or body")
	errDiscardWithProposal = i18n.Errorf(tDiscardWithProposal)
)

// ListMessagesInput is list_messages' input (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md
// 3.1): the change and, to read on, the id of the last message read.
type ListMessagesInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change_any"`
	After  string `json:"after,omitempty" jsonschema:"after"`
	// Thread reads only what was said on that thread (openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 5 章).
	Thread string `json:"thread,omitempty" jsonschema:"list_thread"`
	// WaitSec above 0 waits for the user's message (design-wait.md 2 章).
	WaitSec *int `json:"wait_sec,omitempty" jsonschema:"wait_message"`
}

// PostMessageInput is post_message's input: the change, what to say and the line of the
// diff it points at. It takes no writer: the server's is agent:mcp:<the client's name>.
type PostMessageInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change_any"`
	Body   string `json:"body" jsonschema:"say_body"`
	Path   string `json:"path,omitempty" jsonschema:"say_path"`
	Line   int    `json:"line,omitempty" jsonschema:"say_line"`
	// Thread says it on that thread (openspec/changes/archive/2026-12-22-review-layout design-thread.md 2.1).
	Thread string `json:"thread,omitempty" jsonschema:"say_thread"`
}

// ListDraftsInput is list_drafts' input: the change.
type ListDraftsInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change_any"`
}

// WaitRequestInput is wait_for_request's input (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 3.1): how long to wait, and the change and the lane to wait for
// (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 3.1; left out, any: the server's lane
// does not narrow).
type WaitRequestInput struct {
	RepoArg
	Change     string `json:"change,omitempty" jsonschema:"change_request"`
	Lane       string `json:"lane,omitempty" jsonschema:"lane_request"`
	TimeoutSec *int   `json:"timeout_sec,omitempty" jsonschema:"timeout_request"`
}

// TakeRequestInput is take_request's input: the request. It takes no writer.
type TakeRequestInput struct {
	RepoArg
	Request string `json:"request" jsonschema:"request_take"`
}

// FinishRequestInput is finish_request's input: the request taken, how it went and a note.
type FinishRequestInput struct {
	RepoArg
	Request string `json:"request" jsonschema:"request_finish"`
	Result  string `json:"result" jsonschema:"result"`
	Note    string `json:"note,omitempty" jsonschema:"note"`
	Commit  string `json:"commit,omitempty" jsonschema:"commit"`
}

// SetRefsInput is set_change_refs' input (#216, openspec/changes/archive/2026-12-18-change-refs design.md
// 7.1): the change and the keys to put ("" takes one away). Keys not in refs are left as
// they are. It takes no writer: the server is.
type SetRefsInput struct {
	RepoArg
	Change string            `json:"change,omitempty" jsonschema:"change_any"`
	Refs   map[string]string `json:"refs" jsonschema:"refs"`
}

// fixInputSchema bounds refs (design.md 7.1): up to MaxRefEdits keys in the schema; the
// keys' form is checked by the use case, so that an error never quotes a key.
func (SetRefsInput) fixInputSchema(s *jsonschema.Schema) {
	if p := s.Properties["refs"]; p != nil {
		p.MaxProperties = new(review.MaxRefEdits)
	}
}

// SetBaseInput is set_base's input (#368, openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2
// 章): the change and its new base. It takes no writer: the server is.
type SetBaseInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change"`
	Base   string `json:"base" jsonschema:"base_set"`
}

// ToolNames are the tools, in the order they are added, when [mcp] repos is empty.
var ToolNames = []string{
	"start_review", "get_review", "list_threads", "get_diff", "add_comment",
	"reply", "mark_addressed", "request_review", "wait_for_review", "update_description", "draft_reply", "sync_reviews",
	"get_status", "propose_reviewers", "get_approval", "list_approvals", "propose_review",
	"get_openspec", "list_messages", "post_message", "list_drafts", "wait_for_request", "take_request", "finish_request",
	"list_events", "set_change_refs", "open_in_tui", "group_approvals", "list_artifacts", "get_artifact",
	"propose_artifact", "set_base",
}

// GroupItemInput is one item of group_approvals (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-store.md 3.1): a change's screen of a kind, and its label.
type GroupItemInput struct {
	Change string `json:"change,omitempty" jsonschema:"change_group"`
	Kind   string `json:"kind" jsonschema:"kind"`
	Group  string `json:"group,omitempty" jsonschema:"group"`
}

// GroupApprovalsInput is group_approvals' input (design-store.md 3.1): 1 to 10 items and
// the reason the agent asks for them. The number of items is checked by the tool, not the
// schema, so that it is refused with the CLI's words (items: ...). It takes no writer:
// the server is. With repo (or in a bare form's), the repository is opened for the first
// item's branch and the others are read in its store.
type GroupApprovalsInput struct {
	RepoArg
	LaneArg
	Items  []GroupItemInput `json:"items" jsonschema:"items"`
	Reason string           `json:"reason,omitempty" jsonschema:"group_reason"`
}

// GetOpenspecInput is get_openspec's input (openspec/changes/archive/2026-12-17-tui-redesign design.md 6 章):
// the review's change, and the openspec change and its file to read. It takes no oid or
// path outside the change's folder: yugao decides what is read.
type GetOpenspecInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change_any"`
	Name   string `json:"name,omitempty" jsonschema:"openspec_name"`
	File   string `json:"file,omitempty" jsonschema:"openspec_file"`
}

// GetArtifactInput is get_artifact's input (openspec/changes/archive/2026-12-25-pr-artifacts design.md 5 章):
// the change and the artifact's number in its pull request.
type GetArtifactInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change"`
	Number int    `json:"number,omitempty" jsonschema:"artifact_number"`
	// Draft reads, in place of an artifact, the proposal of that name (design-write.md 3.3).
	Draft string `json:"draft,omitempty" jsonschema:"artifact_draft"`
}

// ProposeArtifactInput is propose_artifact's input (openspec/changes/archive/2026-12-25-pr-artifacts
// design-write.md 3.3): a proposal's name and Markdown body, or its name and withdraw. It
// takes no writer, type, commit or file: the server is the writer, the type is Markdown,
// and what is sent where is the user's confirmation screen's.
type ProposeArtifactInput struct {
	RepoArg
	Change   string `json:"change,omitempty" jsonschema:"change"`
	Name     string `json:"name" jsonschema:"artifact_name"`
	Body     string `json:"body,omitempty" jsonschema:"artifact_body"`
	Withdraw bool   `json:"withdraw,omitempty" jsonschema:"artifact_withdraw"`
}

// fixInputSchema bounds the name and the body in the schema too.
func (ProposeArtifactInput) fixInputSchema(s *jsonschema.Schema) {
	if p := s.Properties["name"]; p != nil {
		p.MaxLength = new(review.MaxArtifactDraftName)
	}
	if p := s.Properties["body"]; p != nil {
		p.MaxLength = new(review.MaxArtifactDraftBody)
	}
}

var (
	tArtifactWhich          = i18n.New("number か draft のどちらか 1 つを渡してください", "give either number or draft")
	tArtifactWithdrawBody   = i18n.New("withdraw と body は一緒に渡せません", "withdraw cannot be given with body")
	errArtifactWhich        = i18n.Errorf(tArtifactWhich)
	errArtifactWithdrawBody = i18n.Errorf(tArtifactWithdrawBody)
)

// ToolNamesFor are the tools when [mcp] repos is empty (enabled false) or not: list_repos
// comes last when it is not (openspec/changes/archive/2026-12-15-mcp-repos design.md 4 章).
func ToolNamesFor(enabled bool) []string {
	names := slices.Clone(ToolNames)
	if enabled {
		names = append(names, "list_repos")
	}
	return names
}

// ListApprovalsInput is list_approvals's input: the schema version (openspec/changes/
// archive/2026-12-14-approval-list design.md 1 章, openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章),
// and the repository the user allowed (repo). It takes no path or folder.
type ListApprovalsInput struct {
	RepoArg
	SchemaVersion *int   `json:"schema_version,omitempty" jsonschema:"schema_version_list"`
	Lane          string `json:"lane,omitempty" jsonschema:"lane_filter"`
}

// ApprovalInput is get_approval's input: the change only (openspec/changes/archive/2026-12-07-approval-show
// design.md 1 章). It takes no writer, path or folder.
type ApprovalInput struct {
	RepoArg
	Change string `json:"change,omitempty" jsonschema:"change_any"`
	// SchemaVersion is the version of the output asked for (openspec/changes/archive/2026-12-15-pr-edit
	// design-ui.md 3 章): left out is the latest; 0 is refused.
	SchemaVersion *int `json:"schema_version,omitempty" jsonschema:"schema_version_approval"`
}

// versionOf is the schema version asked for: the latest when left out.
func versionOf(v *int) int {
	if v == nil {
		return readmodel.ApprovalSchemaVersion
	}
	return *v
}

// StatusInput is get_status's input: whether to read the reviews only. It takes no
// change, path or folder: it reads the server's repository, or one the user allowed
// (repo), or all of those when the server runs outside a repository
// (openspec/changes/archive/2026-12-05-status-jsondesign.md 6a 章, openspec/changes/archive/2026-12-08-status-reviews design.md 1 章,
// openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.2).
type StatusInput struct {
	RepoArg
	Reviews bool `json:"reviews,omitempty" jsonschema:"reviews"`
	Planned bool `json:"planned,omitempty" jsonschema:"planned"`
	// Watchers adds the agents waiting (openspec/changes/archive/2026-12-22-agent-watch design-status.md 10.5).
	Watchers bool   `json:"watchers,omitempty" jsonschema:"watchers"`
	Author   string `json:"author,omitempty" jsonschema:"author"`
}

func (s *Server) addTools(srv *mcp.Server) {
	l := s.Lang
	trust := tTrustNote.In(l)
	addRepoTool(s, srv, &mcp.Tool{Name: "start_review", Description: dStartReview.F(l)}, writes, s.startReview)
	addRepoTool(s, srv, &mcp.Tool{Name: "get_review", Description: dGetReview.F(l, trust)}, reads, s.getReview)
	addRepoTool(s, srv, &mcp.Tool{Name: "list_threads", Description: dListThreads.F(l, trust)}, reads, s.listThreads)
	addRepoTool(s, srv, &mcp.Tool{Name: "get_diff", Description: dGetDiff.F(l, trust)}, reads, s.getDiff)
	addRepoTool(s, srv, &mcp.Tool{Name: "add_comment", Description: dAddComment.F(l)}, writes, s.addComment)
	addRepoTool(s, srv, &mcp.Tool{Name: "reply", Description: dReply.F(l)}, writes, s.reply)
	addRepoTool(s, srv, &mcp.Tool{Name: "mark_addressed", Description: dMarkAddressed.F(l)}, writes, s.markAddressed)
	addRepoTool(s, srv, &mcp.Tool{Name: "request_review", Description: dRequestReview.F(l)}, writes, s.requestReview)
	addRepoTool(s, srv, &mcp.Tool{Name: "wait_for_review", Description: dWaitForReview.F(l, trust)}, reads, s.waitForReview)
	addRepoTool(s, srv, &mcp.Tool{Name: "update_description", Description: dUpdateDescription.F(l)}, writes, s.updateDescription)
	addRepoTool(s, srv, &mcp.Tool{Name: "draft_reply", Description: dDraftReply.F(l, trust)}, writes, s.draftReply)
	addRepoTool(s, srv, &mcp.Tool{Name: "sync_reviews", Description: dSyncReviews.F(l)}, syncs, s.syncReviews)
	addTool(s, srv, &mcp.Tool{Name: "get_status", Description: dGetStatus.F(l)}, readsGitHub, s.getStatus)
	addRepoTool(s, srv, &mcp.Tool{Name: "propose_reviewers", Description: dProposeReviewers.F(l)}, writes, s.proposeReviewers)
	addRepoTool(s, srv, &mcp.Tool{Name: "get_approval", Description: dGetApproval.F(l)}, reads, s.getApproval)
	addTool(s, srv, &mcp.Tool{Name: "list_approvals", Description: dListApprovals.F(l)}, reads, s.listApprovals)
	addRepoTool(s, srv, &mcp.Tool{Name: "propose_review", Description: dProposeReview.F(l)}, writes, s.proposeReview)
	addRepoTool(s, srv, &mcp.Tool{Name: "get_openspec", Description: dGetOpenspec.F(l, trust)}, reads, s.getOpenspec)
	addRepoTool(s, srv, &mcp.Tool{Name: "list_messages", Description: dListMessages.F(l, trust)}, reads, s.listMessages)
	addRepoTool(s, srv, &mcp.Tool{Name: "post_message", Description: dPostMessage.F(l)}, writes, s.postMessage)
	addRepoTool(s, srv, &mcp.Tool{Name: "list_drafts", Description: dListDrafts.F(l, trust)}, reads, s.listDrafts)
	addRepoTool(s, srv, &mcp.Tool{Name: "wait_for_request", Description: dWaitForRequest.F(l)}, reads, s.waitForRequest)
	addRepoTool(s, srv, &mcp.Tool{Name: "take_request", Description: dTakeRequest.F(l, trust)}, writes, s.takeRequest)
	addRepoTool(s, srv, &mcp.Tool{Name: "finish_request", Description: dFinishRequest.F(l)}, writes, s.finishRequest)
	s.addEvents(srv)
	addRepoTool(s, srv, &mcp.Tool{Name: "set_change_refs", Description: dSetChangeRefs.F(l)}, writes, s.setChangeRefs)
	addRepoTool(s, srv, &mcp.Tool{Name: "set_base", Description: dSetBase.F(l)}, writes, s.setBase)
	addRepoTool(s, srv, &mcp.Tool{Name: "list_artifacts", Description: dListArtifacts.F(l)}, reads, s.listArtifacts)
	addRepoTool(s, srv, &mcp.Tool{Name: "get_artifact", Description: dGetArtifact.F(l)}, reads, s.getArtifact)
	addRepoTool(s, srv, &mcp.Tool{Name: "propose_artifact", Description: dProposeArtifact.F(l)}, writes, s.proposeArtifact)
	s.addOpenInTUI(srv)
	addRepoTool(s, srv, &mcp.Tool{Name: "group_approvals", Description: dGroupApprovals.F(l)}, writes, s.groupApprovals)
	if s.reposOn() {
		addTool(s, srv, &mcp.Tool{Name: "list_repos", Description: dListRepos.F(l)}, reads, s.listRepos)
	}
}

var (
	tNoApproval   = i18n.New("このサーバーでは承認を読めません", "This server cannot read approvals")
	errNoApproval = i18n.Errorf(tNoApproval)
)

var (
	tNoApprovalList   = i18n.New("このサーバーでは承認待ちの一覧を読めません", "This server cannot read the list of approvals waiting")
	errNoApprovalList = i18n.Errorf(tNoApprovalList)
)

// listApprovals is the server's repository's approvals, read only: no write is counted
// (approval-list design.md 1 章). The list cuts itself to what fits (readmodel.ApprovalListInLane).
func (s *Server) listApprovals(ctx context.Context, _ actor.Actor, in ListApprovalsInput) (readmodel.ApprovalList, error) {
	// The lane narrows (the server's lane is no default: an agent sees the others' too).
	if in.Lane != "" && !review.ValidLane(in.Lane) {
		return readmodel.ApprovalList{}, &app.InputError{Field: "lane", Err: review.ErrBadLane}
	}
	f, err := s.readFace(ctx, in.Repo)
	if err != nil {
		return readmodel.ApprovalList{}, err
	}
	if f.ApprovalList == nil {
		return readmodel.ApprovalList{}, errNoApprovalList
	}
	return f.ApprovalList.ListAt(ctx, "", versionOf(in.SchemaVersion), review.Lane(in.Lane))
}

func (s *Server) getApproval(ctx context.Context, _ actor.Actor, in ApprovalInput) (repoCall[readmodel.Approval], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.Approval, error) {
		if f.Approval == nil {
			return readmodel.Approval{}, errNoApproval
		}
		return f.Approval.ShowAt(ctx, in.Change, versionOf(in.SchemaVersion))
	})
}

// ListReposInput is list_repos's input: none.
type ListReposInput struct{}

// listRepos is the repositories the user allowed (design-mcp.md 2.1): read only, counted
// in no write limit.
func (s *Server) listRepos(ctx context.Context, _ actor.Actor, _ ListReposInput) (readmodel.MCPRepos, error) {
	return s.Repos.List(ctx)
}

func (s *Server) proposeReviewers(ctx context.Context, by actor.Actor, in ProposeReviewersInput) (repoCall[readmodel.ProposeResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.ProposeResult, error) {
		names := in.Reviewers
		if names == nil {
			names = []string{}
		}
		c, err := f.Agent.Review.ProposeReviewers(ctx, by, in.Change, names)
		if err != nil {
			return readmodel.ProposeResult{}, err
		}
		d, err := f.Agent.Query.Detail(ctx, by, string(c.ID))
		return readmodel.ProposeResult{Change: d}, err
	})
}

// setChangeRefs puts or takes away the change's references outside (#216,
// openspec/changes/archive/2026-12-18-change-refs design.md 7.1). The writer is the server's (by), never the
// input's. The result is read without git, so a closed change or a pull request not
// fetched still answers.
func (s *Server) setChangeRefs(ctx context.Context, by actor.Actor, in SetRefsInput) (repoCall[readmodel.RefsResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.RefsResult, error) {
		c, err := f.Agent.Review.SetRefs(ctx, by, in.Change, app.RefsInputOf(in.Refs))
		if err != nil {
			return readmodel.RefsResult{}, err
		}
		sum, err := f.Agent.Query.Summary(ctx, by, string(c.ID))
		return readmodel.RefsResult{Change: sum}, err
	})
}

// setBase changes the base of the change, before its pull request only (app.Review.SetBase
// refuses the rest). The writer is the server's (by), never the input's.
func (s *Server) setBase(ctx context.Context, by actor.Actor, in SetBaseInput) (repoCall[readmodel.SetBaseResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.SetBaseResult, error) {
		c, err := f.Agent.Review.SetBase(ctx, by, in.Change, in.Base)
		if err != nil {
			return readmodel.SetBaseResult{}, err
		}
		sum, err := f.Agent.Query.Summary(ctx, by, string(c.ID))
		return readmodel.SetBaseResult{Change: sum}, err
	})
}

// groupApprovals makes the agent's group of approvals (#213, design-store.md 3 章): the
// repository is opened to write for the first item's branch (a bare form's worktree);
// every item is read in its store, one not found refused naming which. The writer is the
// server's (by), never the input's. Nothing reaches GitHub.
func (s *Server) groupApprovals(ctx context.Context, by actor.Actor, in GroupApprovalsInput) (repoCall[readmodel.GroupCreated], error) {
	if len(in.Items) == 0 || len(in.Items) > review.MaxGroupItems {
		return repoCall[readmodel.GroupCreated]{}, &app.InputError{Field: "items", Err: review.ErrGroupTooMany}
	}
	lane, err := s.lane(in.LaneArg)
	if err != nil {
		return repoCall[readmodel.GroupCreated]{}, err
	}
	return inRepo(Target{Change: in.Items[0].Change}, func(f Face) (readmodel.GroupCreated, error) {
		return f.Agent.Review.GroupApprovals(ctx, by, groupInputOf(in.Items, in.Reason, lane))
	})
}

// groupInputOf is the use case's input of items, reason and lane (design-store.md 3.1;
// `yugao approval group` reads the same JSON).
func groupInputOf(items []GroupItemInput, reason string, lane review.Lane) app.GroupInput {
	out := app.GroupInput{Items: make([]review.GroupItemIn, len(items)), Reason: reason, Lane: lane}
	for i, it := range items {
		out.Items[i] = review.GroupItemIn{Change: it.Change, Kind: it.Kind, Label: it.Group}
	}
	return out
}

// proposeReview puts or takes away the agent's proposal of the review (design.md 7 章):
// nothing is asked of GitHub. The writer is the server's (by), never the input's.
func (s *Server) proposeReview(ctx context.Context, by actor.Actor, in ProposeReviewInput) (repoCall[readmodel.ReviewProposalResult], error) {
	if in.Discard && (in.Event != "" || in.SendMode != "" || in.Reason != "" || in.Body != "" || in.Request != "") {
		return repoCall[readmodel.ReviewProposalResult]{}, &app.InputError{Field: "discard", Err: errDiscardWithProposal}
	}
	lane, err := s.lane(in.LaneArg)
	if err != nil {
		return repoCall[readmodel.ReviewProposalResult]{}, err
	}
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.ReviewProposalResult, error) {
		if in.Discard {
			id, err := f.Agent.Review.DiscardReviewProposal(ctx, by, in.Change)
			if err != nil {
				return readmodel.ReviewProposalResult{}, err
			}
			return readmodel.ReviewProposalDiscarded(string(id)), nil
		}
		p, err := f.Agent.Review.ProposeReview(ctx, by, lane, in.Change,
			app.ProposeReviewInput{Event: in.Event, SendMode: in.SendMode, Reason: in.Reason, Body: in.Body, Request: in.Request})
		if err != nil {
			return readmodel.ReviewProposalResult{}, err
		}
		if p.ProposedBy == "" { // only a body: the kind's proposal is as it was
			return readmodel.ReviewProposalResult{ChangeID: string(p.ChangeID), BodyDrafted: true}, nil
		}
		out := readmodel.ReviewProposalResultOf(p)
		out.BodyDrafted = in.Body != ""
		return out, nil
	})
}

// listMessages reads the conversation with the user (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 3.1): without a configured command's answer (agent:ask), which may carry
// text not handed to the agent (app.Query.Messages).
//
// wait_sec above 0 waits for the user's message (design-wait.md 2 章): it takes a place of
// the waits (maxWaits) and is not a write.
func (s *Server) listMessages(ctx context.Context, by actor.Actor, in ListMessagesInput) (repoCall[readmodel.Messages], error) {
	wait := 0
	if in.WaitSec != nil {
		wait = *in.WaitSec
		if wait < 0 || wait > int(app.MaxMessageWait/time.Second) {
			return repoCall[readmodel.Messages]{}, &app.InputError{Field: "wait_sec", Err: errEventsWait}
		}
	}
	t := Target{Change: in.Change, Thread: in.Thread}
	if wait == 0 {
		return inRepo(t, func(f Face) (readmodel.Messages, error) {
			return f.Agent.Query.ThreadMessages(ctx, by, in.Change, in.Thread, in.After)
		})
	}
	leave, ok := s.busy.enter(waitsKey, maxWaits)
	if !ok {
		return repoCall[readmodel.Messages]{}, errTooManyWaits
	}
	return repoCall[readmodel.Messages]{at: t, leave: leave, run: func(f Face) (readmodel.Messages, error) {
		return f.Agent.Query.WaitThreadMessages(ctx, by, in.Change, in.Thread, in.After, time.Duration(wait)*time.Second)
	}}, nil
}

// postMessage says something in the conversation, as the server's writer (by), never the
// input's.
func (s *Server) postMessage(ctx context.Context, by actor.Actor, in PostMessageInput) (repoCall[readmodel.MessageResult], error) {
	return inRepo(Target{Change: in.Change, Thread: in.Thread}, func(f Face) (readmodel.MessageResult, error) {
		m, err := f.Agent.Review.Say(ctx, by, app.SayInput{Change: in.Change, Body: in.Body, Path: in.Path, Line: in.Line, Thread: in.Thread})
		if err != nil {
			return readmodel.MessageResult{}, err
		}
		return readmodel.MessageResult{ChangeID: string(m.ChangeID), Message: readmodel.MessageOf(m)}, nil
	})
}

// listDrafts reads the drafts and proposals of the threads handed to the agent (the others
// are counted only, app.Query.Drafts).
func (s *Server) listDrafts(ctx context.Context, by actor.Actor, in ListDraftsInput) (repoCall[readmodel.Drafts], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.Drafts, error) {
		return f.Agent.Query.Drafts(ctx, by, in.Change)
	})
}

var (
	tRequestTimeoutRange   = i18n.New("1〜600 です", "it is 1 to 600")
	errRequestTimeoutRange = i18n.Errorf(tRequestTimeoutRange)
)

// waitForRequest waits for a request the user queued (design-agent.md 3.1). It is not a
// write: it is not counted.
func (s *Server) waitForRequest(ctx context.Context, by actor.Actor, in WaitRequestInput) (repoCall[readmodel.RequestWait], error) {
	timeout := app.DefaultWait
	if in.TimeoutSec != nil {
		sec := *in.TimeoutSec
		if sec < 1 || sec > int(app.MaxRequestWait/time.Second) {
			return repoCall[readmodel.RequestWait]{}, &app.InputError{Field: "timeout_sec", Err: errRequestTimeoutRange}
		}
		timeout = time.Duration(sec) * time.Second
	}
	// The lane narrows (the server's lane is no default, as list_approvals).
	if in.Lane != "" && !review.ValidLane(in.Lane) {
		return repoCall[readmodel.RequestWait]{}, &app.InputError{Field: "lane", Err: review.ErrBadLane}
	}
	leave, ok := s.busy.enter(waitsKey, maxWaits)
	if !ok {
		return repoCall[readmodel.RequestWait]{}, errTooManyWaits
	}
	return repoCall[readmodel.RequestWait]{at: Target{Change: in.Change}, leave: leave, run: func(f Face) (readmodel.RequestWait, error) {
		return f.Agent.Query.WaitRequests(ctx, by, app.RequestFilter{Change: in.Change, Lane: review.Lane(in.Lane)}, timeout)
	}}, nil
}

// takeRequest takes a queued request as the server's writer and answers it with its
// threads as the agent may read them; when they do not fit, without them, and then without
// its old drafts.
func (s *Server) takeRequest(ctx context.Context, by actor.Actor, in TakeRequestInput) (repoCall[readmodel.RequestTaken], error) {
	return inRepo(Target{}, func(f Face) (readmodel.RequestTaken, error) {
		if _, err := f.Agent.Review.Take(ctx, by, in.Request); err != nil {
			return readmodel.RequestTaken{}, err
		}
		out, err := f.Agent.Query.RequestTaken(ctx, by, in.Request)
		if err != nil {
			return out, err
		}
		if _, err := result(out, maxOutput); errors.Is(err, errTooLarge) {
			out.Threads, out.ThreadsOmitted = []readmodel.Thread{}, true
			if _, err := result(out, maxOutput); errors.Is(err, errTooLarge) {
				out.OldDrafts, out.OldDraftsHint = nil, ""
			}
		}
		return out, nil
	})
}

// finishRequest ends the request the server's writer took.
func (s *Server) finishRequest(ctx context.Context, by actor.Actor, in FinishRequestInput) (repoCall[readmodel.RequestUpdate], error) {
	return inRepo(Target{}, func(f Face) (readmodel.RequestUpdate, error) {
		r, err := f.Agent.Review.Finish(ctx, by, app.FinishInput{Request: in.Request, Result: in.Result, Note: in.Note, Commit: in.Commit})
		if err != nil {
			return readmodel.RequestUpdate{}, err
		}
		return readmodel.RequestUpdate{Request: readmodel.RequestOf(r, 0, "", review.Refs{}, s.Now())}, nil
	})
}

var (
	tNoStatus   = i18n.New("このサーバーでは状態を読めません", "This server cannot read the status")
	errNoStatus = i18n.Errorf(tNoStatus)
)

func (s *Server) getStatus(ctx context.Context, _ actor.Actor, in StatusInput) (readmodel.Status, error) {
	var status *app.Status
	if in.Repo == "" && s.reposOn() && !s.hasHome() {
		// Outside a repository: every repository allowed (design-mcp.md 2.2).
		st, err := s.Repos.FolderStatus(ctx)
		if err != nil {
			return readmodel.Status{}, err
		}
		status = st
	} else {
		f, err := s.readFace(ctx, in.Repo)
		if err != nil {
			return readmodel.Status{}, err
		}
		status = f.Status
	}
	if status == nil {
		return readmodel.Status{}, errNoStatus
	}
	st, err := status.ReadWith(ctx, app.StatusAsk{Reviews: in.Reviews, Planned: in.Planned, Watchers: in.Watchers, Author: in.Author})
	if errors.Is(err, app.ErrStatusBadAuthor) {
		return st, &app.InputError{Field: "author", Err: err}
	}
	return st, err
}

var (
	tNoSync   = i18n.New("このサーバーでは取り込めません", "This server cannot fetch from GitHub")
	errNoSync = i18n.Errorf(tNoSync)
)

func (s *Server) syncReviews(ctx context.Context, by actor.Actor, in SyncInput) (repoCall[readmodel.SyncResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.SyncResult, error) {
		if f.Agent.Sync == nil {
			return readmodel.SyncResult{}, errNoSync
		}
		res, err := f.Agent.Sync.SyncPR(ctx, by, in.Change, app.SyncOptions{})
		var lim *app.AgentLimitError
		if errors.As(err, &lim) && lim.RetryAfter > 0 {
			return readmodel.SyncResult{}, fmt.Errorf("%s (retry_after_sec: %d)", lim.Message, int(lim.RetryAfter.Seconds()+0.999))
		}
		return res, err
	})
}

func nextAction(c readmodel.ChangeSummary) string {
	return readmodel.NextActionOf(c)
}

func (s *Server) draftReply(ctx context.Context, by actor.Actor, in DraftReplyInput) (repoCall[readmodel.ThreadResult], error) {
	use, why := app.DraftUseOf(app.DraftGiven{Thread: in.Thread != "", Body: in.Body != "", Plan: in.Plan != "",
		Place:   in.Path != "" || in.Line != 0 || in.StartLine != 0 || in.Side != "",
		Rewrite: in.NewTitle != nil || in.NewBody != nil || in.Base != "",
		Discard: in.Discard, Reason: in.Reason != "", Request: in.Request != ""})
	if why != app.DraftTaken {
		return repoCall[readmodel.ThreadResult]{}, draftRefused(why)
	}
	return inRepo(Target{Change: in.Change, Thread: in.Thread}, func(f Face) (readmodel.ThreadResult, error) {
		thread := in.Thread
		switch use {
		case app.DraftUseWithdraw:
			// Withdrawn or only suggested: the thread's reply_draft tells (null, or
			// withdraw_suggested).
			if _, err := f.Agent.Review.WithdrawDraft(ctx, by, app.WithdrawInput{Thread: in.Thread, Reason: in.Reason, Request: in.Request}); err != nil {
				return readmodel.ThreadResult{}, err
			}
		case app.DraftUsePlace:
			th, _, err := f.Agent.Review.DraftReplyAt(ctx, by, app.DraftAtInput{Change: in.Change, Path: in.Path, Line: in.Line,
				StartLine: in.StartLine, Side: in.Side, Body: in.Body, Request: in.Request})
			if err != nil {
				return readmodel.ThreadResult{}, err
			}
			thread = string(th.ID)
		case app.DraftUseRewrite:
			if err := f.Agent.Review.DraftRewrite(ctx, by, app.RewriteInput{Thread: in.Thread, Plan: in.Plan, NewTitle: in.NewTitle,
				NewBody: in.NewBody, Base: in.Base, Request: in.Request}); err != nil {
				return readmodel.ThreadResult{}, err
			}
		default:
			if _, err := f.Agent.Review.DraftReplyFor(ctx, by, in.Thread, in.Body, in.Plan, in.Request); err != nil {
				return readmodel.ThreadResult{}, err
			}
		}
		view, err := f.Agent.Query.Thread(ctx, by, thread)
		return readmodel.ThreadResult{Thread: view}, err
	})
}

var (
	tPRAlone     = i18n.New("pr はほかの入力 (head・base・title・body) と一緒には渡せません", "pr cannot be given with the other inputs (head, base, title, body)")
	tNeedTitle   = i18n.New("title が要ります", "title is required")
	errPRAlone   = i18n.Errorf(tPRAlone)
	errNeedTitle = i18n.Errorf(tNeedTitle)
)

func (s *Server) startReview(ctx context.Context, by actor.Actor, in StartReviewInput) (repoCall[readmodel.ChangeResult], error) {
	// The input is checked before the repository is opened (its store made).
	switch {
	case in.PR != 0 && (in.Head != "" || in.Base != "" || in.Title != "" || in.Body != ""):
		return repoCall[readmodel.ChangeResult]{}, errPRAlone
	case in.PR == 0 && in.Title == "":
		return repoCall[readmodel.ChangeResult]{}, errNeedTitle
	case in.PR != 0 && !review.ValidPRNumber(in.PR):
		return repoCall[readmodel.ChangeResult]{}, &app.InputError{Field: "pr", Err: review.ErrBadPRNumber}
	}
	// Checked whether or not the call makes anything wait (a start of one's own branch
	// makes none).
	lane, err := s.lane(in.LaneArg)
	if err != nil {
		return repoCall[readmodel.ChangeResult]{}, err
	}
	return inRepo(Target{Head: in.Head, PR: in.PR}, func(f Face) (readmodel.ChangeResult, error) {
		var (
			c   review.Change
			err error
		)
		if in.PR != 0 {
			// Another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3).
			if f.Agent.Sync == nil {
				return readmodel.ChangeResult{}, errNoSync
			}
			c, _, err = f.Agent.Sync.StartTheirs(ctx, by, lane, in.PR, nil)
		} else {
			c, err = f.Agent.Review.StartReview(ctx, by, app.StartInput{Head: in.Head, Base: in.Base, Title: in.Title, Body: in.Body})
		}
		if err != nil {
			return readmodel.ChangeResult{}, err
		}
		sum, err := f.Agent.Query.Summary(ctx, by, string(c.ID))
		if err != nil {
			return readmodel.ChangeResult{}, err
		}
		out := readmodel.ChangeResult{Change: sum, NextAction: nextAction(sum)}
		if in.PR == 0 {
			// (The review is started: what git cannot tell of the bases is no failure.)
			bases, _ := f.Agent.Query.BaseChoices(ctx, by, string(c.ID), false)
			out.BaseCandidates = bases.Near()
		}
		return out, nil
	})
}

// getOpenspec reads the openspec changes the review names, as `yugao openspec --json`
// does (app.ReadOpenspec): read only, counted in no write limit.
func (s *Server) getOpenspec(ctx context.Context, by actor.Actor, in GetOpenspecInput) (repoCall[readmodel.OpenspecResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.OpenspecResult, error) {
		return app.ReadOpenspec(ctx, f.Agent.Query, by, app.OpenspecInput{Change: in.Change, Name: in.Name, File: in.File})
	})
}

// listArtifacts and getArtifact read the copies of the pull request's artifacts, as `yugao
// artifact --json` does: the agent's user's own and those handed to it (app.Query.Artifacts).
func (s *Server) listArtifacts(ctx context.Context, by actor.Actor, in ChangeInput) (repoCall[readmodel.Artifacts], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.Artifacts, error) {
		return f.Agent.Query.Artifacts(ctx, by, in.Change)
	})
}

func (s *Server) getArtifact(ctx context.Context, by actor.Actor, in GetArtifactInput) (repoCall[readmodel.ArtifactOne], error) {
	if (in.Number != 0) == (in.Draft != "") {
		return repoCall[readmodel.ArtifactOne]{}, &app.InputError{Field: "number", Err: errArtifactWhich}
	}
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.ArtifactOne, error) {
		if in.Draft != "" {
			d, err := f.Agent.Query.ArtifactDraft(ctx, by, in.Change, in.Draft)
			if err != nil {
				return readmodel.ArtifactOne{}, err
			}
			return readmodel.ArtifactOne{Draft: &d}, nil
		}
		a, err := f.Agent.Query.Artifact(ctx, by, in.Change, in.Number)
		if err != nil {
			return readmodel.ArtifactOne{}, err
		}
		return readmodel.ArtifactOne{Artifact: &a}, nil
	})
}

// proposeArtifact puts or withdraws the proposal of an artifact, as `yugao artifact
// propose` does (app.Review.ProposeArtifact): the store alone is written.
func (s *Server) proposeArtifact(ctx context.Context, by actor.Actor, in ProposeArtifactInput) (repoCall[readmodel.ArtifactProposed], error) {
	if in.Withdraw && in.Body != "" {
		return repoCall[readmodel.ArtifactProposed]{}, &app.InputError{Field: "withdraw", Err: errArtifactWithdrawBody}
	}
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.ArtifactProposed, error) {
		if in.Withdraw {
			return f.Agent.Review.WithdrawArtifact(ctx, by, in.Change, in.Name)
		}
		return f.Agent.Review.ProposeArtifact(ctx, by, app.ArtifactInput{Change: in.Change, Name: in.Name, Body: in.Body})
	})
}

func (s *Server) getReview(ctx context.Context, by actor.Actor, in ChangeInput) (repoCall[readmodel.DetailResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.DetailResult, error) {
		d, err := f.Agent.Query.Detail(ctx, by, in.Change)
		return readmodel.DetailResult{Change: d, NextAction: nextAction(d.ChangeSummary)}, err
	})
}

// listThreads lists the threads. Past the result's limit, the largest plans' bodies are left
// out (fitThreads); with thread, the way to read those, none is: it is refused instead.
func (s *Server) listThreads(ctx context.Context, by actor.Actor, in ListThreadsInput) (repoCall[readmodel.ThreadsResult], error) {
	return inRepo(Target{Change: in.Change, Thread: in.Thread}, func(f Face) (readmodel.ThreadsResult, error) {
		ths, err := f.Agent.Query.Threads(ctx, by, in.Change, app.ThreadFilter{State: in.State, NeedsAgent: in.NeedsAgent, Origin: in.Origin, Thread: in.Thread})
		if err != nil {
			return readmodel.ThreadsResult{}, err
		}
		out := readmodel.ThreadsResult{Threads: ths}
		if in.Thread == "" {
			out.Threads = fitThreads(ths, maxOutput)
		} else if _, err := result(out, maxOutput); errors.Is(err, errTooLarge) {
			return readmodel.ThreadsResult{}, errTooLargeThread
		}
		return out, nil
	})
}

func (s *Server) addComment(ctx context.Context, by actor.Actor, in AddCommentInput) (repoCall[readmodel.ThreadResult], error) {
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.ThreadResult, error) {
		th, err := f.Agent.Review.AddComment(ctx, by, app.CommentInput{Change: in.Change, Body: in.Body, Path: in.Path, Side: in.Side,
			StartLine: in.StartLine, Line: in.Line})
		if err != nil {
			return readmodel.ThreadResult{}, err
		}
		view, err := f.Agent.Query.Thread(ctx, by, string(th.ID))
		return readmodel.ThreadResult{Thread: view}, err
	})
}

func (s *Server) reply(ctx context.Context, by actor.Actor, in ReplyInput) (repoCall[readmodel.CommentResult], error) {
	return inRepo(Target{Thread: in.Thread}, func(f Face) (readmodel.CommentResult, error) {
		cm, err := f.Agent.Review.Reply(ctx, by, in.Thread, in.Body)
		if err != nil {
			return readmodel.CommentResult{}, err
		}
		return readmodel.CommentResult{Comment: readmodel.FromComment(cm)}, nil
	})
}

func (s *Server) markAddressed(ctx context.Context, by actor.Actor, in MarkAddressedInput) (repoCall[readmodel.AddressedResult], error) {
	return inRepo(Target{Thread: in.Thread}, func(f Face) (readmodel.AddressedResult, error) {
		th, err := f.Agent.Review.MarkAddressed(ctx, by, in.Thread, in.Commits, in.Body)
		if err != nil {
			return readmodel.AddressedResult{}, err
		}
		view, err := f.Agent.Query.Thread(ctx, by, string(th.ID))
		if err != nil {
			return readmodel.AddressedResult{}, err
		}
		sum, err := f.Agent.Query.Summary(ctx, by, string(th.ChangeID))
		return readmodel.AddressedResult{Thread: view, NextAction: nextAction(sum)}, err
	})
}

func (s *Server) requestReview(ctx context.Context, by actor.Actor, in RequestReviewInput) (repoCall[readmodel.RequestResult], error) {
	lane, err := s.lane(in.LaneArg)
	if err != nil {
		return repoCall[readmodel.RequestResult]{}, err
	}
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.RequestResult, error) {
		c, warnings, err := f.Agent.Review.RequestReview(ctx, by, lane, in.Change, in.Message)
		if err != nil {
			return readmodel.RequestResult{}, err
		}
		sum, err := f.Agent.Query.Summary(ctx, by, string(c.ID))
		return readmodel.RequestResult{Change: sum, Warnings: readmodel.FromWarnings(warnings), NextAction: nextAction(sum)}, err
	})
}

var (
	tTimeoutRange   = i18n.New("1〜1800 です", "it is 1 to 1800")
	errTimeoutRange = i18n.Errorf(tTimeoutRange)

	// tWaitCut is put before next_action when fitWait cut the threads.
	tWaitCut = i18n.New("スレッドが多くて全部は返せません。list_threads を needs_agent: true で読んでください。%s",
		"There are too many threads to return them all. Read list_threads with needs_agent: true. %s")
)

func (s *Server) waitForReview(ctx context.Context, by actor.Actor, in WaitInput) (repoCall[readmodel.WaitResult], error) {
	timeout := app.DefaultWait
	if in.TimeoutSec != nil {
		sec := *in.TimeoutSec
		if sec < 1 || sec > int(app.MaxWait/time.Second) {
			return repoCall[readmodel.WaitResult]{}, &app.InputError{Field: "timeout_sec", Err: errTimeoutRange}
		}
		timeout = time.Duration(sec) * time.Second
	}
	leave, ok := s.busy.enter(waitsKey, maxWaits)
	if !ok {
		return repoCall[readmodel.WaitResult]{}, errTooManyWaits
	}
	// Another repository's store is waited on as it is: none is made (design.md 3 章).
	return repoCall[readmodel.WaitResult]{at: Target{Change: in.Change}, leave: leave, run: func(f Face) (readmodel.WaitResult, error) {
		res, err := f.Agent.Query.Wait(ctx, by, in.Change, timeout, app.WaitOptions{AfterPublish: in.AfterPublish})
		if err != nil {
			return res, err
		}
		return fitWaitIn(s.Lang, res), nil
	}}, nil
}

// fitWaitIn is res cut to fit in a result: the turn is the agent's now and stays so, so a
// result over the limit must not be refused, or the agent could never take its turn. The
// threads that need the agent are kept first; when even they do not fit, none is. The
// words put before next_action are in l.
func fitWaitIn(l i18n.Lang, res readmodel.WaitResult) readmodel.WaitResult {
	if _, err := result(res, maxOutput); !errors.Is(err, errTooLarge) {
		return res
	}
	res.Truncated = true
	res.NextAction = tWaitCut.F(l, res.NextAction)
	kept := []readmodel.Thread{}
	for _, th := range res.Threads {
		if th.NeedsAgent {
			kept = append(kept, th)
		}
	}
	res.Threads = kept
	if _, err := result(res, maxOutput); errors.Is(err, errTooLarge) {
		res.Threads = []readmodel.Thread{}
	}
	return res
}

func (s *Server) updateDescription(ctx context.Context, by actor.Actor, in UpdateDescriptionInput) (repoCall[readmodel.DescribeResult], error) {
	if in.Discard && (in.Title != nil || in.Body != nil || in.Stack != nil) {
		return repoCall[readmodel.DescribeResult]{}, &app.InputError{Field: "discard", Err: errDiscardWithText}
	}
	lane, err := s.lane(in.LaneArg)
	if err != nil {
		return repoCall[readmodel.DescribeResult]{}, err
	}
	return inRepo(Target{Change: in.Change}, func(f Face) (readmodel.DescribeResult, error) {
		if in.Discard {
			if err := f.Agent.Review.DiscardEdit(ctx, by, in.Change); err != nil {
				return readmodel.DescribeResult{}, err
			}
			return f.Agent.Query.Describe(ctx, by, in.Change)
		}
		var c review.Change
		var err error
		if in.Stack != nil {
			c, err = f.Agent.Review.ProposeStack(ctx, by, lane, in.Change, app.ProposeStackInput{Choice: *in.Stack, Title: in.Title, Body: in.Body})
		} else {
			c, err = f.Agent.Review.UpdateDescription(ctx, by, lane, in.Change, in.Title, in.Body)
		}
		if err != nil {
			return readmodel.DescribeResult{}, err
		}
		return f.Agent.Query.Describe(ctx, by, string(c.ID))
	})
}
