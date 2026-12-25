package review

import "time"

// CrossChange is one change as the cross-repo view reads it from a store opened only to
// read (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.2). Its values are as the store
// holds them (a sandbox may have written any of them): they are checked when shown
// (readmodel.CrossRowOf), never trusted.
type CrossChange struct {
	ID, Head, Base, Title string
	Turn, State           string
	Round, PRNumber       int64
	UpdatedAt             time.Time
	Unresolved            int64 // the local threads open or addressed
	Awaiting              int64 // GitHub's threads waiting for an answer (not held from the agent)
	// The latest approval: its kind and how many of its operations are in each state.
	ApprovalKind                   string
	OpsPending, OpsHeld, OpsFailed int64
	// The pull request as last synced ("" before the first sync).
	PRState, ReviewDecision, Checks string
	SyncedAt                        time.Time
	HandedOffAt                     time.Time // the open round's
	// HeadOID is the change's head and PRHeadOID GitHub's as last synced ("" when not
	// known); ChangesBy the logins of the repository's people whose latest review asks for
	// changes, MaxChangesBy of them at most.
	HeadOID, PRHeadOID string
	ChangesBy          []string
	// PRBase is the name of the base GitHub has for the pull request as last synced (""
	// when not known): another than Base is a base GitHub changed (#367, RemoteBase).
	PRBase string
	// Layer is what joining the stacks reads of the change (stack.go).
	Layer CrossLayer
	// NewBy and NewAt are DashCount's.
	NewBy string
	NewAt time.Time
	// Edit: a proposal of rewriting the pull request's title and body is there.
	Edit bool
	// Artifacts are the proposals of artifacts to put on one's own open pull request (#387),
	// and the approvals to put one not finished: waiting or being sent, held and failed.
	// They are apart from the latest approval's (OpsPending).
	Artifacts struct{ Drafts, Waiting, Held, Failed int64 }
	// States are the change's threads by their state as the user sees them.
	States StatusCounts
	// Drafts and Proposals are the change's drafts and the agent's proposals waiting to
	// be taken (DashCount).
	Drafts, Proposals int64
	// Refs are the change's references outside (#216), checked again as read (RefsOf).
	Refs Refs
	// Lane is the change's lane (#221; "" for none).
	Lane Lane
	// Marks are what of the conversation the user has not read and since when the user
	// waits for the agent's answer (ConversationMarks).
	Marks ConversationMarks
	// Plans and AgentThreads are DashCount's, and Wait what the user waits an agent for
	// (LocalAwaiting). UnreadAt and AwaitingAt are where the agents' newest word not read
	// and what is awaited are (local-canvas design-dash.md 4.1).
	Plans, AgentThreads  int64
	Wait                 AgentWait
	UnreadAt, AwaitingAt ThreadPlace
}

// CrossLayer is what joining the stacks reads of a change from a store opened only to read
// (openspec/changes/archive/2026-12-25-stacked-prs design.md 3.1), as the store holds it: the change's head,
// its merge-base, the lower layer's head last seen in its history, GitHub's stack and
// mergeStateStatus as last synced, and when the change was made.
type CrossLayer struct {
	HeadOID, BaseOID, UnderOID string
	UnderRewritten             bool // Change.UnderRewritten
	Stack                      StackRef
	MergeState                 string
	CreatedAt                  time.Time
}

// MaxChangesBy is how many of those who ask for changes a CrossChange names.
const MaxChangesBy = 3

// PlaceKind is what a ThreadPlace names.
type PlaceKind string

const (
	PlaceNone    PlaceKind = ""        // not known (a thread gone or of another change), or nothing to name
	PlaceWhole   PlaceKind = "whole"   // the change as a whole
	PlaceLine    PlaceKind = "line"    // Path, at Line (0: the file)
	PlaceRequest PlaceKind = "request" // a request to the agents, on no thread
)

// ThreadPlace is where a word or a wait of a change is. Path is as the store holds it:
// checked when shown.
type ThreadPlace struct {
	Kind PlaceKind
	Path string
	Line int64
}

// ConversationMarks are a change's marks of the conversation with the agent
// (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.1): how many of the agents' words
// (kind say) were said after where the user read (all of them when the change has no such
// place), since when the user waits for the agent (the user's last say or request later
// than the agents' last say; zero when not waiting), and where the user read (zero when
// none). The values are as the store holds them: checked when shown.
type ConversationMarks struct {
	Unread        int64
	AwaitingSince time.Time
	ReadAt        time.Time
	// UnreadThread is the thread of the agents' last say, the newest unread one when Unread
	// is not 0 ("" for one on no thread; not checked to be a thread of the change).
	// UnreadLost: that say names a thread by what is no thread's id.
	UnreadThread ThreadID
	UnreadLost   bool
	// WholeUserAt or WholeAgentAt is the time of the last say on no thread, the user's or an
	// agent's (local-canvas design-dash.md 2.4); the other is zero.
	WholeUserAt, WholeAgentAt time.Time
}

// DashCount is what the dashboard counts of one change from its store alone
// (openspec/changes/archive/2026-12-17-tui-redesign design-dashboard.md 6 章): its threads by their state,
// the user's drafts (a reply's draft not a local memo, and a local comment not handed
// off yet) and the agent's replies not taken yet (GHReply.IsProposal). A local memo is
// counted as neither.
type DashCount struct {
	States            StatusCounts
	Drafts, Proposals int64
	// Plans are those of Proposals that are plans (対応案), the rest being replies.
	Plans int64
	// AgentThreads are the unresolved local threads of one's own change an agent started
	// that the user has not opened (ThreadMark.SeenAt), AgentThread the newest of them.
	AgentThreads int64
	AgentThread  ThreadID
	// WaitingAt is the user's last move on the local threads awaiting the agent
	// (TalkWaitingSince), the latest, WaitingThread its thread; OpenRequestAt when the newest
	// request queued or taken was made (zero: none).
	WaitingAt     time.Time
	WaitingThread ThreadID
	OpenRequestAt time.Time
	// NewBy is who wrote the newest of GitHub's comments the user has not seen (a login; ""
	// for none, or one that is no login's form), and NewAt when (NewestNew).
	NewBy string
	NewAt time.Time
}

// AgentWait is what the user waits an agent for: since when (zero: nothing), and what: a
// thread (Thread), a request on none, or the talk of the whole change.
type AgentWait struct {
	Since  time.Time
	Thread ThreadID
	On     PlaceKind // PlaceLine for a thread
}

// LocalAwaiting is what the user waits an agent for on one's own change before its pull
// request (local-canvas design-dash.md 2.4), the newest of: the threads awaiting the agent,
// an open request, and the user's say on no thread that no agent's say on no thread came
// after. Unlike ConversationMarks.AwaitingSince, it ends when the request is finished, the
// thread is resolved or a fix is linked to it.
func LocalAwaiting(n DashCount, m ConversationMarks) AgentWait {
	var out AgentWait
	if !n.WaitingAt.IsZero() {
		out = AgentWait{Since: n.WaitingAt, Thread: n.WaitingThread, On: PlaceLine}
	}
	if n.OpenRequestAt.After(out.Since) {
		out = AgentWait{Since: n.OpenRequestAt, On: PlaceRequest}
	}
	if m.WholeUserAt.After(m.WholeAgentAt) && m.WholeUserAt.After(out.Since) {
		out = AgentWait{Since: m.WholeUserAt, On: PlaceWhole}
	}
	return out
}

// MaxDashThreads is how many threads of one store the dashboard counts; past it, the
// counts are not made (多数).
const MaxDashThreads = 5000

// CrossSummary is what the cross-repo view reads of one store: at most MaxCrossChanges
// live changes, the newest first, and how many more there are.
type CrossSummary struct {
	Changes []CrossChange // one's own changes only
	More    int64
	// Closed are one's own closed changes, the newest first (at most MaxCrossClosed), with
	// their values of the changes table only (no counts): the dashboard's is:closed.
	Closed []CrossChange
	// Merged are one's own closed changes whose pull request was merged, the newest first:
	// at most MaxCrossMerged, and as many older ones whose cleanup left something.
	Merged []CrossMerged
	// Theirs are the pull requests of other people with an open change here, by number
	// (at most MaxOpenTheirs): the cross-repo view marks their rows.
	Theirs map[int]string
	// TheirsAwaiting are, by the pull request's number, how many of the threads the viewer
	// started there someone answered (openspec/changes/archive/2026-12-06-review-others design-review.md 4.1:
	// 返事あり); a number with none is left out.
	TheirsAwaiting map[int]int64
	// TheirsOpen are the open changes of other people's pull requests here, the newest
	// first (at most MaxOpenTheirs; openspec/changes/archive/2026-12-15-cross-repo-first tasks 1.1): what the
	// cross-repo view's screen 2 shows of those GitHub's list does not have, and which of
	// them GitHub has a newer head of.
	TheirsOpen []CrossTheirs
	// MineHeads are those of the heads asked for that one's own changes (in any state)
	// have as their head branch (openspec/changes/cross-planned design.md 3 章); nil when
	// none was asked for or none has.
	MineHeads map[string]bool
	// Linked are the pull request numbers linked to an unclosed change (at most
	// MaxCrossLinked); LinkedFull is whether there were more than MaxCrossLinked.
	Linked     map[int]bool
	LinkedFull bool
	// DashMany: the changes read have more than MaxDashThreads threads, and none of them
	// has its counts (States, Drafts, Proposals) made.
	DashMany bool
	// Requests are the requests to the agents, the newest first (at most
	// MaxCrossRequests): the dashboard's section 4 (openspec/changes/archive/2026-12-17-tui-redesign
	// design-agent.md 4 章).
	Requests []CrossRequest
	// HasGroups: the store has an agent's group of approvals the list shows (#213): the
	// dashboard reads the groups then (approval list's candidates).
	HasGroups bool
}

// CrossRequest is a request to the agents as the dashboard reads it from a store opened
// only to read: its values are as the store holds them, cut in the SQL, and are checked
// when shown (readmodel), never trusted.
type CrossRequest struct {
	ID, ChangeID string
	PRNumber     int64
	Title        string // the change's
	Kind, State  string
	// Note is the user's note, ResultNote the agent's word on how it went (cut to
	// MaxCrossText characters).
	Note, ResultNote     string
	Threads              int64
	CreatedAt, UpdatedAt time.Time
	// Waiting is how many proposals tied to it wait for the user to accept them.
	Waiting int64
	// CreatedBy is who asked (the user, or yugao by itself: actor.UserAuto).
	CreatedBy string
}

// MaxCrossRequests is how many requests of one store the dashboard reads, the newest.
const MaxCrossRequests = 30

// CrossTheirs is an open change of another person's pull request as the cross-repo view
// reads it from a store opened only to read. Its values are as the store holds them, cut
// to their lengths in the SQL, and are checked when shown (readmodel), never trusted.
type CrossTheirs struct {
	Number    int64
	ID, Title string
	Turn      string
	// HeadBranch and Base are the change's branches, PRBase GitHub's base as last synced;
	// Fork whether the head is another repository's; ReviewDecision and Checks the pull
	// request's as last synced; Awaiting how many of the viewer's threads someone answered;
	// Layer as CrossChange's: what joining the stacks reads (stack.go).
	HeadBranch, Base, PRBase string
	Fork                     bool
	ReviewDecision, Checks   string
	Awaiting                 int64
	Layer                    CrossLayer
	// ViewerApproved: the viewer's own latest review, as last synced, approves it.
	ViewerApproved bool
	// Head is the change's head; PRState and PRHead are the pull request's state and
	// head as last synced ("" before the first sync).
	Head, PRState, PRHead string
	UpdatedAt             time.Time // the change's
	// States are the change's threads by their state as the user sees them.
	States StatusCounts
	// Drafts and Proposals are as CrossChange's.
	Drafts, Proposals int64
	// Lane is the change's lane (#221; "" for none).
	Lane Lane
	// Marks are as CrossChange's.
	Marks ConversationMarks
}

// FetchNeeded reports whether GitHub's head of an open pull request, as last synced
// (prState, prHead), is a valid one other than head, the one fetched: the list's
// 新しい push (fetch_needed) and the cross-repo view's count of it.
func FetchNeeded(prState, prHead, head string) bool {
	return prState == PROpen && ValidOID(prHead) && prHead != head
}

// MaxCrossLinked is how many linked pull request numbers one reading of a store keeps.
const MaxCrossLinked = 1000

// MaxCrossHeads is how many heads one reading of a store is asked about.
const MaxCrossHeads = 100

// MaxCrossChanges is how many changes of one store the cross-repo view reads.
const MaxCrossChanges = 50

// MaxCrossClosed is how many closed changes of one store the dashboard reads, the newest
// (openspec/changes/archive/2026-12-17-tui-redesign design-dashboard.md 2 章: is:closed).
const MaxCrossClosed = 20

// MaxCrossText is how many characters of a branch or a title the cross-repo view reads
// of a store and shows.
const MaxCrossText = 256

// The groups of the list of changes (the repository's list and the cross-repo view share
// them: openspec/changes/archive/2026-12-05-cross-repo-view design.md 7 章).
const (
	GroupUser     = 0 // the user's turn (a published change waiting for its review too)
	GroupAgent    = 1 // the agent's turn
	GroupPRClosed = 2 // published, its pull request closed or merged on GitHub
	GroupClosed   = 3 // closed (merged ones too), or a state yugao does not know
)

// BoardGroup is the group of a change in state with turn whose pull request was last
// read as prState ("" before the first sync). A published change whose pull request is
// open is in its turn's group (openspec/changes/archive/2026-12-04-review-response design.md 5.1).
func BoardGroup(state, turn, prState string) int {
	live := state == string(StateOpen) || state == string(StatePublished)
	switch {
	case state == string(StatePublished) && (prState == PRClosed || prState == PRMerged):
		return GroupPRClosed
	case live && turn == string(TurnUser):
		return GroupUser
	case live:
		return GroupAgent
	}
	return GroupClosed
}
