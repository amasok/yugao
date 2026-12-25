package readmodel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Approval is what `yugao approval show --json` and the MCP tool get_approval print: the
// confirmation screens the TUI would open on a change, built from the local stage of the
// same screens (store, git and settings only), and the approval last recorded
// (openspec/changes/archive/2026-12-07-approval-show design-output.md 1 章). It is read only: nothing in it
// is checked on GitHub, and the record's signature is not checked. Within one
// SchemaVersion no key is removed or renamed and no meaning or set of values changes.
// Version 2 (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3 章) adds the screen edit_pr, the
// operation update_pr and left_to_tui pr_text; version 1 is still written on request,
// without the edit_pr screens (counted in HiddenScreens). Version 3 (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 8 章) adds the screen artifact_pr, the
// operation put_artifact and left_to_tui artifact_on_github; versions 1 and 2 are written
// without them (the screen counted in HiddenScreens, the operations in the record's
// HiddenOps).
type Approval struct {
	SchemaVersion int               `json:"schema_version"`
	ReadAt        time.Time         `json:"read_at"`
	Status        string            `json:"status"` // ApprovalOK, ApprovalNoData, ...
	Reason        termsafe.Text     `json:"reason,omitempty"`
	Change        *ApprovalChange   `json:"change,omitempty"`
	Screens       []ApprovalScreen  `json:"screens"`
	Recorded      *ApprovalRecorded `json:"recorded,omitempty"`
	// HiddenScreens counts the screens left out for being of a kind the version asked for
	// does not have (version 1: edit_pr; versions 1 and 2: artifact_pr).
	HiddenScreens int `json:"hidden_screens,omitempty"`
	// Lane is the change's lane (#221; "" for none). An item of approval list that waits
	// in a group shows the group's lane instead (approval_group.lane).
	Lane string `json:"lane"`
}

// ApprovalSchemaVersion is the version of Approval's shape (and of ApprovalList's) written
// when none is asked for.
const ApprovalSchemaVersion = 3

// WebSchemaVersion is the version the browser's list is read at: `yugao web` approves no
// artifact_pr (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 5 章), so its items are not
// listed there.
const WebSchemaVersion = 2

// ErrSchemaVersion is a schema version asked for that is none of 1, 2 and 3.
var ErrSchemaVersion = i18n.Errorf(tSchemaVersion)

// CheckSchemaVersion is nil for a version approval show and approval list write (1, 2 or 3).
func CheckSchemaVersion(v int) error {
	if v >= 1 && v <= ApprovalSchemaVersion {
		return nil
	}
	return ErrSchemaVersion
}

// The statuses of an approval's reading (the status's, but missing).
const (
	ApprovalOK         = "ok"
	ApprovalNoData     = "nodata"
	ApprovalOlder      = "older"
	ApprovalNewer      = "newer"
	ApprovalUnreadable = "unreadable"
)

// The confirmation screens (kind) and the keys that open them in the TUI.
const (
	ScreenPublish = "publish_pr"
	ScreenRespond = "respond_pr"
	ScreenMerge   = "merge_pr"
	ScreenReview  = "review_pr"
	// ScreenEdit rewrites a published pull request's title and body (openspec/changes/archive/2026-12-15-pr-edit).
	ScreenEdit = "edit_pr"
	// ScreenLink links one's own change to the user's own pull request an agent proposed
	// (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 3 章, version 2).
	ScreenLink = "link_pr"
	// ScreenArtifact puts an artifact on one's own pull request (#387,
	// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章, version 3). It waits in no group and
	// the browser does not approve it. In approval show and approval list it is one screen a
	// change (its key opens the artifacts, where each proposal has its own confirmation).
	ScreenArtifact = "artifact_pr"
)

// ScreenKey is the TUI's key of a screen.
func ScreenKey(kind string) string {
	switch kind {
	case ScreenPublish:
		return "P"
	case ScreenMerge:
		return "M"
	case ScreenEdit:
		return "E"
	case ScreenLink:
		return "B"
	case ScreenAlignBase:
		return "b"
	case ScreenArtifact:
		return "a"
	}
	return "S"
}

// What the TUI checks on GitHub when it opens a screen (left_to_tui).
const (
	LeftViewer          = "viewer"
	LeftRemoteBranch    = "remote_branch"
	LeftReviewerIDs     = "reviewer_ids"
	LeftPRLinkSignature = "pr_link_signature"
	LeftThreadsOnGitHub = "threads_on_github"
	LeftMergeConditions = "merge_conditions"
	LeftPendingReview   = "pending_review"
	// LeftPRText: the TUI reads GitHub's title and body again (edit_pr, version 2).
	LeftPRText = "pr_text"
	// LeftPRAuthor and LeftPRHead: the TUI reads again whether the pull request is the
	// viewer's, and its head (link_pr, version 2).
	LeftPRAuthor = "pr_author"
	LeftPRHead   = "pr_head"
	// LeftArtifactOnGitHub: the TUI reads the pull request's artifacts and its head again:
	// what is replaced and the commit the artifact is tied to (artifact_pr, version 3).
	LeftArtifactOnGitHub = "artifact_on_github"
)

// The bounds of an approval's output (design.md 4.3).
const (
	MaxApprovalBody    = 4 << 10  // bytes of one text's body
	MaxApprovalPRBody  = 16 << 10 // bytes of the pull request's body
	MaxApprovalItems   = 50       // sends of one screen
	MaxApprovalCommits = 100
	MaxApprovalOutput  = 512 << 10 // bytes of the whole, as JSON (the MCP server's bound)
	maxApprovalText    = 256       // characters of a branch, path, oid or label
	maxApprovalNote    = 1 << 10   // bytes of a warning or a message
	maxApprovalNotes   = 50
)

// ApprovalChange is the change the screens are of (washed as CrossRow is).
type ApprovalChange struct {
	ChangeID string        `json:"change_id"`
	Role     string        `json:"role"` // mine, theirs
	Head     termsafe.Text `json:"head"`
	Base     termsafe.Text `json:"base"`
	Turn     string        `json:"turn"`
	State    string        `json:"state"`
	PRNumber int           `json:"pr_number,omitempty"`
}

// ApprovalScreen is one confirmation screen the TUI may open on the change. When it does
// not open (Opens false), only WhyNot is given: its contents are not shown.
type ApprovalScreen struct {
	Kind   string          `json:"kind"`
	TUIKey string          `json:"tui_key"`
	Opens  bool            `json:"opens"`
	WhyNot []termsafe.Text `json:"why_not,omitempty"`

	Reapprove *bool           `json:"reapprove,omitempty"`
	Changed   []termsafe.Text `json:"changed,omitempty"` // publish_pr approved again: what changed (the viewer not compared)
	// AsOf is when the values last read from GitHub (the store's copy) were read.
	AsOf            *time.Time      `json:"as_of,omitempty"`
	CheckedOnGitHub *bool           `json:"checked_on_github,omitempty"` // false but for the browser's link_pr (read on GitHub)
	LeftToTUI       []string        `json:"left_to_tui,omitempty"`
	Repo            termsafe.Text   `json:"repo,omitempty"`
	PRNumber        int             `json:"pr_number,omitempty"`
	Push            *ApprovalPush   `json:"push,omitempty"`
	Sends           []ApprovalSend  `json:"sends,omitempty"`
	MoreItems       int             `json:"more_items,omitempty"`
	HiddenItems     *int            `json:"hidden_items,omitempty"`
	Warnings        []termsafe.Text `json:"warnings,omitempty"`
	// Link is the proposal of linking the change to the user's own pull request
	// (link_pr): its values as the proposal's row holds them, not checked on GitHub.
	Link *ApprovalLink `json:"link,omitempty"`
	// ApprovalGroup is the agent's group of approvals the screen waits in (#213,
	// openspec/changes/archive/2026-12-19-approval-groups design-ui.md 4.2), nil for none.
	ApprovalGroup *ApprovalScreenGroup `json:"approval_group,omitempty"`
}

// ApprovalLink is a link proposal as link_pr shows it before the TUI reads GitHub again
// (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 3 章). HeadOID is the head's when it was
// proposed.
type ApprovalLink struct {
	Title      termsafe.Text `json:"title"`
	Head       termsafe.Text `json:"head"`
	Base       termsafe.Text `json:"base"`
	HeadOID    string        `json:"head_oid"`
	Author     termsafe.Text `json:"author"`
	ProposedBy string        `json:"proposed_by"`
	ProposedAt time.Time     `json:"proposed_at"`
}

// ApprovalPush is what a screen pushes.
type ApprovalPush struct {
	Remote  termsafe.Text `json:"remote"`
	PushURL termsafe.Text `json:"push_url"` // its userinfo hidden
	Head    termsafe.Text `json:"head"`
	HeadOID string        `json:"head_oid"`
	Base    termsafe.Text `json:"base,omitempty"`
	BaseRef termsafe.Text `json:"base_ref,omitempty"`
	BaseOID string        `json:"base_oid,omitempty"`
	// Estimated: the screen to respond compares the head with the remote-tracking ref, not
	// with GitHub's branch (the TUI asks GitHub).
	Estimated    bool              `json:"estimated,omitempty"`
	Commits      []ApprovalCommit  `json:"commits"`
	MoreCommits  int               `json:"more_commits,omitempty"`
	Unreviewed   int               `json:"unreviewed"`
	PushRuns     []ApprovalPushRun `json:"push_runs"`
	MorePushRuns int               `json:"more_push_runs,omitempty"`
}

// ApprovalCommit is one commit a push sends. Its subject is the agent's (not trusted).
type ApprovalCommit struct {
	OID        string        `json:"oid"`
	Subject    termsafe.Text `json:"subject"`
	Unreviewed bool          `json:"unreviewed"`
	// Plans are the accepted plans the commit was linked as a fix after (publish_pr only),
	// those of the threads every agent may read.
	Plans []CommitPlan `json:"plans,omitempty"`
}

// ApprovalPushRun is one thing that runs on push, without a setting's value nor its hash
// (design.md 4.3: they may hold secrets).
type ApprovalPushRun struct {
	Kind     string        `json:"kind"` // config, hook
	Name     termsafe.Text `json:"name,omitempty"`
	HasValue *bool         `json:"has_value,omitempty"`
	Scope    termsafe.Text `json:"scope,omitempty"`
	Origin   termsafe.Text `json:"origin,omitempty"`
	InRepo   bool          `json:"in_repo"`
	Command  bool          `json:"command,omitempty"`
	Usual    bool          `json:"usual,omitempty"`
	Path     termsafe.Text `json:"path,omitempty"` // a hook's
	Size     int64         `json:"size,omitempty"`
	SHA256   string        `json:"sha256,omitempty"`
}

// ApprovalSend is one operation a screen sends, as the screen chooses at first.
type ApprovalSend struct {
	Op    string        `json:"op"`
	Label termsafe.Text `json:"label"`
	Text  *ApprovalText `json:"text,omitempty"`
	// Who wrote the text, from the store's columns (never from the text), and whether the
	// text or the label came from GitHub (design.md 4.2).
	Author        termsafe.Text      `json:"author,omitempty"`
	AuthorKind    string             `json:"author_kind,omitempty"`
	External      *bool              `json:"external,omitempty"`
	LabelExternal *bool              `json:"label_external,omitempty"`
	Selected      *bool              `json:"selected,omitempty"`
	CanSend       *bool              `json:"can_send,omitempty"`
	Why           termsafe.Text      `json:"why,omitempty"`
	Resolve       *bool              `json:"resolve,omitempty"`
	Draft         *bool              `json:"draft,omitempty"`
	TaskLink      termsafe.Text      `json:"task_link,omitempty"`
	Reviewers     []ApprovalReviewer `json:"reviewers,omitempty"`
	Event         string             `json:"event,omitempty"`
	SendMode      string             `json:"send_mode,omitempty"`
	Method        string             `json:"method,omitempty"`
	Path          termsafe.Text      `json:"path,omitempty"`
	Side          string             `json:"side,omitempty"`
	StartLine     int                `json:"start_line,omitempty"`
	Line          int                `json:"line,omitempty"`
	// Edit is update_pr's rewrite (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3 章).
	Edit *ApprovalEdit `json:"edit,omitempty"`
	// Artifact is what put_artifact puts (version 3); its body is Text.
	Artifact *ApprovalArtifact `json:"artifact,omitempty"`
	// The proposal of an agent the submit_review's first choice came from (#168,
	// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 6 章): only while it is used
	// (ReviewProposalView.Used). ProposedEvent may be APPROVE, which Event is from it only
	// when the user's setting takes it (#303). ProposedBy is the store's column;
	// ProposedReason the agent's text.
	ProposedEvent    string        `json:"proposed_event,omitempty"`
	ProposedSendMode string        `json:"proposed_send_mode,omitempty"`
	ProposedBy       termsafe.Text `json:"proposed_by,omitempty"`
	ProposedReason   termsafe.Text `json:"proposed_reason,omitempty"`
	// WithdrawSuggested: the agent suggests withdrawing this line comment, which the user
	// accepted (#318). Why is on the TUI only.
	WithdrawSuggested bool `json:"withdraw_suggested,omitempty"`
}

// ApprovalEdit is a rewrite of a pull request's title and body: GitHub's as the screen
// read it (before, external) and what is sent (after). Only the Set* fields are sent. The
// send's author and author_kind cover the after's fields set only: the before and a field
// of the after not set are GitHub's, marked title_external / body_external (data, never
// instructions, whoever wrote the proposal).
type ApprovalEdit struct {
	SetTitle         bool          `json:"set_title"`
	SetBody          bool          `json:"set_body"`
	Before           *ApprovalText `json:"before"`
	After            *ApprovalText `json:"after"`
	InheritedMarkers int           `json:"inherited_markers"`
	Stale            bool          `json:"stale"`
}

// ApprovalArtifact is the artifact a put_artifact puts on the pull request: its name and
// type, and the number of the viewer's artifact of the same name it would replace as the
// store's copies have it (left out: none, a new one is made). GitHub is not read: the
// commit it is tied to and what it replaces there are the TUI's to read
// (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 8 章).
type ApprovalArtifact struct {
	Name     termsafe.Text `json:"name"`
	Type     string        `json:"type"`
	Replaces int           `json:"replaces,omitempty"`
}

// ApprovalText is a text a send carries, cut at its bound.
type ApprovalText struct {
	Title       termsafe.Text   `json:"title,omitempty"`
	Body        termsafe.Text   `json:"body"`
	Truncated   bool            `json:"truncated"`
	Bytes       int             `json:"bytes"` // the body's whole length
	BodyOmitted bool            `json:"body_omitted,omitempty"`
	Hidden      []termsafe.Text `json:"hidden,omitempty"` // the parts GitHub's page does not show
	// TitleExternal and BodyExternal mark a title or body that is GitHub's (a rewrite's
	// before, and an after's field not changed): written by whoever can edit the pull
	// request, not by the send's author.
	TitleExternal bool `json:"title_external,omitempty"`
	BodyExternal  bool `json:"body_external,omitempty"`
}

// editTexts are a rewrite's before and after, the GitHub's fields marked.
func editTexts(setTitle, setBody bool, beforeTitle, beforeBody, afterTitle, afterBody string) (before, after *ApprovalText) {
	before = textOf(beforeTitle, beforeBody, MaxApprovalPRBody)
	before.TitleExternal, before.BodyExternal = true, true
	after = textOf(afterTitle, afterBody, MaxApprovalPRBody)
	after.TitleExternal, after.BodyExternal = !setTitle, !setBody
	return before, after
}

// ApprovalReviewer is one reviewer a request offers (its GitHub id is the TUI's to find).
type ApprovalReviewer struct {
	Name      termsafe.Text `json:"name"`
	Team      bool          `json:"team,omitempty"`
	Source    string        `json:"source"` // agent, settings, earlier, reviewed
	Selected  bool          `json:"selected"`
	Requested bool          `json:"requested,omitempty"`
}

// SourceReviewed is the source of a reviewer offered for having reviewed.
const SourceReviewed = "reviewed"

// ApprovalRecorded is the approval last recorded in the store, not checked: its signature
// is not read (SignatureChecked is always false), so a row written into the store shows
// here as well. The TUI checks it before it sends.
type ApprovalRecorded struct {
	Kind       string    `json:"kind"`
	ApprovedAt time.Time `json:"approved_at"`
	// ApprovedBy is where the user approved, the store's approved_by: the TUI's user or
	// the browser's (openspec/changes/archive/2026-12-07-web-approval design.md 7 章; "?" for a value that is
	// not the user).
	ApprovedBy       string               `json:"approved_by"`
	Lang             string               `json:"lang,omitempty"`
	SignatureChecked bool                 `json:"signature_checked"`
	Fingerprint      string               `json:"fingerprint"`
	HiddenOps        int                  `json:"hidden_ops"`
	Ops              []ApprovalRecordedOp `json:"ops"`
	// MoreOps counts the operations past MaxApprovalItems, or left out to keep within
	// MaxApprovalOutput.
	MoreOps int `json:"more_ops,omitempty"`
}

// ApprovalRecordedOp is one operation of the approval recorded.
type ApprovalRecordedOp struct {
	Op          string          `json:"op"`
	State       string          `json:"state"`
	Verify      bool            `json:"verify,omitempty"`
	Attempts    int             `json:"attempts"`
	Message     termsafe.Text   `json:"message,omitempty"`
	Warning     termsafe.Text   `json:"warning,omitempty"`
	Draft       bool            `json:"draft,omitempty"`
	Reviewers   []termsafe.Text `json:"reviewers,omitempty"`
	Fingerprint string          `json:"fingerprint"`
	// Edit is update_pr's rewrite as the payload approved it (version 2 only).
	Edit *ApprovalEdit `json:"edit,omitempty"`
	// Artifact is put_artifact's artifact as the payload approved it, without its body
	// (version 3 only).
	Artifact *ApprovalArtifact `json:"artifact,omitempty"`
	// URL is where a done operation's comment, reply or review is on GitHub, made again
	// from the registration, the change's pull request and the mark of the store's URL
	// alone (openspec/changes/archive/2026-12-18-hub-feed design.md 1.2); Pending that it is stacked on the
	// viewer's pending review and not yet submitted (1.3). At most one of them.
	URL     string `json:"url,omitempty"`
	Pending bool   `json:"pending,omitempty"`
	// Cleanup are the steps a merge approved to do on this computer afterwards (#258):
	// kinds only, never what they are on.
	Cleanup []string `json:"cleanup,omitempty"`
}

// RecordedPlace is what approval show reads besides the record to place its operations
// on GitHub (design.md 1.2・1.3): the registered owner/name (not the store's), the change's
// pull request, the change's comments as imported (node id → URL) and the replies sent
// (posted node id → where it is on the pending review). The zero value places nothing.
type RecordedPlace struct {
	Owner, Name string
	Number      int
	Comments    map[string]string
	OnPending   map[string]review.PendingState
}

// placedKinds are the operations that make something others see on the pull request's page.
var placedKinds = []outbox.Kind{outbox.KindReply, outbox.KindComment, outbox.KindReviewBody, outbox.KindReviewThread,
	outbox.KindSubmitReview}

// placeOf is o's url, or that it is stacked and not submitted (design.md 1.3): nothing for
// an operation not done, of a kind that makes nothing seen, of another pull request than
// the change's, or gone with the pending review.
func (p RecordedPlace) placeOf(o outbox.Op) (url string, pending bool) {
	if o.State != outbox.Done || !slices.Contains(placedKinds, o.Kind) || p.Number <= 0 {
		return "", false
	}
	if n := payloadNumber(o); n != 0 && n != p.Number {
		return "", false
	}
	submitted := false
	if o.Result.NodeID != "" {
		_, submitted = p.Comments[o.Result.NodeID]
	}
	stacked := outbox.Stacked(o)
	if stacked && !submitted {
		if o.Result.NodeID != "" && p.OnPending[o.Result.NodeID] == review.GonePending {
			return "", false
		}
		return "", true
	}
	// The mark is the result's; only what was stacked and then submitted (a pending
	// review's body has no URL of its own) takes the imported comment's.
	mark := review.CommentMark(o.Result.URL)
	if mark == "" && stacked {
		mark = review.CommentMark(p.Comments[o.Result.NodeID])
	}
	return review.CommentPlace(p.Owner, p.Name, p.Number, mark), false
}

// payloadNumber is the pull request number o's payload names (0: none).
func payloadNumber(o outbox.Op) int {
	switch {
	case o.Respond != nil:
		return o.Respond.Number
	case o.Review != nil:
		return o.Review.Number
	}
	return 0
}

// ApprovalScreenIn is one screen of the change, made by the local stage: WhyNot when it
// does not open, else the screen's data of its kind. AsOf is when the store's copy of
// GitHub's values was read (zero for publish_pr).
type ApprovalScreenIn struct {
	Kind    string
	WhyNot  []string
	AsOf    time.Time
	Publish *PublishPreview
	Respond *RespondPreview
	Merge   *MergePreview
	Review  *ReviewPreview
	Edit    *EditPreview
	// Link is the change's live link proposal (link_pr, approval show's: the store's row).
	Link *review.LinkProposal
	// LinkRead is link_pr as the browser's screen opened it: GitHub read again
	// (WebScreenOf writes it in WebScreen.Link; nothing is left to the TUI).
	LinkRead *LinkPreview
	// Align is align_base as the browser's screen opened it: GitHub read again (WebScreenOf
	// writes it in WebScreen.Align). Approval show never has one.
	Align *AlignBasePreview
	// Artifacts is artifact_pr: one screen's values a proposal, in the order of their names,
	// on the store alone. Not nil (it may be empty: only an operation held or failed is
	// left) when the screen opens; Repo and PRNumber are then its pull request's.
	Artifacts []ArtifactPreview
	Repo      string
	PRNumber  int
	// Group is the group the screen waits in (nil for none), whether it opens or not.
	Group *ApprovalScreenGroup
}

// The values of the sets an approval says.
var (
	approvalOps = []string{string(outbox.KindPush), string(outbox.KindCreatePR), string(outbox.KindReply),
		string(outbox.KindComment), string(outbox.KindResolve), string(outbox.KindRequest), string(outbox.KindMerge),
		string(outbox.KindSubmitReview), string(outbox.KindReviewThread), string(outbox.KindReviewBody),
		string(outbox.KindPendingReview)}
	// approvalOps and approvalKinds are version 1's sets; approvalOpsV2 and screenKinds
	// version 2's.
	approvalOpsV2 = append(slices.Clone(approvalOps), string(outbox.KindUpdatePR), string(outbox.KindDeleteBranch))
	// approvalOpsV3 and listedKinds are version 3's.
	approvalOpsV3  = append(slices.Clone(approvalOpsV2), string(outbox.KindPutArtifact))
	approvalStates = []string{string(outbox.Pending), string(outbox.Sending), string(outbox.Done), string(outbox.Held),
		string(outbox.Failed), string(outbox.Discarded)}
	approvalKinds = []string{ScreenPublish, ScreenRespond, ScreenMerge, ScreenReview}
	// screenKinds are the kinds a screen that may wait in a group is of (review.GroupKinds):
	// version 2's, and the browser's list's.
	screenKinds = []string{ScreenPublish, ScreenRespond, ScreenMerge, ScreenReview, ScreenEdit, ScreenLink}
	// listedKinds are the kinds approval show and approval list write: version 3's, with
	// artifact_pr (in no group, not in the browser).
	listedKinds = append(slices.Clone(screenKinds), ScreenArtifact)
	// everyScreenKind are listedKinds and the kinds only the TUI's and the browser's own
	// screens are of (align_base: in no group, and not in approval show's output).
	everyScreenKind = append(slices.Clone(listedKinds), ScreenAlignBase)
	authorKinds     = []string{"user", "agent", "github", "unknown"}
	reviewerSource  = []string{SourceAgent, SourceSettings, SourceEarlier, SourceTyped, SourceReviewed}
)

// ApprovalNotRead is the output when the store could not be read as it is (status
// nodata, older, newer or unreadable, and why).
func ApprovalNotRead(readAt time.Time, status, reason string, version int) Approval {
	return Approval{SchemaVersion: versionOf(version), ReadAt: readAt.UTC(),
		Status: oneOf(status, false, ApprovalNoData, ApprovalOlder, ApprovalNewer, ApprovalUnreadable),
		Reason: note(reason), Screens: []ApprovalScreen{}}
}

// versionOf is the version written for v asked for: 1 or 2, else the latest.
func versionOf(v int) int {
	if v == 1 || v == 2 {
		return v
	}
	return ApprovalSchemaVersion
}

// kindsAt and opsAt are the screens' kinds and the operations of version v.
func kindsAt(v int) []string {
	switch v {
	case 1:
		return approvalKinds
	case 2:
		return screenKinds
	}
	return listedKinds
}

func opsAt(v int) []string {
	switch v {
	case 1:
		return approvalOps
	case 2:
		return approvalOpsV2
	}
	return approvalOpsV3
}

// recordedState is state s of an operation as version v says it: waiting (GitHub is asked,
// and at it) is version 3's, and sending before.
func recordedState(s outbox.State, v int) string {
	if s == outbox.Waiting {
		if v == 1 || v == 2 {
			return string(outbox.Sending)
		}
		return string(s)
	}
	return oneOf(string(s), false, approvalStates...)
}

// ApprovalOfLinked writes change c's screens and its latest approval (recorded: its operations)
// as the output of schema version (1, 2 or 3; anything else is the latest), showing only the
// threads visible lists (those every agent may read, design.md 4.1): an item or an
// operation of another thread is only counted. A screen of a kind the version does not
// have is only counted (HiddenScreens). The whole is kept within MaxApprovalOutput as
// JSON.
//
// link is the change's link proposal (nil for none): when it was approved after the latest
// approval of recorded, recorded is it (link_pr, version 2 only:
// openspec/changes/archive/2026-12-15-link-own-pr design.md 5.5). place places the
// recorded operations on GitHub (its Number is c's pull request's, whatever it says).
func ApprovalOfLinked(readAt time.Time, c review.Change, screens []ApprovalScreenIn, visible map[string]bool,
	recorded []outbox.Op, link *review.LinkProposal, place RecordedPlace, version int) Approval {
	version = versionOf(version)
	place.Number = c.PRNumber
	role := "mine"
	if c.IsTheirs() {
		role = "theirs"
	}
	a := Approval{SchemaVersion: version, ReadAt: readAt.UTC(), Status: ApprovalOK,
		Change: &ApprovalChange{ChangeID: code(c.ID), Role: role, Head: vis(c.HeadLabel()), Base: vis(c.BaseBranch),
			Turn: oneOf(string(c.Turn), false, "user", "agent"), State: oneOf(string(c.State), false, "open", "published", "closed"),
			PRNumber: prNumber(int64(c.PRNumber))},
		Screens: []ApprovalScreen{}, Lane: string(review.LaneOf(string(c.Lane)))}
	for _, in := range screens {
		if slices.Contains(listedKinds, in.Kind) && !slices.Contains(kindsAt(version), in.Kind) {
			a.HiddenScreens++
			continue
		}
		a.Screens = append(a.Screens, screenOf(in, visible))
	}
	a.Recorded = recordedOf(recorded, visible, place, version)
	if r := recordedLink(c, link, recorded, version); r != nil {
		a.Recorded = r
	}
	fitApproval(&a, MaxApprovalOutput)
	return a
}

// screenOf writes one screen.
func screenOf(in ApprovalScreenIn, visible map[string]bool) ApprovalScreen {
	kind := oneOf(in.Kind, false, everyScreenKind...)
	s := ApprovalScreen{Kind: kind, TUIKey: ScreenKey(kind), ApprovalGroup: in.Group}
	content := in.Publish != nil || in.Respond != nil || in.Merge != nil || in.Review != nil || in.Edit != nil || in.Link != nil ||
		in.LinkRead != nil || in.Align != nil || in.Artifacts != nil
	if len(in.WhyNot) > 0 || !content {
		s.WhyNot = notes(in.WhyNot)
		if len(s.WhyNot) == 0 {
			s.WhyNot = []termsafe.Text{termsafe.TextOf(tCannotOpen.In(i18n.Default()))}
		}
		return s
	}
	s.Opens = true
	s.CheckedOnGitHub = new(false)
	hidden := 0
	if !in.AsOf.IsZero() {
		t := in.AsOf.UTC()
		s.AsOf = &t
	}
	var warnings []string
	switch {
	case in.Publish != nil:
		pv := in.Publish
		s.Reapprove = new(pv.Reapprove)
		s.Changed = notes(textStrings(pv.Changed))
		s.LeftToTUI = []string{LeftViewer, LeftRemoteBranch, LeftReviewerIDs}
		s.Repo = vis(pv.Repo)
		s.Push = &ApprovalPush{Remote: vis(pv.Remote), PushURL: visURL(pv.PushURL.String()), Head: vis(pv.Head), HeadOID: code(pv.HeadOID),
			Base: vis(pv.Base), BaseRef: vis(pv.BaseRef), BaseOID: code(pv.BaseOID), Unreviewed: max(pv.Unreviewed, 0)}
		s.Push.Commits, s.Push.MoreCommits = commitsOf(pv.Commits, visible)
		s.Push.PushRuns, s.Push.MorePushRuns = pushRunsOf(pv.PushRuns, pv.MorePushRuns)
		s.Sends = append(s.Sends, ApprovalSend{Op: string(outbox.KindPush), Label: vis(string(pv.Head) + " → " + string(pv.Remote))})
		create := ApprovalSend{Op: string(outbox.KindCreatePR), Label: termsafe.TextOf("PR"), Draft: new(pv.Draft)}
		create.Text = textOf(pv.Title, pv.Body, MaxApprovalPRBody)
		trust(&create, "", "unknown", false, false)
		if pv.TaskLink != "" && !pv.TaskOff {
			create.TaskLink = clipText(termsafe.VisibleText(pv.TaskLink), maxApprovalNote)
		}
		s.Sends = append(s.Sends, create)
		if len(pv.Reviewers) > 0 {
			req := ApprovalSend{Op: string(outbox.KindRequest), Label: termsafe.TextOf(tLabelRequest.In(i18n.Default()))}
			for _, r := range pv.Reviewers {
				req.Reviewers = append(req.Reviewers, ApprovalReviewer{Name: vis(r.Name), Team: r.Team,
					Source: oneOf(r.Source, false, reviewerSource...), Selected: r.Selected})
			}
			s.Sends = append(s.Sends, req)
		}
		warnings = append(textStrings(pv.Warnings), PublishNotes(pv.BodyThreads, pv.Local, pv.Unresolved, pv.Unreviewed)...)
	case in.Respond != nil:
		pv := in.Respond
		s.Reapprove = new(pv.Reapprove)
		s.LeftToTUI = []string{LeftViewer, LeftRemoteBranch, LeftReviewerIDs, LeftPRLinkSignature, LeftThreadsOnGitHub, LeftPendingReview}
		s.Repo, s.PRNumber = vis(pv.Repo), prNumber(int64(pv.Number))
		if pv.Push {
			s.Push = &ApprovalPush{Remote: vis(pv.Remote), PushURL: visURL(string(pv.PushURL)), Head: vis(pv.Head),
				HeadOID: code(pv.LocalOID), Estimated: true, Unreviewed: max(pv.Unreviewed, 0)}
			s.Push.Commits, s.Push.MoreCommits = commitsOf(pv.Commits, visible)
			s.Push.PushRuns, s.Push.MorePushRuns = pushRunsOf(pv.PushRuns, pv.MorePushRuns)
			s.Sends = append(s.Sends, ApprovalSend{Op: string(outbox.KindPush), Label: vis(string(pv.Head) + " → " + string(pv.Remote))})
		}
		s.Sends = append(s.Sends, threadSends(pv.Replies, pv.Resolves, visible, &hidden)...)
		if len(pv.Reviewers) > 0 {
			req := ApprovalSend{Op: string(outbox.KindRequest), Label: termsafe.TextOf(tLabelRequest.In(i18n.Default()))}
			for _, r := range pv.Reviewers {
				src := r.Source
				if src == "" {
					src = SourceReviewed
				}
				req.Reviewers = append(req.Reviewers, ApprovalReviewer{Name: vis(r.Login), Team: r.Team,
					Source: oneOf(src, false, reviewerSource...), Selected: r.Selected, Requested: r.Requested})
			}
			s.Sends = append(s.Sends, req)
		}
		warnings = append(textStrings(pv.Warnings), RespondNotes(pv.Unreviewed)...)
	case in.Merge != nil:
		pv := in.Merge
		s.Reapprove = new(pv.Reapprove)
		s.LeftToTUI = []string{LeftViewer, LeftPRLinkSignature, LeftMergeConditions}
		s.Repo, s.PRNumber = vis(pv.Repo), prNumber(int64(pv.Number))
		s.Sends = append(s.Sends, ApprovalSend{Op: string(outbox.KindMerge), Label: termsafe.TextOf("merge"),
			Method: oneOf(pv.Method, true, outbox.MethodMerge, outbox.MethodSquash, outbox.MethodRebase)})
		warnings = append(textStrings(pv.Warnings), textStrings(pv.Notes)...)
	case in.Edit != nil:
		// The rewrite of the title and body (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 2・3 章):
		// what is sent is the after; the writer is the store's, never the text's.
		pv := in.Edit
		s.Reapprove = new(pv.Reapprove)
		s.LeftToTUI = []string{LeftViewer, LeftPRLinkSignature, LeftPRText}
		s.Repo, s.PRNumber = vis(pv.Repo), prNumber(int64(pv.Number))
		before, after := editTexts(pv.SetTitle, pv.SetBody, pv.BeforeTitle.String(), pv.BeforeBody.String(),
			pv.AfterTitle.String(), pv.AfterBody.String())
		x := ApprovalSend{Op: string(outbox.KindUpdatePR),
			Label: termsafe.TextOf(tLabelEdit.F(i18n.Default(), s.PRNumber)),
			Edit: &ApprovalEdit{SetTitle: pv.SetTitle, SetBody: pv.SetBody, Before: before, After: after,
				InheritedMarkers: max(pv.Markers, 0)}}
		// The fields set are the proposal's writer's (the store's columns); the rest is
		// GitHub's, marked in before and after.
		trust(&x, pv.ProposedBy.String(), pv.ProposerKind, false, false)
		s.Sends = append(s.Sends, x)
		warnings = append(append(textStrings(pv.Warnings), BodyNotes(pv.BodyThreads)...), tEditInTUI.In(i18n.Default()))
	case in.Artifacts != nil:
		// The proposals of artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 8 章): one
		// send a proposal, the body the proposal's (its writer the store's column). What it
		// replaces on GitHub and the commit it is tied to are read by the TUI.
		s.LeftToTUI = []string{LeftViewer, LeftPRLinkSignature, LeftArtifactOnGitHub}
		s.Repo, s.PRNumber = vis(in.Repo), prNumber(int64(in.PRNumber))
		for _, pv := range in.Artifacts {
			x := ApprovalSend{Op: string(outbox.KindPutArtifact),
				Label:    termsafe.TextOf(tLabelArtifact.F(i18n.Default(), vis(pv.Name))),
				Artifact: &ApprovalArtifact{Name: vis(pv.Name), Type: oneOf(pv.Type, false, review.ArtifactMarkdown), Replaces: max(pv.Replaces, 0)},
				Text:     textOf("", pv.Body.String(), MaxApprovalPRBody)}
			trust(&x, pv.ProposedBy.String(), pv.ProposerKind, false, false)
			s.Sends = append(s.Sends, x)
		}
		warnings = []string{tArtifactInTUI.In(i18n.Default())}
	case in.Link != nil:
		// The proposal's row (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 3 章): what the
		// screen reads again on GitHub is left to the TUI.
		p := in.Link
		s.LeftToTUI = []string{LeftViewer, LeftPRAuthor, LeftPRHead}
		s.Repo, s.PRNumber = vis(p.Repo), prNumber(int64(p.Number))
		s.Link = &ApprovalLink{Title: clipText(termsafe.TextOf(p.Title), maxApprovalText), Head: vis(p.HeadBranch),
			Base: vis(p.BaseBranch), HeadOID: code(p.HeadOID), Author: vis(p.Author), ProposedBy: code(string(p.ProposedBy)),
			ProposedAt: p.ProposedAt.UTC()}
	case in.LinkRead != nil:
		// The browser's link_pr: its values are GitHub's (read again when the screen was
		// made), in WebScreen.Link.
		pv := in.LinkRead
		s.CheckedOnGitHub = new(true)
		s.Repo, s.PRNumber = vis(pv.Repo), prNumber(int64(pv.Number))
	case in.Align != nil:
		// The browser's align_base: GitHub's values (read again when the screen was made),
		// in WebScreen.Align. Nothing is sent.
		pv := in.Align
		s.CheckedOnGitHub = new(true)
		s.Repo, s.PRNumber = vis(pv.Repo), prNumber(int64(pv.Number))
	case in.Review != nil:
		pv := in.Review
		s.Reapprove = new(pv.Reapprove)
		s.LeftToTUI = []string{LeftViewer, LeftPRLinkSignature, LeftThreadsOnGitHub, LeftPendingReview}
		s.Repo, s.PRNumber = vis(pv.Repo), prNumber(int64(pv.Number))
		for _, l := range pv.Lines {
			if !visible[l.ThreadID] {
				hidden++
				continue
			}
			x := ApprovalSend{Op: string(outbox.KindReviewThread), Label: vis(l.Label), Text: textOf("", l.Body, MaxApprovalBody),
				Selected: new(l.Selected), CanSend: new(l.CanSend), Why: note(l.Why),
				Path: vis(l.Path), Side: oneOf(l.Side, true, "LEFT", "RIGHT"), StartLine: max(l.StartLine, 0), Line: max(l.Line, 0),
				WithdrawSuggested: l.Suggested != nil}
			x.Text.Hidden = notes(textStrings(l.Hidden))
			// The path is a file of the author's pull request.
			trust(&x, l.WrittenBy, l.AuthorKind, false, true)
			s.Sends = append(s.Sends, x)
		}
		if b := pv.Body; b != nil {
			if !visible[b.ThreadID] {
				hidden++
			} else {
				x := ApprovalSend{Op: string(outbox.KindReviewBody), Label: vis(b.Label), Text: textOf("", b.Body, MaxApprovalBody),
					Selected: new(b.Selected), CanSend: new(b.CanSend), Why: note(b.Why)}
				x.Text.Hidden = notes(textStrings(b.Hidden))
				trust(&x, b.WrittenBy, b.AuthorKind, false, false)
				s.Sends = append(s.Sends, x)
			}
		}
		s.Sends = append(s.Sends, threadSends(pv.Replies, pv.Resolves, visible, &hidden)...)
		// The review itself, with the pull request's title (its author's, from GitHub).
		submit := ApprovalSend{Op: string(outbox.KindSubmitReview), Label: termsafe.TextOf(tLabelSubmit.In(i18n.Default())), Text: textOf(pv.Title, "", MaxApprovalBody),
			Event:    oneOf(pv.Event, false, ReviewComment, ReviewApprove, ReviewRequestChanges),
			SendMode: oneOf(pv.SendMode, false, SendSubmit, SendPending)}
		author := ""
		if pv.Author != "" {
			author = "github:" + pv.Author.String()
		}
		trust(&submit, author, "github", true, false)
		if v := pv.Proposal; v.Used() {
			submit.ProposedEvent = oneOf(v.Event, true, ReviewComment, ReviewApprove, ReviewRequestChanges)
			submit.ProposedSendMode = oneOf(v.SendMode, true, SendSubmit, SendPending)
			submit.ProposedBy = vis(v.By)
			submit.ProposedReason = clipText(termsafe.TextOf(v.Reason.String()), MaxApprovalBody)
		}
		s.Sends = append(s.Sends, submit)
		warnings = textStrings(pv.Warnings)
	}
	if len(s.Sends) > MaxApprovalItems {
		s.MoreItems = len(s.Sends) - MaxApprovalItems
		s.Sends = s.Sends[:MaxApprovalItems]
	}
	s.HiddenItems = new(hidden)
	s.Warnings = notes(warnings)
	return s
}

// threadSends are the replies and the resolves of GitHub threads, those of a thread not
// visible only counted in hidden. Their labels name GitHub's thread (its path and who
// began it): label_external.
func threadSends(replies, resolves []RespondItem, visible map[string]bool, hidden *int) []ApprovalSend {
	var out []ApprovalSend
	for _, r := range replies {
		if !visible[r.ThreadID] {
			*hidden++
			continue
		}
		x := ApprovalSend{Op: oneOf(r.Kind, false, string(outbox.KindReply), string(outbox.KindComment)), Label: vis(r.Label),
			Text: textOf("", r.Body, MaxApprovalBody), Selected: new(r.Selected), CanSend: new(r.CanSend), Why: note(r.Why),
			Resolve: new(r.Resolve)}
		x.Text.Hidden = notes(textStrings(r.Hidden))
		trust(&x, r.WrittenBy, r.AuthorKind, false, true)
		out = append(out, x)
	}
	for _, r := range resolves {
		if !visible[r.ThreadID] {
			*hidden++
			continue
		}
		out = append(out, ApprovalSend{Op: string(outbox.KindResolve), Label: vis(r.Label), LabelExternal: new(true),
			Selected: new(r.Selected), CanSend: new(r.CanSend), Why: note(r.Why)})
	}
	return out
}

// trust sets who wrote a send's text and whether it or its label came from GitHub.
func trust[S ~string](x *ApprovalSend, author S, kind string, external, labelExternal bool) {
	x.Author = vis(author)
	x.AuthorKind = oneOf(kind, false, authorKinds...)
	x.External, x.LabelExternal = new(external), new(labelExternal)
}

// BodyNotes are what the screens that send the title and the body say of the threads about
// them not resolved (body of them; #253).
func BodyNotes(body int) []string {
	if body > 0 {
		return []string{tNoteBody.N(i18n.Default(), body, body)}
	}
	return nil
}

// PublishNotes are what the screen to publish says of the threads about the title and the
// body not resolved (body of them, first), the local threads (local of them, unresolved of
// those not resolved) and the commits not reviewed (the TUI's words).
func PublishNotes(body, local, unresolved, unreviewed int) []string {
	out := BodyNotes(body)
	local = max(local, unresolved)
	switch {
	case unresolved > 0:
		out = append(out, tNoteUnresolved.N(i18n.Default(), local, local, unresolved))
	case local > 0:
		out = append(out, tNoteLocal.N(i18n.Default(), local, local))
	}
	return append(out, RespondNotes(unreviewed)...)
}

// RespondNotes are what the screen to respond says of the commits not reviewed.
func RespondNotes(unreviewed int) []string {
	if unreviewed > 0 {
		return []string{tNoteUnreviewed.N(i18n.Default(), unreviewed, unreviewed)}
	}
	return nil
}

// commitsOf are the commits, at most MaxApprovalCommits, and how many more; of their plans,
// those of a thread visible lists.
func commitsOf(cs []PublishCommit, visible map[string]bool) ([]ApprovalCommit, int) {
	out := []ApprovalCommit{}
	for i, c := range cs {
		if i == MaxApprovalCommits {
			return out, len(cs) - i
		}
		a := ApprovalCommit{OID: code(c.OID), Subject: vis(c.Subject), Unreviewed: c.Unreviewed}
		for _, p := range c.Plans {
			if visible[p.Thread] {
				a.Plans = append(a.Plans, CommitPlan{Thread: code(p.Thread), Version: max(p.Version, 0)})
			}
		}
		out = append(out, a)
	}
	return out, 0
}

// hookValueRE is a hook's value in a push run: its SHA-256 and size.
var hookValueRE = regexp.MustCompile(`^sha256:([0-9a-f]{64}), ([0-9]{1,18}) バイト$`)

// pushRunsOf are the push runs without a setting's value or its hash, and a setting's name
// without the URL in it (url.<URL>.insteadOf, http.<URL>.*: design.md 4.3).
func pushRunsOf(runs []PushRun, more int) ([]ApprovalPushRun, int) {
	out := []ApprovalPushRun{}
	for _, r := range runs {
		x := ApprovalPushRun{Kind: oneOf(r.Kind, false, outbox.RunHook, outbox.RunConfig), InRepo: r.InRepo, Command: r.Command}
		if r.Kind == outbox.RunHook {
			x.Path = vis(r.Name)
			if m := hookValueRE.FindStringSubmatch(string(r.Value)); m != nil {
				x.SHA256 = m[1]
				x.Size, _ = strconv.ParseInt(m[2], 10, 64)
			}
		} else {
			x.Name = vis(runName(string(r.Name)))
			x.HasValue = new(r.Value != "" || r.Hidden)
			x.Scope, x.Origin, x.Usual = vis(r.Scope), visURL(string(r.Origin)), r.Usual
		}
		out = append(out, x)
	}
	return out, max(more, 0)
}

// runName is a setting's name with a URL in its subsection hidden: section.***.key.
func runName(name string) string {
	if !strings.Contains(name, "://") {
		return name
	}
	first, last := strings.IndexByte(name, '.'), strings.LastIndexByte(name, '.')
	if first < 0 || last <= first {
		return "***"
	}
	return name[:first] + ".***" + name[last:]
}

// recordedOf is the approval of ops (the latest's), those of a thread not visible only
// counted (their fingerprints and messages are left out: a digest of a short body can be
// guessed), as schema version writes it, each placed on GitHub by place (design.md 1.2).
// nil without one.
func recordedOf(ops []outbox.Op, visible map[string]bool, place RecordedPlace, version int) *ApprovalRecorded {
	if len(ops) == 0 {
		return nil
	}
	kind := string(ops[0].ApprovalKind)
	if kind == string(outbox.ApprovalPublishStack) {
		kind = ScreenPublish // the same screen's (openspec/changes/archive/2026-12-25-stacked-prs design-github.md 4 章)
	}
	r := &ApprovalRecorded{Kind: oneOf(kind, false, kindsAt(version)...), ApprovedAt: ops[0].ApprovedAt.UTC(),
		ApprovedBy: "?", Lang: recordedLang(ops), Fingerprint: ApprovalFingerprint(ops), Ops: []ApprovalRecordedOp{}}
	if by := ops[0].ApprovedBy; by.IsUser() { // exactly the TUI's user or the browser's
		r.ApprovedBy = string(by)
	}
	for _, o := range ops {
		if o.Target != "" && !visible[o.Target] {
			r.HiddenOps++
			continue
		}
		// An operation the version does not have (put_artifact before 3) is only counted.
		if o.Kind == outbox.KindPutArtifact && !slices.Contains(opsAt(version), string(o.Kind)) {
			r.HiddenOps++
			continue
		}
		op := string(o.Kind)
		if o.Kind == outbox.KindPublishStack {
			op = string(outbox.KindCreatePR) // its layers' pull requests, made together
		}
		x := ApprovalRecordedOp{Op: oneOf(op, false, opsAt(version)...), State: recordedState(o.State, version),
			Verify: o.Verify, Attempts: max(o.Attempts, 0), Message: note(o.Result.Message), Warning: note(o.Result.Warning),
			Fingerprint: digestOf(o.Digest)}
		if o.Create != nil {
			x.Draft = o.Create.Draft
		}
		for _, n := range outbox.RequestNames(o) {
			x.Reviewers = append(x.Reviewers, vis(n))
		}
		if p := o.Edit; p != nil && version >= 2 && o.Kind == outbox.KindUpdatePR {
			x.Edit = recordedEdit(*p)
		}
		if p := o.Artifact; p != nil && o.Kind == outbox.KindPutArtifact {
			x.Artifact = &ApprovalArtifact{Name: vis(p.ArtifactName), Type: oneOf(p.Type, false, review.ArtifactMarkdown),
				Replaces: max(p.BeforeNumber, 0)}
		}
		if o.Merge != nil && o.Kind == outbox.KindMerge {
			// (of a stack, the steps chosen of any of its layers)
			chosen := o.Merge.Cleanup.Steps()
			for _, l := range o.Merge.Layers {
				chosen = append(chosen, l.Cleanup.Steps()...)
			}
			for _, s := range review.CleanupSteps {
				if slices.Contains(chosen, s) {
					x.Cleanup = append(x.Cleanup, string(s))
				}
			}
		}
		x.URL, x.Pending = place.placeOf(o)
		if len(r.Ops) == MaxApprovalItems {
			r.MoreOps++
			continue
		}
		r.Ops = append(r.Ops, x)
	}
	return r
}

// recordedLink is the approval of link proposal p of change c when it is the change's
// latest (approved after the latest approval of ops) and version has link_pr: nil
// otherwise. The proposal's row is the store's, not checked (as recordedOf's).
func recordedLink(c review.Change, p *review.LinkProposal, ops []outbox.Op, version int) *ApprovalRecorded {
	if p == nil || !p.Approved() || p.ChangeID != c.ID || !slices.Contains(kindsAt(version), ScreenLink) {
		return nil
	}
	if len(ops) > 0 && !p.ApprovedAt.After(ops[0].ApprovedAt) {
		return nil
	}
	r := &ApprovalRecorded{Kind: ScreenLink, ApprovedAt: p.ApprovedAt.UTC(), ApprovedBy: "?",
		Fingerprint: digestOf(p.Fingerprint), Ops: []ApprovalRecordedOp{}}
	if p.ApprovedBy.IsUser() {
		r.ApprovedBy = string(p.ApprovedBy)
	}
	return r
}

// recordedEdit is the rewrite a recorded update_pr approved: the before and the after of
// the fields it sets (the others are not kept). The before is GitHub's (not trusted).
func recordedEdit(p outbox.EditPayload) *ApprovalEdit {
	before, after := editTexts(p.SetTitle, p.SetBody, p.BeforeTitle, p.BeforeBody, p.AfterTitle, p.AfterBody)
	e := &ApprovalEdit{SetTitle: p.SetTitle, SetBody: p.SetBody, Before: before, After: after}
	if p.SetBody {
		e.InheritedMarkers = len(review.OwnMarkers(p.BeforeBody))
	}
	return e
}

// recordedLang is the body language of ops ("" for English, "ja" for Japanese, "?" for an
// unknown or mixed value).
func recordedLang(ops []outbox.Op) string {
	seen := false
	lang := ""
	for _, o := range ops {
		var raw string
		switch {
		case o.Create != nil:
			raw = o.Create.Lang
		case o.Respond != nil:
			raw = o.Respond.Lang
		default:
			continue
		}
		v := oneOf(raw, true, "ja")
		if v == "?" {
			return "?"
		}
		if seen && v != lang {
			return "?"
		}
		seen, lang = true, v
	}
	return lang
}

// digestRE is a digest's form: 64 lowercase hex digits.
var digestRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

func digestOf(d string) string {
	if digestRE.MatchString(d) {
		return d
	}
	return "?"
}

// ApprovalFingerprint is the fingerprint of a whole approval (design.md 5 章): the SHA-256
// of the JSON array of its operations' [seq, kind, digest], in the order of seq, as hex.
// The TUI's overview shows its first 12 digits; "" for no operations.
func ApprovalFingerprint(ops []outbox.Op) string {
	if len(ops) == 0 {
		return ""
	}
	ops = slices.Clone(ops)
	slices.SortStableFunc(ops, func(a, b outbox.Op) int { return a.Seq - b.Seq })
	rows := make([][]any, 0, len(ops))
	for _, o := range ops {
		rows = append(rows, []any{o.Seq, string(o.Kind), o.Digest})
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// textOf is a text: its title as it is (but cut at MaxApprovalBody) and its body cut at
// limit bytes, on a character's boundary.
func textOf[S ~string](title, b S, limit int) *ApprovalText {
	body := termsafe.TextOf(string(b))
	t := &ApprovalText{Title: clipText(termsafe.TextOf(string(title)), MaxApprovalBody), Bytes: len(body)}
	t.Body, t.Truncated = body.CutBytes(limit)
	return t
}

// ellipsis marks a text that was cut.
var ellipsis = termsafe.TextOf("…")

// clipText is s cut at n bytes on a character's boundary, marked with … when cut.
func clipText(s termsafe.Text, n int) termsafe.Text {
	c, cut := s.CutBytes(n)
	if cut {
		return c + ellipsis
	}
	return c
}

// vis is a branch, path or label: visible characters only, at most maxApprovalText.
func vis[S ~string](s S) termsafe.Text {
	return termsafe.VisibleText(string(s)).Clip(maxApprovalText)
}

// code is an id or an oid, shown as vis shows it: a value compared as it is, not a text.
func code[S ~string](s S) string { return vis(s).String() }

// visURL is a URL as vis shows it, its userinfo hidden.
func visURL(s string) termsafe.Text { return termsafe.TextOf(noUserinfo(vis(s).String())) }

// note is a warning, a message or a reason: made safe, at most maxApprovalNote bytes.
func note[S ~string](s S) termsafe.Text {
	return clipText(termsafe.TextOf(string(s)), maxApprovalNote)
}

// notes are ss made safe, at most maxApprovalNotes of them (nil for none).
// textStrings is ts as strings, for the notes made of them and of the app's own words.
func textStrings(ts []termsafe.Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

func notes(ss []string) []termsafe.Text {
	var out []termsafe.Text
	for _, s := range ss {
		if len(out) == maxApprovalNotes {
			break
		}
		if t := note(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// jsonSize is v's size as the MCP server writes it: JSON through termsafe.JSON, compact.
func jsonSize(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	safe, ok := termsafe.JSON(b, "")
	if !ok {
		return len(b)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, safe); err != nil {
		return len(safe)
	}
	return out.Len()
}

// fitApproval keeps a within limit bytes (design.md 4.3): first the bodies are left out,
// from the last screen's last send back (body_omitted), then the push runs and the commits
// from the back (counted in more_push_runs and more_commits).
func fitApproval(a *Approval, limit int) {
	size := jsonSize(*a)
	// fits measures a again once the estimate says it fits.
	fits := func() bool {
		if size > limit {
			return false
		}
		size = jsonSize(*a)
		return size <= limit
	}
	if fits() {
		return
	}
	// omit leaves t's body out; it reports whether a fits then.
	omit := func(t *ApprovalText) bool {
		if t == nil || t.Body == "" && len(t.Hidden) == 0 {
			return false
		}
		size -= jsonSize(t.Body) - 2 + jsonSize(t.Hidden)
		t.Body, t.Hidden, t.BodyOmitted = "", nil, true
		return fits()
	}
	for i := len(a.Screens) - 1; i >= 0; i-- {
		sends := a.Screens[i].Sends
		for j := len(sends) - 1; j >= 0; j-- {
			if omit(sends[j].Text) {
				return
			}
			if e := sends[j].Edit; e != nil && (omit(e.After) || omit(e.Before)) {
				return
			}
		}
	}
	if r := a.Recorded; r != nil {
		for i := len(r.Ops) - 1; i >= 0; i-- {
			if e := r.Ops[i].Edit; e != nil && (omit(e.After) || omit(e.Before)) {
				return
			}
		}
	}
	for i := len(a.Screens) - 1; i >= 0; i-- {
		p := a.Screens[i].Push
		if p == nil {
			continue
		}
		for len(p.PushRuns) > 0 {
			size -= jsonSize(p.PushRuns[len(p.PushRuns)-1]) + 1
			p.PushRuns = p.PushRuns[:len(p.PushRuns)-1]
			p.MorePushRuns++
			if fits() {
				return
			}
		}
		for len(p.Commits) > 0 {
			size -= jsonSize(p.Commits[len(p.Commits)-1]) + 1
			p.Commits = p.Commits[:len(p.Commits)-1]
			p.MoreCommits++
			if fits() {
				return
			}
		}
	}
	// Still over (the record's messages, the warnings, the labels): the record's messages
	// and the screens' warnings go, then the record's operations and the sends from the
	// back, counted; nothing is left over the bound.
	if r := a.Recorded; r != nil {
		for i := range r.Ops {
			size -= jsonSize(r.Ops[i].Message) + jsonSize(r.Ops[i].Warning)
			r.Ops[i].Message, r.Ops[i].Warning = "", ""
		}
		if fits() {
			return
		}
	}
	for i := len(a.Screens) - 1; i >= 0; i-- {
		size -= jsonSize(a.Screens[i].Warnings)
		a.Screens[i].Warnings = nil
		if fits() {
			return
		}
	}
	if r := a.Recorded; r != nil {
		for len(r.Ops) > 0 {
			size -= jsonSize(r.Ops[len(r.Ops)-1]) + 1
			r.Ops = r.Ops[:len(r.Ops)-1]
			r.MoreOps++
			if fits() {
				return
			}
		}
	}
	for i := len(a.Screens) - 1; i >= 0; i-- {
		s := &a.Screens[i]
		for len(s.Sends) > 0 {
			size -= jsonSize(s.Sends[len(s.Sends)-1]) + 1
			s.Sends = s.Sends[:len(s.Sends)-1]
			s.MoreItems++
			if fits() {
				return
			}
		}
	}
}
