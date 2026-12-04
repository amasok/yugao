package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The pull request's side (openspec/changes/review-response design.md 7.2): the GitHub
// threads and comments, the pull request as last read, and what a sync did.

// CommentGitHub is what a comment copied from GitHub has besides a local one.
type CommentGitHub struct {
	URL         string  `json:"url,omitempty"` // made again by yugao from checked parts
	Kind        string  `json:"kind"`
	ReviewState *string `json:"review_state"`
	AuthorType  string  `json:"author_type"`
	Insider     bool    `json:"insider"`
	Edited      bool    `json:"edited"`
	Truncated   bool    `json:"truncated"`
	HiddenHTML  bool    `json:"hidden_html"`
}

// ThreadGitHub is what a GitHub thread has besides a local one.
type ThreadGitHub struct {
	Subject        string `json:"subject"`
	Path           string `json:"path,omitempty"` // a file thread's, or the path not used as a position
	Resolved       bool   `json:"resolved"`
	Outdated       bool   `json:"outdated"`
	ChangedLocally bool   `json:"changed_locally"`
	Gone           bool   `json:"gone"`
	CanReply       bool   `json:"can_reply"`
	CanResolve     bool   `json:"can_resolve"`
	Awaiting       bool   `json:"awaiting"`
}

// PRChecks is the head's checks: the rollup's state and those that failed.
type PRChecks struct {
	State   string   `json:"state"`
	Failing []string `json:"failing"`
}

// PRReviewer is one person who reviewed or is asked to.
type PRReviewer struct {
	Login     string `json:"login"`
	Insider   bool   `json:"insider"`
	State     string `json:"state,omitempty"`
	Requested bool   `json:"requested,omitempty"`
}

// PRState is a change's pull request as the last sync read it.
type PRState struct {
	Number         int          `json:"number"`
	URL            string       `json:"url,omitempty"`
	State          string       `json:"state"`
	IsDraft        bool         `json:"is_draft,omitempty"`
	ReviewDecision string       `json:"review_decision,omitempty"`
	Checks         PRChecks     `json:"checks"`
	Mergeable      string       `json:"mergeable,omitempty"`
	MergeState     string       `json:"merge_state,omitempty"`
	GitHubHeadOID  string       `json:"github_head_oid"`
	Reviewers      []PRReviewer `json:"reviewers,omitempty"`
	ViewerLogin    string       `json:"viewer_login,omitempty"`
	ReadAt         string       `json:"read_at"`
	SyncedAt       time.Time    `json:"-"` // this computer's time of the sync
	Complete       bool         `json:"complete"`
	NotHanded      int          `json:"not_handed"`
}

// SyncResult is what a sync did (sync_reviews, design.md 7.1): numbers and the pull
// request's state, never another person's text.
type SyncResult struct {
	PR            *PRState `json:"pr"`
	Fresh         bool     `json:"fresh"`
	RetryAfterSec int      `json:"retry_after_sec,omitempty"`
	NewThreads    int      `json:"new_threads"`
	NewComments   int      `json:"new_comments"`
	NotHanded     int      `json:"not_handed"`
	Complete      bool     `json:"complete"`
	// Dropped counts the values not copied for not being of their form.
	Dropped int `json:"dropped,omitempty"`
	// Closed: the pull request was merged and the change closed.
	Closed bool `json:"closed,omitempty"`
	// Skipped: the change was synced less than 10 seconds ago; nothing was asked.
	Skipped  bool     `json:"-"`
	Warnings []string `json:"warnings,omitempty"`
}

// FromSnapshot shows s, with the URL made from the repository's names and the number of
// the GitHub threads not handed to the agent.
func FromSnapshot(s review.PRSnapshot, url string, notHanded int) *PRState {
	out := &PRState{Number: s.Number, URL: termsafe.String(url), State: termsafe.String(s.State), IsDraft: s.IsDraft,
		ReviewDecision: termsafe.String(s.ReviewDecision), Mergeable: termsafe.String(s.Mergeable),
		MergeState: termsafe.String(s.MergeState), GitHubHeadOID: termsafe.String(s.HeadOID),
		ViewerLogin: termsafe.String(s.ViewerLogin), ReadAt: timeText(s.ReadAt), SyncedAt: s.SyncedAt,
		Complete: s.Complete, NotHanded: notHanded,
		Checks: PRChecks{State: termsafe.String(s.Checks.State), Failing: []string{}}}
	for _, it := range s.Checks.Items {
		out.Checks.Failing = append(out.Checks.Failing, termsafe.String(it.Name))
	}
	for _, r := range s.Reviewers {
		out.Reviewers = append(out.Reviewers, PRReviewer{Login: termsafe.String(r.Login), Insider: r.Insider,
			State: termsafe.String(r.State), Requested: r.Requested})
	}
	return out
}

// GHBoard is the pull request's side of a change in the TUI's list.
type GHBoard struct {
	State          string `json:"state,omitempty"` // OPEN, CLOSED, MERGED ("" before the first sync)
	ReviewDecision string `json:"review_decision,omitempty"`
	ChecksState    string `json:"checks_state,omitempty"`
	Threads        int    `json:"threads"`   // GitHub threads, the conversation included
	Awaiting       int    `json:"awaiting"`  // waiting for an answer
	New            int    `json:"new"`       // with a comment the user has not seen
	Unsigned       bool   `json:"unsigned"`  // the link to the pull request was never signed
	NewComments    int    `json:"new_count"` // comments the user has not seen
}
