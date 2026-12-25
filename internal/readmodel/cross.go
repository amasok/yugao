package readmodel

import (
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The cross-repo view (openspec/changes/archive/2026-12-05-cross-repo-view design.md 5.2, 7 章, 8.1): the
// registered repositories of a folder, each read from its store opened only to read, and
// the other people's open pull requests read from GitHub. Every value read from a store
// may have been written from a sandbox: texts pass termsafe and are cut, numbers are
// bounded, and the values of a known set that are none of it are "?".

// The status of a registered repository.
const (
	CrossOK         = "ok"         // read: Rows are its changes (none: "変更なし")
	CrossMissing    = "missing"    // no such folder
	CrossNoData     = "nodata"     // no store (nothing is made for it)
	CrossUnreadable = "unreadable" // Reason says why
	CrossOlder      = "older"      // a store of an older yugao (Version): it can be migrated
	CrossNewer      = "newer"      // a store of a newer yugao (Version)
)

// CrossRepo is one registered repository of the cross-repo view.
type CrossRepo struct {
	Name string `json:"name"` // the registered name (not a value of its store)
	// Scope is the registration's GitHub owner/name, the repo the MCP server takes
	// (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.2): only when it is one entry's alone
	// (workspace.Scopes), "" otherwise.
	Scope   string        `json:"scope,omitempty"`
	Status  string        `json:"status"`
	Reason  termsafe.Text `json:"reason,omitempty"`  // the status row's text, when not ok
	Version int           `json:"version,omitempty"` // older, newer: the store's version
	Rows    []CrossRow    `json:"rows"`
	More    int           `json:"more,omitempty"` // live changes beyond Rows
	ReadAt  time.Time     `json:"read_at"`
	// Stale: reading it again failed for a while (busy, a time out), and this is the last
	// reading that worked, of ReadAt.
	Stale bool `json:"stale,omitempty"`
	// Key is the registration's unique key (path when present, else github). It stays out
	// of JSON until the status report exposes registrations with keys.
	Key string `json:"-"`
	// Bare, Worktrees, and WorktreeNote record a bare repository and how many worktrees
	// could be read for it (Worktrees < 0 when unreadable or not configured).
	Bare         bool   `json:"bare,omitempty"`
	Worktrees    int    `json:"-"`
	WorktreeNote string `json:"-"`
	// Theirs are the open changes of other people's pull requests here: the pull
	// request's number to the change's id (openspec/changes/archive/2026-12-06-review-others design-theirs.md
	// 3.1: the row's ▸ レビュー中, and enter opens it).
	Theirs map[int]string `json:"-"` // the TUI's only
	// TheirsAwaiting are, by the pull request's number, how many threads of the viewer's
	// someone answered there (design-review.md 4.1: 返事あり n).
	TheirsAwaiting map[int]int `json:"-"`
	// TheirsOpen are the same open changes of other people's pull requests, the newest
	// first (at most review.MaxOpenTheirs, one per number), with their titles: screen 2
	// shows those GitHub's list does not have (openspec/changes/archive/2026-12-15-cross-repo-first design.md
	// 3.1). TheirsFetch are the numbers of them whose pull request GitHub had a newer head
	// of when last synced (新しい push, as the list's fetch_needed).
	TheirsOpen  []TheirsRow  `json:"-"`
	TheirsFetch map[int]bool `json:"-"`
	// Linked are the pull request numbers linked to an unclosed change here (at most
	// 1000), and LinkedFull is whether there were more than 1000
	// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2.2).
	Linked     map[int]bool `json:"-"`
	LinkedFull bool         `json:"-"`
	// GitHub is the registered owner/name when known (""): clones of the same
	// repository share their Linked in UnlinkedMine.
	GitHub string `json:"-"`
	// LocalWatch is the scope the agents' waits are written with while the store has no
	// GitHub owner/name (app.LocalWatchScope), "" when it has one.
	LocalWatch string `json:"-"`
	// Summary is the counts of screen 1 of the cross-repo view (SummarizeRepos), there only
	// in a status (openspec/changes/archive/2026-12-15-cross-repo-first design.md 6).
	Summary *RepoSummary `json:"summary,omitempty"`
	// Threads are the threads of the repository's changes read (Rows and TheirsOpen) by
	// their state as the user sees them (openspec/changes/archive/2026-12-17-tui-redesign design.md 6 章), there
	// only in a status of a repository read.
	Threads *ThreadStateCounts `json:"threads,omitempty"`
	// DashMany: the store has too many threads to count (review.MaxDashThreads), and its
	// rows have no counts (the dashboard's 多数).
	DashMany bool `json:"-"`
	// Closed are one's own closed changes, the newest first (review.MaxCrossClosed), their
	// State "closed" and no counts: the dashboard's is:closed (tui-redesign stage 8).
	Closed []CrossRow `json:"-"`
	// Requests are the requests to the agents, the newest first (CrossRequestsOf): the
	// dashboard's section 4 (tui-redesign stage 10).
	Requests []CrossRequest `json:"-"`
	// Groups are the agents' groups of approvals as approval list shows them, their items
	// judged on the store alone: the dashboard's section 4 (#213, approval-groups
	// design-ui.md 1.1).
	Groups []ListedGroup `json:"-"`
	// Merged are one's own changes merged, the newest first (review.CrossMerged): the
	// dashboard's rows of a day and of what a cleanup left (#258, openspec/changes/archive/2026-12-23-pr-followup
	// design-merge.md 5 章).
	Merged []MergedRow `json:"-"`
	// Reviews are the marks of the reviews of other people's open changes, by the change's
	// id (openspec/changes/archive/2026-12-23-approval-marks design.md 7.1), read for the dashboard only.
	// ReviewsFailed: they could not be read; ReviewsMore: some changes of the store were
	// not read (review.MaxApprovalCandidates).
	Reviews       map[string]ReviewMark `json:"-"`
	ReviewsFailed bool                  `json:"-"`
	ReviewsMore   bool                  `json:"-"`
	// ToSend is what the changes of Approvals have to send, by the change's id, read for the
	// dashboard only (#419): one that could not be counted is not there.
	ToSend map[string]SendCounts `json:"-"`
	// StackEntries are the layers the store gives for joining the stacks (stack.go,
	// openspec/changes/archive/2026-12-25-stacked-prs design.md 2.1): its live changes and those merged within
	// review.MergedShown. StackRepos joins them, with GitHub's lists when they were read.
	StackEntries []StackEntry `json:"-"`
}

// RepoKey returns r.Key when set, falling back to r.Name.
func (r CrossRepo) RepoKey() string {
	if r.Key != "" {
		return r.Key
	}
	return r.Name
}

// TheirsRow is an open change of another person's pull request in a registered
// repository, as screen 2 of the cross-repo view shows it.
type TheirsRow struct {
	Number   int           `json:"number"`
	ChangeID string        `json:"change_id"`
	Title    termsafe.Text `json:"title"`
	Turn     string        `json:"turn"` // user, agent or "?"
	Updated  time.Time     `json:"-"`    // the change's
	// ThreadStates are its threads by their state as the user sees them.
	ThreadStates ThreadStateCounts `json:"-"`
	// Drafts and Proposals are its drafts and the agent's proposals (review.DashCount).
	Drafts    int `json:"-"`
	Proposals int `json:"-"`
	// Lane is the change's lane (#221; "" for none). Out of JSON.
	Lane review.Lane `json:"-"`
	// Unread and AwaitingSince are the conversation's marks (ConvMarksOf). Out of JSON: a
	// mark of what a person read (openspec/changes/archive/2026-12-22-agent-watch design-status.md 11.5).
	Unread        int        `json:"-"`
	AwaitingSince *time.Time `json:"-"`
}

// TheirsOpenOf are the open changes of other people's pull requests ts, their values
// checked, at most review.MaxOpenTheirs and one per number (the first), and the numbers
// of those GitHub had a newer head of (nil when none).
func TheirsOpenOf(ts []review.CrossTheirs) ([]TheirsRow, map[int]bool) {
	var rows []TheirsRow
	var fetch map[int]bool
	seen := map[int]bool{}
	for _, t := range ts {
		if len(rows) >= review.MaxOpenTheirs {
			break
		}
		n := prNumber(t.Number)
		id := termsafe.Visible(t.ID)
		if n == 0 || seen[n] || !review.ValidID(review.PrefixChange, id) {
			continue
		}
		seen[n] = true
		rows = append(rows, TheirsRow{
			Number:   n,
			ChangeID: id,
			Title:    termsafe.VisibleText(t.Title).Clip(review.MaxCrossText),
			Turn:     oneOf(t.Turn, false, "user", "agent"),
			Updated:  t.UpdatedAt,

			ThreadStates: FromStatusCounts(t.States),
			Drafts:       count(t.Drafts),
			Proposals:    count(t.Proposals),
			Lane:         review.LaneOf(string(t.Lane)),
		})
		last := &rows[len(rows)-1]
		last.Unread, last.AwaitingSince = ConvMarksOf(t.Marks)
		if review.FetchNeeded(t.PRState, t.PRHead, t.Head) {
			if fetch == nil {
				fetch = map[int]bool{}
			}
			fetch[n] = true
		}
	}
	return rows, fetch
}

// The marks of a row of the cross-repo view, in the order they are shown (8.1).
const (
	MarkFailed   = "failed"    // ✗ 失敗: an operation of the latest approval failed
	MarkHeld     = "held"      // ⏸ 保留: one is held (approve again)
	MarkSending  = "sending"   // ⇡ 送り出し中
	MarkUser     = "user"      // ● あなたの番
	MarkAgent    = "agent"     // ◆ エージェント
	MarkPRClosed = "pr_closed" // ✗ PR 閉じた
)

var markOrder = map[string]int{MarkFailed: 0, MarkHeld: 1, MarkSending: 2, MarkUser: 3, MarkAgent: 4, MarkPRClosed: 5}

// MaxCount bounds a count shown; a count over it is MaxCount+1 ("9999+").
const MaxCount = 9999

// CrossRow is one change of the cross-repo view.
type CrossRow struct {
	Key      string        `json:"-"`    // registration key (falls back to Repo)
	Repo     string        `json:"repo"` // the registered name
	ChangeID string        `json:"change_id"`
	Head     termsafe.Text `json:"head"`
	Base     termsafe.Text `json:"base"`
	Title    termsafe.Text `json:"title"`
	Turn     string        `json:"turn"`  // user, agent or "?"
	State    string        `json:"state"` // open, published or "?"
	Round    int           `json:"round"`
	PRNumber int           `json:"pr_number,omitempty"` // shown only: no URL is made of it
	Updated  time.Time     `json:"updated_at"`
	// Refs are the change's references outside with a value, by key (#216); none when
	// there are none.
	Refs map[string]string `json:"refs,omitempty"`

	Unresolved int `json:"unresolved"`
	Awaiting   int `json:"awaiting"` // GitHub's threads waiting for an answer (返事がまだ)

	// The latest approval: publish_pr, respond_pr, merge_pr, review_pr, "?" ("" before any), and how
	// many of its operations are on the way, held and failed.
	Approval   string `json:"approval,omitempty"`
	OpsPending int    `json:"ops_pending"`
	OpsHeld    int    `json:"ops_held"`
	OpsFailed  int    `json:"ops_failed"`

	// The pull request as last synced: values of their sets, "?" or "" (not synced).
	PRState        string    `json:"pr_state,omitempty"`
	ReviewDecision string    `json:"review_decision,omitempty"`
	Checks         string    `json:"checks,omitempty"`
	SyncedAt       time.Time `json:"synced_at,omitzero"`
	HandedOffAt    time.Time `json:"handed_off_at,omitzero"`
	// BaseMoved: GitHub changed the pull request's base (#367, ChangeSummary.BaseMoved); nil
	// when it did not.
	BaseMoved *BaseMoved `json:"base_moved,omitempty"`
	// Stack is the stack the change is a layer of (stack.go; nil when it is in none).
	Stack *Stack `json:"stack,omitempty"`

	Mark string `json:"mark"`
	// Edit: a proposal of rewriting the pull request's title and body is there (the TUI's
	// ✎, openspec/changes/archive/2026-12-15-pr-edit design.md 9 章の 5). Out of JSON: status v1 is kept.
	Edit bool `json:"-"`
	// Artifacts are the artifacts to put on the pull request (#387): proposals, and
	// approvals not finished. Out of JSON: status v1 is kept, and Mark tells none of them.
	Artifacts CrossArtifacts `json:"-"`
	// ThreadStates are the change's threads by their state as the user sees them (summed
	// into the repository's threads in a status).
	ThreadStates ThreadStateCounts `json:"-"`
	// Drafts and Proposals are its drafts and the agent's proposals (review.DashCount).
	Drafts    int `json:"-"`
	Proposals int `json:"-"`
	// Lane is the change's lane (#221; "" for none): the TUI's section 4. Out of JSON
	// (status v1 is kept).
	Lane review.Lane `json:"-"`
	// Unread and AwaitingSince are the conversation's marks (ConvMarksOf): the TUI's ✉ and
	// ⏳. Out of JSON: a mark of what a person read (agent-watch design-status.md 11.5).
	Unread        int        `json:"-"`
	AwaitingSince *time.Time `json:"-"`
	// LocalTalk is what the TUI's section 3 shows of the talk with the agent. Out of JSON.
	LocalTalk
	// MineGitHub is what the preview of the TUI's section 2 says of GitHub. Out of JSON.
	MineGitHub
}

// MineGitHub is what the dashboard's preview says of one's own pull request besides its
// row's (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2.5), as last synced.
type MineGitHub struct {
	// ChangesBy are the logins of those who ask for changes (review.MaxChangesBy at most).
	ChangesBy []termsafe.Text `json:"-"`
	// Heads is whether the change's head is GitHub's.
	Heads HeadsState `json:"-"`
	// NewBy is who wrote the newest comment not seen ("" when not known), NewAt when.
	NewBy termsafe.Text `json:"-"`
	NewAt time.Time     `json:"-"`
}

// HeadsState is how the change's head and GitHub's compare.
type HeadsState int

const (
	HeadsUnknown HeadsState = iota
	HeadsSame
	HeadsDiffer
)

// mineGitHubOf is change c's, its values checked.
func mineGitHubOf(c review.CrossChange) MineGitHub {
	out := MineGitHub{NewBy: termsafe.VisibleText(ViewerLogin(c.NewBy)), NewAt: c.NewAt}
	for _, s := range c.ChangesBy {
		if s = ViewerLogin(s); s != "" && len(out.ChangesBy) < review.MaxChangesBy {
			out.ChangesBy = append(out.ChangesBy, termsafe.VisibleText(s))
		}
	}
	if review.ValidOID(c.HeadOID) && review.ValidOID(c.PRHeadOID) {
		out.Heads = HeadsDiffer
		if c.HeadOID == c.PRHeadOID {
			out.Heads = HeadsSame
		}
	}
	return out
}

// LocalTalk is what of one's own change's talk with the agent the dashboard's section 3
// shows (openspec/changes/local-canvas design-dash.md 2.1, 4.1).
type LocalTalk struct {
	// Plans are those of the proposals that are plans; AgentThreads the unresolved threads
	// an agent started and the user has not opened (review.DashCount).
	Plans        int `json:"-"`
	AgentThreads int `json:"-"`
	// LocalAwaiting is since when the user waits an agent (review.LocalAwaiting; nil: not
	// waiting).
	LocalAwaiting *time.Time `json:"-"`
	// UnreadAt and AwaitingAt are where the agents' newest word not read, and what is
	// awaited, are.
	UnreadAt   DashPlace `json:"-"`
	AwaitingAt DashPlace `json:"-"`
}

// DashPlace is a place of a change (review.ThreadPlace), its path made safe and on one line.
type DashPlace struct {
	Kind review.PlaceKind
	Path termsafe.Text
	Line int
}

// DashPlaceOf is p, its values checked.
func DashPlaceOf(p review.ThreadPlace) DashPlace {
	switch p.Kind {
	case review.PlaceWhole, review.PlaceRequest:
		return DashPlace{Kind: p.Kind}
	case review.PlaceLine:
		return DashPlace{Kind: p.Kind, Path: termsafe.TextOf(textfit.OneLine(termsafe.Path(p.Path))).Clip(review.MaxCrossText),
			Line: int(min(max(p.Line, 0), 1<<31-1))}
	}
	return DashPlace{}
}

// localTalkOf is change c's, its values checked.
func localTalkOf(c review.CrossChange) LocalTalk {
	out := LocalTalk{Plans: count(c.Plans), AgentThreads: count(c.AgentThreads), UnreadAt: DashPlaceOf(c.UnreadAt),
		AwaitingAt: DashPlaceOf(c.AwaitingAt)}
	if !c.Wait.Since.IsZero() {
		t := c.Wait.Since
		out.LocalAwaiting = &t
	}
	return out
}

// ConvMarksOf are conversation marks m as a row shows them: the unread count bounded as
// counts are (count), the time waited since nil when not waiting.
func ConvMarksOf(m review.ConversationMarks) (unread int, awaitingSince *time.Time) {
	if !m.AwaitingSince.IsZero() {
		t := m.AwaitingSince
		awaitingSince = &t
	}
	return count(m.Unread), awaitingSince
}

// RepoKey returns r.Key when set, falling back to r.Repo.
func (r CrossRow) RepoKey() string {
	if r.Key != "" {
		return r.Key
	}
	return r.Repo
}

// CrossRowOf is change c of the registered repository repo, its values checked.
func CrossRowOf(repo string, c review.CrossChange) CrossRow {
	r := CrossRow{
		Repo:           repo,
		ChangeID:       textfit.Clip(termsafe.Visible(c.ID), 64),
		Head:           termsafe.VisibleText(c.Head).Clip(256),
		Base:           termsafe.VisibleText(c.Base).Clip(256),
		Title:          termsafe.VisibleText(c.Title).Clip(256),
		Turn:           oneOf(c.Turn, false, "user", "agent"),
		State:          oneOf(c.State, false, "open", "published"),
		Round:          count(c.Round),
		PRNumber:       prNumber(c.PRNumber),
		Updated:        c.UpdatedAt,
		Unresolved:     count(c.Unresolved),
		Awaiting:       count(c.Awaiting),
		Approval:       oneOf(c.ApprovalKind, true, "publish_pr", "respond_pr", "merge_pr", "review_pr"),
		OpsPending:     count(c.OpsPending),
		OpsHeld:        count(c.OpsHeld),
		OpsFailed:      count(c.OpsFailed),
		PRState:        oneOf(c.PRState, true, review.PROpen, review.PRClosed, review.PRMerged),
		ReviewDecision: oneOf(c.ReviewDecision, true, "APPROVED", "CHANGES_REQUESTED", "REVIEW_REQUIRED"),
		Checks:         oneOf(c.Checks, true, "SUCCESS", "FAILURE", "ERROR", "PENDING", "EXPECTED"),
		SyncedAt:       c.SyncedAt,
		HandedOffAt:    c.HandedOffAt,
		Edit:           c.Edit,
	}
	r.Refs = checkedRefs(c.Refs).Values()
	r.Artifacts = CrossArtifacts{Drafts: count(c.Artifacts.Drafts), Waiting: count(c.Artifacts.Waiting),
		Held: count(c.Artifacts.Held), Failed: count(c.Artifacts.Failed)}
	r.BaseMoved = BaseMovedOf(c.State, c.PRState, c.Base, c.PRBase)
	r.Mark = MarkOf(c)
	r.ThreadStates = FromStatusCounts(c.States)
	r.Drafts, r.Proposals = count(c.Drafts), count(c.Proposals)
	r.Lane = review.LaneOf(string(c.Lane))
	r.Unread, r.AwaitingSince = ConvMarksOf(c.Marks)
	r.LocalTalk = localTalkOf(c)
	r.MineGitHub = mineGitHubOf(c)
	return r
}

// MarkOf is the mark of change c's row in the cross-repo view (its values checked as
// CrossRowOf checks them), but for its artifacts (CrossArtifacts): the one place the marks are decided (approval-list design.md 4.1).
func MarkOf(c review.CrossChange) string {
	switch {
	case count(c.OpsFailed) > 0:
		return MarkFailed
	case count(c.OpsHeld) > 0:
		return MarkHeld
	case count(c.OpsPending) > 0:
		return MarkSending
	}
	state := oneOf(c.State, false, "open", "published")
	turn := oneOf(c.Turn, false, "user", "agent")
	pr := oneOf(c.PRState, true, review.PROpen, review.PRClosed, review.PRMerged)
	switch review.BoardGroup(state, turn, pr) {
	case review.GroupUser:
		return MarkUser
	case review.GroupPRClosed:
		return MarkPRClosed
	default:
		return MarkAgent
	}
}

// CrossArtifacts are the counts of the artifacts to put on a change's pull request: the
// proposals, and the approvals not finished (waiting or being sent, held, failed).
type CrossArtifacts struct{ Drafts, Waiting, Held, Failed int }

// NeedYou reports whether one waits for the user: a proposal, or an approval held or failed.
func (a CrossArtifacts) NeedYou() bool { return a.Drafts+a.Held+a.Failed > 0 }

// NeedsYou reports whether a row of mark is one to open in the TUI (● あなたの番, ⏸ 保留,
// ✗ 失敗): those status counts in totals.needs_you.
func NeedsYou(mark string) bool {
	return mark == MarkUser || mark == MarkHeld || mark == MarkFailed
}

// SortCrossRows orders rows as the view shows them (8.1): by their marks, rows with
// threads waiting for an answer first, then the newest first.
func SortCrossRows(rows []CrossRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if markOrder[a.Mark] != markOrder[b.Mark] {
			return markOrder[a.Mark] < markOrder[b.Mark]
		}
		if (a.Awaiting > 0) != (b.Awaiting > 0) {
			return a.Awaiting > 0
		}
		return a.Updated.After(b.Updated)
	})
}

// oneOf is s when it is one of allowed, "" when it is empty and empty is allowed, else "?".
func oneOf(s string, empty bool, allowed ...string) string {
	if s == "" && empty {
		return ""
	}
	for _, a := range allowed {
		if s == a {
			return s
		}
	}
	return "?"
}

// count is n within 0 and MaxCount+1.
func count(n int64) int {
	switch {
	case n < 0:
		return 0
	case n > MaxCount:
		return MaxCount + 1
	}
	return int(n)
}

// prNumber is a pull request's number, 0 when it is not one (outside 1 to 2^31-1).
func prNumber(n int64) int {
	if n < 1 || n > 1<<31-1 {
		return 0
	}
	return int(n)
}

// OtherPR is another person's open pull request of a registered repository (design.md 6
// 章), read from GitHub and kept in memory only.
type OtherPR struct {
	Key    string        `json:"-"`    // registration key (falls back to Repo)
	Repo   string        `json:"repo"` // the registered name
	Number int           `json:"number"`
	Title  termsafe.Text `json:"title"`
	Author termsafe.Text `json:"author"` // a login, or "?"
	Draft  bool          `json:"draft,omitempty"`
	// Ask is direct, team or none (6.1).
	Ask         string          `json:"ask"`
	Teams       []termsafe.Text `json:"teams,omitempty"`
	ViewerTeams []termsafe.Text `json:"viewer_teams,omitempty"`
	TeamsKnown  bool            `json:"-"`
	TeamUnsure  bool            `json:"team_unsure,omitempty"` // shown as チーム?
	UpdatedAt   time.Time       `json:"updated_at"`
	// Scope is the registration's GitHub owner/name it was read for (not printed).
	Scope string `json:"-"`
	// What joins it to a stack (review.OtherPR's; not printed: the stack is the changes').
	Head, Base termsafe.Text   `json:"-"`
	Fork       bool            `json:"-"`
	HeadOID    string          `json:"-"`
	Stack      review.StackRef `json:"-"`
}

// RepoKey returns p.Key when set, falling back to p.Repo.
func (p OtherPR) RepoKey() string {
	if p.Key != "" {
		return p.Key
	}
	return p.Repo
}

// RepoNote is something said of one registered repository (its name). Kind is what is
// said (one of the Note* values), so that it can be told apart without reading Text,
// which is in the display's language (#103).
type RepoNote struct {
	Key  string        `json:"-"`
	Repo string        `json:"repo"`
	Kind string        `json:"kind"`
	Text termsafe.Text `json:"text"`
	// Scope is the registration's GitHub owner/name it is of (not printed; the owner for
	// NoteOwnerCut).
	Scope string `json:"-"`
}

// The kinds of a RepoNote and of a search's note (#103). They do not change with the
// display's language.
const (
	// Of Others' and a status's reviews' notes.
	NoteUnreadable = "unreadable" // the repository's pull requests could not be read
	NoteMore       = "more"       // it has more open pull requests than were read
	NoteOwnerCut   = "owner_cut"  // the owner's repositories beyond the per-call limit were not read
	// Of the mine notes.
	NoteUnconfirmed = "unconfirmed" // the viewer's PRs whose repository's store could not be checked
	NoteFork        = "fork"        // the viewer's PRs from a fork, not shown
	NotePartial     = "partial"     // only some of the viewer's PRs are shown
	// Of the mine notes and of the direct and team notes.
	NoteFailed = "failed" // the search failed
	// Of the direct and team notes.
	NoteScopes = "scopes" // the token lacks read:org
)

// RepoKey returns n.Key when set, falling back to n.Repo.
func (n RepoNote) RepoKey() string {
	if n.Key != "" {
		return n.Key
	}
	return n.Repo
}

// MinePR is an open pull request authored by the viewer in a registered repository
// (openspec/changes/archive/2026-12-10-cross-organize/design.md 4.1, 6 章), read from GitHub and kept in
// memory only.
type MinePR struct {
	Key       string        `json:"-"`
	Repo      string        `json:"repo"`
	Number    int           `json:"number"`
	Title     termsafe.Text `json:"title"`
	Head      termsafe.Text `json:"head"`
	Base      termsafe.Text `json:"base"`
	Draft     bool          `json:"draft,omitempty"`
	UpdatedAt time.Time     `json:"updated_at"`
	Worktree  termsafe.Text `json:"worktree,omitempty"`
	// Reviews and Comments are how many reviews and comments it has on GitHub (#197): the
	// counts only, never what they say.
	Reviews  int `json:"reviews"`
	Comments int `json:"comments"`
	// Scope is the registration's GitHub owner/name it was read for (not printed).
	Scope string `json:"-"`
	// What joins it to a stack besides its branches (review.MinePR's; not printed).
	Fork    bool            `json:"-"`
	HeadOID string          `json:"-"`
	Stack   review.StackRef `json:"-"`
}

// RepoKey returns p.Key when set, falling back to p.Repo.
func (p MinePR) RepoKey() string {
	if p.Key != "" {
		return p.Key
	}
	return p.Repo
}

// MinePROf is p of the registered repository named repo, its texts made safe.
func MinePROf(repo string, p review.MinePR) MinePR {
	return MinePR{
		Repo:      textfit.Clip(termsafe.Visible(repo), 256),
		Number:    prNumber(int64(p.Number)),
		Title:     termsafe.VisibleText(p.Title).Clip(256),
		Head:      termsafe.VisibleText(p.Head).Clip(256),
		Base:      termsafe.VisibleText(p.Base).Clip(256),
		Draft:     p.Draft,
		UpdatedAt: p.UpdatedAt,
		Reviews:   max(p.Reviews, 0),
		Comments:  max(p.Comments, 0),
		Fork:      p.Fork,
		HeadOID:   stackOID(p.HeadOID),
		Stack:     review.StackRefOf(p.Stack.Number, p.Stack.Position, p.Stack.Size),
	}
}

// stackOID is s when it is a commit's id, else "".
func stackOID(s string) string {
	if review.ValidOID(s) {
		return s
	}
	return ""
}

// safeMinePR is p made safe again (it may not have come through MinePROf).
func safeMinePR(p MinePR) MinePR {
	return MinePR{
		Key:       p.Key,
		Repo:      textfit.Clip(termsafe.Visible(p.Repo), 256),
		Number:    p.Number,
		Title:     termsafe.VisibleText(string(p.Title)).Clip(256),
		Head:      termsafe.VisibleText(string(p.Head)).Clip(256),
		Base:      termsafe.VisibleText(string(p.Base)).Clip(256),
		Draft:     p.Draft,
		UpdatedAt: p.UpdatedAt.UTC(),
		Worktree:  termsafe.VisibleText(string(p.Worktree)).Clip(256),
		Reviews:   max(p.Reviews, 0),
		Comments:  max(p.Comments, 0),
		Scope:     p.Scope,
		Fork:      p.Fork,
		HeadOID:   stackOID(p.HeadOID),
		Stack:     review.StackRefOf(p.Stack.Number, p.Stack.Position, p.Stack.Size),
	}
}

// Others are the other people's open pull requests of the registered repositories, in
// the order they are shown: asked of the viewer, of a team, of neither, each newest
// first.
type Others struct {
	PRs []OtherPR `json:"prs"`
	// Notes are the repositories that could not be read and those with more open pull
	// requests than were read.
	Notes []RepoNote `json:"notes,omitempty"`
	// DirectMore and TeamMore are how many requests were beyond those read; MoreRepos is
	// how many registered GitHub repositories exceeded the per-call limit.
	DirectNote string `json:"direct_note,omitempty"`
	TeamNote   string `json:"team_note,omitempty"`
	// DirectNoteKind and TeamNoteKind are why DirectNote and TeamNote are there
	// (NoteScopes or NoteFailed; "" when the note is not there).
	DirectNoteKind string `json:"direct_note_kind,omitempty"`
	TeamNoteKind   string `json:"team_note_kind,omitempty"`
	DirectMore     int    `json:"direct_more,omitempty"`
	TeamMore       int    `json:"team_more,omitempty"`
	MoreRepos      int    `json:"-"`
	// ReadRepos are the GitHub owner/names (lower case) of the repositories this reading
	// (or one before it, kept) read; nil when every repository it was asked of was read.
	// A registration of an owner/name not in it has unknown counts (cross-repo-first
	// design.md 2.1).
	ReadRepos map[string]bool `json:"-"`
	ReadAt    time.Time       `json:"read_at"`
	// Viewer is the token's login the reading was of ("" when not known): /@<it> is the
	// viewer's own rows (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 3 章).
	Viewer string `json:"viewer,omitempty"`
	// TeamsKnown is whether the viewer's organization teams are known for every owner.
	TeamsKnown bool `json:"teams_known,omitempty"`
	// Mine are the viewer's own open pull requests (excluding forks), MineFork fork counts
	// per registered repository, MinePartial whether Mine was truncated, and MineNote why
	// the mine search failed.
	Mine         []MinePR       `json:"mine,omitempty"`
	MineFork     map[string]int `json:"mine_fork,omitempty"`
	MineForkKeys map[string]int `json:"-"`
	MinePartial  bool           `json:"mine_partial,omitempty"`
	MineNote     string         `json:"mine_note,omitempty"`
	// PRsCut and MineCut are whether PRs and Mine were cut at the reading's bound;
	// SearchPartial the owners (lower case) whose searches of the requests failed or had
	// more than they gave, MinePartialOf those whose search of the viewer's own did (not
	// printed: what `events --reviews` compares, #197).
	PRsCut        bool            `json:"-"`
	MineCut       bool            `json:"-"`
	SearchPartial map[string]bool `json:"-"`
	MinePartialOf map[string]bool `json:"-"`
}

// UnlinkedMine filters others.Mine against repos (design-read.md 2.2): pull requests of
// repositories whose store is ok (with !LinkedFull) and not in Linked, or nodata, are
// returned as rows; repositories whose store is older, newer, missing, unreadable, or
// LinkedFull are not emitted and instead counted in notes along with MineFork,
// MinePartial, and MineNote. Clones sharing the same GitHub owner/name share their Linked
// union and must all be readable.
func UnlinkedMine(others Others, repos []CrossRepo) ([]MinePR, []RepoNote) {
	byKey := map[string]CrossRepo{}
	byGitHub := map[string][]CrossRepo{}
	for _, r := range repos {
		rk := r.RepoKey()
		if _, ok := byKey[rk]; !ok {
			byKey[rk] = r
		}
		if r.GitHub != "" {
			k := strings.ToLower(r.GitHub)
			byGitHub[k] = append(byGitHub[k], r)
		}
	}
	confirm := func(key string) (map[int]bool, bool) {
		var group []CrossRepo
		if r, ok := byKey[key]; ok {
			if r.GitHub != "" {
				group = byGitHub[strings.ToLower(r.GitHub)]
			} else {
				group = []CrossRepo{r}
			}
		}
		if len(group) == 0 {
			return nil, false
		}
		linked := map[int]bool{}
		for _, r := range group {
			switch r.Status {
			case CrossNoData:
			case CrossOK:
				if r.LinkedFull {
					return nil, false
				}
				for n := range r.Linked {
					linked[n] = true
				}
			default:
				return nil, false
			}
		}
		return linked, true
	}

	rows := []MinePR{}
	unconfirmed := map[string]int{}
	unconfirmedName := map[string]string{}
	var unconfirmedOrder []string
	for _, p := range others.Mine {
		safe := safeMinePR(p)
		rk := safe.RepoKey()
		linked, ok := confirm(rk)
		if !ok {
			if unconfirmed[rk] == 0 {
				unconfirmedOrder = append(unconfirmedOrder, rk)
				unconfirmedName[rk] = safe.Repo
			}
			unconfirmed[rk]++
			continue
		}
		if !linked[safe.Number] {
			rows = append(rows, safe)
		}
	}

	notes := []RepoNote{}
	for _, key := range unconfirmedOrder {
		n := unconfirmed[key]
		notes = append(notes, RepoNote{Key: key, Repo: unconfirmedName[key], Kind: NoteUnconfirmed, Text: termsafe.TextOf(tMineUnconfirmed.N(i18n.Default(), n, n))})
	}
	if len(others.MineForkKeys) > 0 {
		forkKeys := make([]string, 0, len(others.MineForkKeys))
		for k, n := range others.MineForkKeys {
			if n > 0 {
				forkKeys = append(forkKeys, k)
			}
		}
		sort.Strings(forkKeys)
		for _, k := range forkKeys {
			n := others.MineForkKeys[k]
			repoName := k
			if r, ok := byKey[k]; ok && r.Name != "" {
				repoName = r.Name
			}
			notes = append(notes, RepoNote{Key: k, Repo: textfit.Clip(termsafe.Visible(repoName), 256), Kind: NoteFork, Text: termsafe.TextOf(tMineFork.N(i18n.Default(), n, n))})
		}
	} else if len(others.MineFork) > 0 {
		forkRepos := make([]string, 0, len(others.MineFork))
		for r, k := range others.MineFork {
			if k > 0 {
				forkRepos = append(forkRepos, r)
			}
		}
		sort.Strings(forkRepos)
		for _, r := range forkRepos {
			k := others.MineFork[r]
			notes = append(notes, RepoNote{Repo: textfit.Clip(termsafe.Visible(r), 256), Kind: NoteFork, Text: termsafe.TextOf(tMineFork.N(i18n.Default(), k, k))})
		}
	}
	if others.MinePartial {
		notes = append(notes, RepoNote{Kind: NotePartial, Text: termsafe.TextOf(tMinePartial.In(i18n.Default()))})
	}
	if others.MineNote != "" {
		notes = append(notes, RepoNote{Kind: NoteFailed, Text: termsafe.VisibleText(others.MineNote).Clip(512)})
	}
	return rows, notes
}

// ViewerLogin is s when it is of a login's form (GitHub's: letters, digits and "-", 39 at
// most, not starting with "-"), else "". A bot's ("x[bot]", a GitHub App's token) is "":
// such a viewer has no rows of its own to filter by.
func ViewerLogin(s string) string {
	if s == "" || len(s) > 39 || s[0] == '-' {
		return ""
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-') {
			return ""
		}
	}
	return s
}

// AuthorMe is the author filter of the viewer's own rows (design.md 2.3).
const AuthorMe = "@me"

// CrossFilter is the cross-repo view's filters, all of them at once
// (openspec/changes/archive/2026-12-10-cross-organize/design.md 2 章): "" is none.
type CrossFilter struct {
	Repo   string // a registration key (or name): the rows of it only
	Author string // a login, or AuthorMe
	// Text is the filter typed: a part of the names, branches, titles and logins; or, one
	// word starting with "@", the start of the author's login (names and titles not).
	Text string
	// Labels optionally maps registration keys to their disambiguated display names so
	// Text also matches the label shown on screen.
	Labels map[string]string
}

// Active reports whether any filter is on.
func (f CrossFilter) Active() bool { return f.Repo != "" || f.Author != "" || f.Text != "" }

// CrossMatch tells the rows that pass a CrossFilter (FilterCross).
type CrossMatch struct {
	repo   string
	author string // a login, or AuthorMe
	prefix string // the start of a login (/@…)
	prefOn bool
	text   string // lower case
	viewer string
	labels map[string]string
}

// FilterCross makes f ready to test the rows, viewer being the token's login ("" when not
// known yet): an author equal to it, or "@me" typed, is the viewer's own rows. Logins are
// compared case-insensitively (design.md 2.3).
func FilterCross(f CrossFilter, viewer string) CrossMatch {
	m := CrossMatch{repo: f.Repo, author: f.Author, viewer: ViewerLogin(viewer), labels: f.Labels}
	if m.author != "" && m.author != AuthorMe && m.viewer != "" && strings.EqualFold(m.author, m.viewer) {
		m.author = AuthorMe
	}
	t := f.Text
	if w, ok := strings.CutPrefix(t, "@"); ok && !strings.ContainsFunc(t, unicode.IsSpace) {
		m.prefOn, m.prefix = true, w
		if strings.EqualFold(t, AuthorMe) || m.viewer != "" && strings.EqualFold(w, m.viewer) {
			m.prefix = ""
			m.author2Me()
		}
		return m
	}
	m.text = strings.ToLower(t)
	return m
}

// author2Me is /@me: the viewer's own rows only.
func (m *CrossMatch) author2Me() {
	if m.author == "" {
		m.author = AuthorMe
	} else if m.author != AuthorMe {
		m.author = "\x00" // another's login and the viewer's: none
	}
	m.prefOn = false
}

// byAuthor reports whether the rows are filtered by their author.
func (m CrossMatch) byAuthor() bool { return m.author != "" || m.prefOn }

func (m CrossMatch) texts(s ...string) bool {
	return m.text == "" || strings.Contains(strings.ToLower(strings.Join(s, " ")), m.text)
}

// hasPrefix reports whether login starts with the typed /@… (case ignored).
func (m CrossMatch) hasPrefix(login string) bool {
	return len(login) >= len(m.prefix) && strings.EqualFold(login[:len(m.prefix)], m.prefix)
}

// own reports whether the viewer's own rows pass the author filters.
func (m CrossMatch) own() bool {
	if m.author != "" && m.author != AuthorMe {
		return false
	}
	return !m.prefOn || (m.viewer != "" && m.hasPrefix(m.viewer))
}

func (m CrossMatch) repoTexts(key, name string, rest ...termsafe.Text) []string {
	out := make([]string, 0, len(rest)+2)
	out = append(out, name)
	if lbl := m.labels[key]; lbl != "" && lbl != name {
		out = append(out, lbl)
	}
	for _, t := range rest {
		out = append(out, string(t))
	}
	return out
}

// Change reports whether the viewer's change r passes.
func (m CrossMatch) Change(r CrossRow) bool {
	return (m.repo == "" || r.RepoKey() == m.repo) && m.own() && m.texts(m.repoTexts(r.RepoKey(), r.Repo, r.Head, r.Base, r.Title)...)
}

// Planned reports whether the viewer's planned branch r passes.
func (m CrossMatch) Planned(r PlannedRow) bool {
	return (m.repo == "" || r.RepoKey() == m.repo) && m.own() && m.texts(m.repoTexts(r.RepoKey(), r.Repo, r.Branch)...)
}

// Mine reports whether the viewer's own open pull request p passes.
func (m CrossMatch) Mine(p MinePR) bool {
	return (m.repo == "" || p.RepoKey() == m.repo) && m.own() && m.texts(m.repoTexts(p.RepoKey(), p.Repo, p.Head, p.Base, p.Title)...)
}

// Repo reports whether the row of the registered repository name (its status, or one with
// no author) passes: none does while filtering by author (design.md 2.3).
func (m CrossMatch) Repo(name string) bool {
	return m.RepoByKey(name, name)
}

// RepoByKey reports whether the row of key and display name passes.
func (m CrossMatch) RepoByKey(key, name string) bool {
	return (m.repo == "" || key == m.repo) && !m.byAuthor() && m.texts(m.repoTexts(key, name)...)
}

// Other reports whether another person's pull request p passes. Its author "?" (an account
// gone) passes no author filter.
func (m CrossMatch) Other(p OtherPR) bool {
	if m.repo != "" && p.RepoKey() != m.repo {
		return false
	}
	author := string(p.Author)
	known := author != "" && author != "?"
	switch {
	case m.author == AuthorMe, m.author != "" && (!known || !strings.EqualFold(author, m.author)):
		return false
	case m.prefOn && (!known || !m.hasPrefix(author)):
		return false
	}
	return m.texts(m.repoTexts(p.RepoKey(), p.Repo, p.Title, p.Author)...)
}

// CrossSyncNote is why the cross-repo view's sync (design.md 5.4) did not write a change,
// or a repository: Text is "取り込めません: …" when it was not tried (the checks before
// writing), "取り込めませんでした: …" when it failed. ChangeID is "" for the repository.
type CrossSyncNote struct {
	Key      string        `json:"-"`
	Repo     string        `json:"repo"`
	ChangeID string        `json:"change_id,omitempty"`
	Text     termsafe.Text `json:"text"`
	At       time.Time     `json:"at"`
}

// RepoKey returns n.Key when set, falling back to n.Repo.
func (n CrossSyncNote) RepoKey() string {
	if n.Key != "" {
		return n.Key
	}
	return n.Repo
}

// CrossSync is one round of the cross-repo view's sync.
type CrossSync struct {
	Tried  int             `json:"tried"`
	Synced int             `json:"synced"`
	Notes  []CrossSyncNote `json:"notes,omitempty"`
}

// OtherPROf is p of the registered repository named repo, its texts made safe.
func OtherPROf(repo string, p review.OtherPR) OtherPR {
	out := OtherPR{Repo: repo, Number: p.Number, Title: termsafe.VisibleText(p.Title).Clip(256),
		Author: termsafe.VisibleText(p.Author).Clip(64), Draft: p.Draft, Ask: string(p.Ask),
		TeamsKnown: p.TeamsKnown, TeamUnsure: p.TeamUnsure, UpdatedAt: p.UpdatedAt,
		Head: termsafe.VisibleText(p.Head).Clip(256), Base: termsafe.VisibleText(p.Base).Clip(256),
		Fork: p.Fork, HeadOID: stackOID(p.HeadOID), Stack: review.StackRefOf(p.Stack.Number, p.Stack.Position, p.Stack.Size)}
	for _, t := range p.Teams {
		out.Teams = append(out.Teams, termsafe.VisibleText(t).Clip(256))
	}
	if p.TeamsKnown {
		for _, t := range p.ViewerTeams {
			out.ViewerTeams = append(out.ViewerTeams, termsafe.VisibleText(t).Clip(256))
		}
	}
	return out
}
