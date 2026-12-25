package review

import "time"

// MaxApprovalCandidates is how many changes of one store the list of approvals reads
// (openspec/changes/archive/2026-12-14-approval-list design.md 4.4).
const MaxApprovalCandidates = 200

// MaxApprovalLatestOps is how many operations of a change's latest approval the list reads.
const MaxApprovalLatestOps = 50

// ApprovalCandidate is one live change (one's own or another person's) as the list of
// approvals reads it from a store opened only to read (approval-list design.md 3 章). Its
// values are as the store holds them (a sandbox may have written any of them): they are
// checked when used, never trusted. No body, thread nor comment is read.
type ApprovalCandidate struct {
	ID, Role, State, Turn string
	HeadOID               string
	// HeadBranch and BaseBranch are the change's branches (cut in the SQL).
	HeadBranch, BaseBranch string
	// Title is the change's title, else the first line of its body, cut in the SQL.
	Title       string
	CreatedBy   string
	CreatedAt   time.Time
	HandedOffAt time.Time // the open round's ("" when none is open)
	// Lane is the change's lane (#221; "" for none, or a value not in its form).
	Lane Lane

	// The latest approval that is not one putting an artifact (artifact_pr: #387, those are
	// counted apart below): its kind, how many of its operations are on the way, held and
	// failed, and the states of its operations (at most MaxApprovalLatestOps).
	ApprovalKind                   string
	OpsPending, OpsHeld, OpsFailed int64
	LatestStates                   []string
	// Of every approval of the change: how many operations are not finished (but those of
	// artifact_pr held or failed, which hold no other approval back), and whether one is
	// being sent or is pending and next in its approval (approval show's readOps).
	Unfinished int64
	Blocking   bool
	// The unfinished operations by approval kind (openspec/changes/archive/2026-12-15-pr-edit design.md 4.5):
	// of the rewrites (edit_pr) and of every other approval, how many are on the way
	// (pending, sending) and how many stuck (held, failed). One of artifact_pr on the way is
	// among the others'; stuck, it is in ArtifactStuck only.
	EditOnTheWay, EditStuck   int64
	OtherOnTheWay, OtherStuck int64

	// The artifacts to put on the pull request (#387, openspec/changes/archive/2026-12-25-pr-artifacts
	// design-write.md 8 章): how many proposals the change has (artifact_drafts), the writer
	// of the one last written and when, and how many operations of artifact_pr are held or
	// failed.
	ArtifactDrafts int64
	ArtifactBy     string
	ArtifactAt     time.Time
	ArtifactStuck  int64

	// The proposal of rewriting the pull request's title and body (pr_edits; HasEdit false
	// when there is none): its writer, when it was last written, and whether a field it
	// changes moved on the copy since (EditStale*: a copy not read whole counts as moved),
	// or it changes a body whose copy was cut (EditBodyCut).
	HasEdit                       bool
	EditBy                        string
	EditAt                        time.Time
	EditStaleTitle, EditStaleBody bool
	EditBodyCut                   bool

	// The proposal of linking the change to the user's own pull request that is not
	// approved (link_proposals; HasLink false when there is none, openspec/changes/archive/2026-12-15-link-own-pr
	// design-ui.md 3 章): the pull request's repository, number, head and base, its writer
	// and when it was proposed.
	HasLink            bool
	LinkRepo           string
	LinkNumber         int
	LinkHead, LinkBase string
	LinkBy             string
	LinkAt             time.Time

	// The pull request as last synced (PRSynced false before the first sync).
	PRSynced   bool
	PRState    string
	PRHeadOID  string
	PRBase     string // GitHub's base as last synced: another than BaseBranch is one it changed (#367)
	PRSyncedAt time.Time
	// PRNumber is the change's pull request number (0 for none, or a value that is not one).
	PRNumber int

	// Of another person's pull request only (openspec/changes/archive/2026-12-23-approval-marks design.md 7 章):
	// the agent's proposal of its review, its reason left out (HasProposal false for none, or
	// a row not of a proposal's form), when a review of it was last approved (zero: never),
	// and its drafts not sent. AgentDrafts is whether an agent wrote any of the drafts
	// counted first, taken or edited by the user since or not; the TUI narrows by it, and
	// approval list and list_approvals do not tell it.
	HasProposal      bool
	Proposal         ReviewProposal
	ReviewApprovedAt time.Time
	Drafts           ReviewDrafts
	AgentDrafts      bool
}

// ReviewDrafts counts the drafts of a review the confirmation screen lists, but the memos
// (openspec/changes/archive/2026-12-23-approval-marks design.md 2.2): those of an agent's that wait to be
// taken, and the others (taken, or the user's own). *Seen are those of them on a thread an
// agent reaches (7.2). UpdatedAt is when one of those counted was last put, edited, picked
// or taken (zero for none, or no time that reads), and UpdatedAtSeen the same of those an
// agent reaches (openspec/changes/archive/2026-12-25-approval-times design.md 2, 3 章): a draft discarded
// leaves no time, so either can go back.
type ReviewDrafts struct {
	Waiting, Accepted         int64
	WaitingSeen, AcceptedSeen int64
	UpdatedAt, UpdatedAtSeen  time.Time
}

// ApprovalCandidates is what the list of approvals reads of one store: at most
// MaxApprovalCandidates live changes, the longest waiting first, how many more there are,
// and the repository the store sends to (repo_meta; "" before it is known).
type ApprovalCandidates struct {
	Changes     []ApprovalCandidate
	More        int64
	Owner, Name string
	// Groups are the agents' groups of approvals still listed (#213: not discarded, with
	// an item waiting, or approved and not finished), the newest first, at most
	// MaxLiveGroups; GroupsMore how many more there are.
	Groups     []ApprovalGroupCandidate
	GroupsMore int64
}

// ApprovalGroupCandidate is a group as the list reads it, its values as the store holds
// them (cut in the SQL, the rows not of their form left out).
type ApprovalGroupCandidate struct {
	ID        string
	Reason    string // the rationale's visible form ("" for none)
	CreatedBy string
	CreatedAt time.Time
	Lane      Lane // the group's lane (#221; "" for none)
	Items     []ApprovalGroupItemCandidate
}

// ApprovalGroupItemCandidate is an item of a group as the list reads it: with its change's
// head, state and role now ("" when the change has no row), and the operations of the
// approval it was approved by, counted.
type ApprovalGroupItemCandidate struct {
	N                  int
	ChangeID, Kind     string
	Label, HeadOID     string
	ChangeHeadOID      string
	ChangeState        string
	ChangeRole         string
	Excluded, Approved bool
	Ops, OpsDone       int64
	OpsHeld, OpsFailed int64
	OpsDiscarded       int64
}
