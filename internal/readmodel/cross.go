package readmodel

import (
	"sort"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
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
	Name    string     `json:"name"` // the registered name (not a value of its store)
	Status  string     `json:"status"`
	Reason  string     `json:"reason,omitempty"`  // the status row's text, when not ok
	Version int        `json:"version,omitempty"` // older, newer: the store's version
	Rows    []CrossRow `json:"rows"`
	More    int        `json:"more,omitempty"` // live changes beyond Rows
	ReadAt  time.Time  `json:"read_at"`
	// Stale: reading it again failed for a while (busy, a time out), and this is the last
	// reading that worked, of ReadAt.
	Stale bool `json:"stale,omitempty"`
	// Theirs are the open changes of other people's pull requests here: the pull
	// request's number to the change's id (openspec/changes/archive/2026-12-06-review-others design-theirs.md
	// 3.1: the row's ▸ レビュー中, and enter opens it).
	Theirs map[int]string `json:"-"` // the TUI's only
	// TheirsAwaiting are, by the pull request's number, how many threads of the viewer's
	// someone answered there (design-review.md 4.1: 返事あり n).
	TheirsAwaiting map[int]int `json:"-"`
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
	Repo     string    `json:"repo"` // the registered name
	ChangeID string    `json:"change_id"`
	Head     string    `json:"head"`
	Base     string    `json:"base"`
	Title    string    `json:"title"`
	Turn     string    `json:"turn"`  // user, agent or "?"
	State    string    `json:"state"` // open, published or "?"
	Round    int       `json:"round"`
	PRNumber int       `json:"pr_number,omitempty"` // shown only: no URL is made of it
	Updated  time.Time `json:"updated_at"`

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

	Mark string `json:"mark"`
}

// CrossRowOf is change c of the registered repository repo, its values checked.
func CrossRowOf(repo string, c review.CrossChange) CrossRow {
	r := CrossRow{
		Repo:           repo,
		ChangeID:       clipRunes(termsafe.Visible(c.ID), 64),
		Head:           clipRunes(termsafe.Visible(c.Head), 256),
		Base:           clipRunes(termsafe.Visible(c.Base), 256),
		Title:          clipRunes(termsafe.Visible(c.Title), 256),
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
	}
	switch {
	case r.OpsFailed > 0:
		r.Mark = MarkFailed
	case r.OpsHeld > 0:
		r.Mark = MarkHeld
	case r.OpsPending > 0:
		r.Mark = MarkSending
	default:
		switch review.BoardGroup(r.State, r.Turn, r.PRState) {
		case review.GroupUser:
			r.Mark = MarkUser
		case review.GroupPRClosed:
			r.Mark = MarkPRClosed
		default:
			r.Mark = MarkAgent
		}
	}
	return r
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
	Repo   string `json:"repo"` // the registered name
	Number int    `json:"number"`
	Title  string `json:"title"`
	Author string `json:"author"` // a login, or "?"
	Draft  bool   `json:"draft,omitempty"`
	// Ask is direct, team or none (6.1).
	Ask        string    `json:"ask"`
	Teams      []string  `json:"teams,omitempty"`
	TeamUnsure bool      `json:"team_unsure,omitempty"` // shown as チーム?
	UpdatedAt  time.Time `json:"updated_at"`
}

// RepoNote is something said of one registered repository (its name).
type RepoNote struct {
	Repo string `json:"repo"`
	Text string `json:"text"`
}

// Others are the other people's open pull requests of the registered repositories, in
// the order they are shown: asked of the viewer, of a team, of neither, each newest
// first.
type Others struct {
	PRs []OtherPR `json:"prs"`
	// Notes are the repositories that could not be read and those with more open pull
	// requests than were read.
	Notes []RepoNote `json:"notes,omitempty"`
	// DirectNote and TeamNote say why the requests of the viewer or of the teams could
	// not be told; DirectMore and TeamMore how many requests were beyond those read.
	DirectNote string    `json:"direct_note,omitempty"`
	TeamNote   string    `json:"team_note,omitempty"`
	DirectMore int       `json:"direct_more,omitempty"`
	TeamMore   int       `json:"team_more,omitempty"`
	ReadAt     time.Time `json:"read_at"`
}

// CrossSyncNote is why the cross-repo view's sync (design.md 5.4) did not write a change,
// or a repository: Text is "取り込めません: …" when it was not tried (the checks before
// writing), "取り込めませんでした: …" when it failed. ChangeID is "" for the repository.
type CrossSyncNote struct {
	Repo     string    `json:"repo"`
	ChangeID string    `json:"change_id,omitempty"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
}

// CrossSync is one round of the cross-repo view's sync.
type CrossSync struct {
	Tried  int             `json:"tried"`
	Synced int             `json:"synced"`
	Notes  []CrossSyncNote `json:"notes,omitempty"`
}

// OtherPROf is p of the registered repository named repo, its texts made safe.
func OtherPROf(repo string, p review.OtherPR) OtherPR {
	out := OtherPR{Repo: repo, Number: p.Number, Title: clipRunes(termsafe.Visible(p.Title), 256),
		Author: clipRunes(termsafe.Visible(p.Author), 64), Draft: p.Draft, Ask: string(p.Ask), TeamUnsure: p.TeamUnsure,
		UpdatedAt: p.UpdatedAt}
	for _, t := range p.Teams {
		out.Teams = append(out.Teams, clipRunes(termsafe.Visible(t), 256))
	}
	return out
}
