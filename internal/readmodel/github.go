package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The pull request's side (openspec/changes/archive/2026-12-04-review-response design.md 7.2): the GitHub
// threads and comments, the pull request as last read, and what a sync did.

// CommentGitHub is what a comment copied from GitHub has besides a local one.
type CommentGitHub struct {
	URL         termsafe.Text `json:"url,omitempty"` // made again by yugao from checked parts
	Kind        string        `json:"kind"`
	ReviewState *string       `json:"review_state"`
	AuthorType  string        `json:"author_type"`
	Insider     bool          `json:"insider"` // GitHub's authorAssociation says one of the repository's people
	// Mine: the viewer (the token's account) wrote it, whatever GitHub's association (#42).
	Mine       bool `json:"mine,omitempty"`
	Edited     bool `json:"edited"`
	Truncated  bool `json:"truncated"`
	HiddenHTML bool `json:"hidden_html"`
}

// ThreadGitHub is what a GitHub thread has besides a local one.
type ThreadGitHub struct {
	Subject        string        `json:"subject"`
	Path           termsafe.Text `json:"path,omitempty"` // a file thread's, or the path not used as a position
	Resolved       bool          `json:"resolved"`
	Outdated       bool          `json:"outdated"`
	ChangedLocally bool          `json:"changed_locally"`
	Gone           bool          `json:"gone"`
	CanReply       bool          `json:"can_reply"`
	CanResolve     bool          `json:"can_resolve"`
	Awaiting       bool          `json:"awaiting"`
	// NewPush: a thread the viewer started on another person's pull request, made on
	// another commit than the head now (openspec/changes/archive/2026-12-06-review-others design-review.md 4.1).
	NewPush bool `json:"new_push,omitempty"`
	// Theirs: the thread is of another person's pull request (the TUI's only).
	Theirs bool `json:"-"`
	// ResolvedBy is who resolved it on GitHub, as the last sync read it ("" not resolved, or
	// not known; the TUI's only).
	ResolvedBy termsafe.Text `json:"-"`
	// The TUI's only: the user's choices and why a thread is kept from the agent.
	ResolveOnSend bool   `json:"-"`
	Mine          bool   `json:"-"` // the viewer started it: only then may the user resolve it
	ResolveChosen bool   `json:"-"` // the store's choice as it is (to take one off another's thread)
	Hold          string `json:"-"` // auto, hold or give
	HoldReason    string `json:"-"` // "bot", "outsider" or "": who wrote (for hold auto)
	Held          bool   `json:"-"` // the choice keeps it from the agent
}

// PRChecks is the head's checks: the rollup's state and those that failed.
type PRChecks struct {
	State   string          `json:"state"`
	Failing []termsafe.Text `json:"failing"`
	Passed  int             `json:"-"` // how many succeeded (0 also when not counted; the TUI's only)
}

// PRReviewer is one person who reviewed or is asked to.
type PRReviewer struct {
	Login     termsafe.Text `json:"login"`
	Insider   bool          `json:"insider"`
	State     string        `json:"state,omitempty"`
	Requested bool          `json:"requested,omitempty"`
	// The TUI's only: when their latest review was submitted (GitHub's time, zero for none),
	// and whether their request for changes was dismissed (review.Reviewer.Withdrawn).
	At        time.Time `json:"-"`
	Withdrawn bool      `json:"-"`
}

// PRState is a change's pull request as the last sync read it.
type PRState struct {
	Number         int           `json:"number"`
	URL            termsafe.Text `json:"url,omitempty"`
	State          string        `json:"state"`
	ReviewDecision string        `json:"review_decision,omitempty"`
	Checks         PRChecks      `json:"checks"`
	GitHubHeadOID  string        `json:"github_head_oid"`
	// SendMode is how the user's approval sends the replies at first, as the settings say
	// (submit or pending, openspec/changes/archive/2026-12-06-review-others design-pending.md 1 章): the user
	// may change it on the confirmation screen.
	SendMode string `json:"send_mode,omitempty"`
	// Another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3):
	// its author, title and body (the author's, External), whether the body hides HTML,
	// how many commits came since the last review, and whether GitHub's head is not
	// fetched yet.
	Author      *PRAuthor     `json:"author,omitempty"`
	Title       termsafe.Text `json:"title,omitempty"`
	Body        termsafe.Text `json:"body,omitempty"`
	External    bool          `json:"external,omitempty"`
	HiddenHTML  bool          `json:"hidden_html,omitempty"`
	NewPush     int           `json:"new_push,omitempty"`
	FetchNeeded bool          `json:"fetch_needed,omitempty"`
	// Drafts is how many drafts to GitHub of the review of another person's pull request are
	// not sent (the line comments and the body, openspec/changes/archive/2026-12-06-review-others design-review.md 5 章).
	Drafts int `json:"drafts,omitempty"`
	// One's own pull request's title and body as the last sync copied them (#166,
	// openspec/changes/archive/2026-12-15-pr-edit design.md 3.3; External): the body without yugao's markers
	// (CanonBody), Markers counting them; BodyTruncated when the copy was cut.
	Markers       int  `json:"markers,omitempty"`
	BodyTruncated bool `json:"body_truncated,omitempty"`
	// Artifacts counts the pull request's artifacts (#387; nil when it has none): a change's
	// detail only.
	Artifacts *PRArtifacts `json:"artifacts,omitempty"`
	// The TUI's only (the agents get the fields of design.md 7.2).
	IsDraft     bool          `json:"-"`
	Mergeable   string        `json:"-"`
	MergeState  string        `json:"-"`
	Reviewers   []PRReviewer  `json:"-"`
	ViewerLogin termsafe.Text `json:"-"`
	ReadAt      string        `json:"read_at"`
	SyncedAt    time.Time     `json:"-"` // this computer's time of the sync
	Complete    bool          `json:"complete"`
	NotHanded   int           `json:"not_handed"`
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
	// BaseMoved: GitHub changed the pull request's base (#367, ChangeSummary.BaseMoved); nil
	// when it did not.
	BaseMoved *BaseMoved `json:"base_moved,omitempty"`
	// Dropped counts the values not copied for not being of their form.
	Dropped int `json:"-"`
	// Closed: the pull request was merged and the change closed.
	Closed bool `json:"-"`
	// Skipped: the change was synced less than 10 seconds ago; nothing was asked.
	Skipped  bool     `json:"-"`
	Warnings []string `json:"-"`
	// GitHubRate is GitHub's points left as this sync's reading saw them (not Known when
	// it read nothing).
	GitHubRate review.GitHubRate `json:"-"`
}

// PRAuthor is another person's pull request's author: a login ("" when not known), and
// whether they are one of the repository's people or a bot.
type PRAuthor struct {
	Login   termsafe.Text `json:"login"`
	Insider bool          `json:"insider"`
	Bot     bool          `json:"bot"`
}

// WithTheirs adds what another person's pull request shows: c's title and body (the
// author's), s's author, and newPush, the commits since the last review.
func (p *PRState) WithTheirs(c review.Change, s review.PRSnapshot, newPush int) {
	p.External = true
	p.Title, p.Body = termsafe.TextOf(c.Title), termsafe.TextOf(c.Body)
	p.HiddenHTML = len(review.HiddenParts(c.Body)) > 0
	if a := s.Author; a != nil {
		p.Author = &PRAuthor{Login: termsafe.TextOf(a.Login), Insider: a.Insider, Bot: a.Bot}
	}
	p.NewPush = newPush
	p.FetchNeeded = review.FetchNeeded(s.State, s.HeadOID, c.HeadOID)
}

// WithMine adds one's own pull request's title and body as the sync copied them (design.md
// 3.3): GitHub's text (External), the body in the form a proposal is made on (CanonBody)
// and how many of yugao's markers it has. Nothing before the copy has them (TextRead).
func (p *PRState) WithMine(s review.PRSnapshot) {
	if !s.TextRead {
		return
	}
	p.External = true
	p.Title, p.Body = termsafe.TextOf(s.Title), termsafe.TextOf(review.CanonBody(s.Body))
	p.Markers = len(review.OwnMarkers(s.Body))
	p.BodyTruncated = s.BodyCut
}

// PREditState is a proposal of rewriting a pull request's title and body (pr_edit,
// design.md 3.3): the fields it changes only, its writer (the store's), when it was
// written, and Stale when GitHub's copy changed a field it changes since it was made.
type PREditState struct {
	// SetTitle and SetBody tell which fields the proposal changes (a body proposed empty is
	// left out of body but set_body says so).
	SetTitle   bool          `json:"set_title"`
	SetBody    bool          `json:"set_body"`
	Title      termsafe.Text `json:"title,omitempty"`
	Body       termsafe.Text `json:"body,omitempty"`
	Author     termsafe.Text `json:"author"`
	AuthorKind string        `json:"author_kind"`
	UpdatedAt  time.Time     `json:"updated_at"`
	Stale      bool          `json:"stale"`
}

// FromPREdit shows proposal e on the copy snap.
func FromPREdit(e review.PREdit, snap review.PRSnapshot) *PREditState {
	out := &PREditState{Author: vis(string(e.CreatedBy)), AuthorKind: oneOf(string(e.CreatedBy.Kind()), false, authorKinds...),
		UpdatedAt: e.UpdatedAt.UTC()}
	if e.Title != nil {
		out.SetTitle, out.Title = true, termsafe.TextOf(*e.Title)
	}
	if e.Body != nil {
		out.SetBody, out.Body = true, termsafe.TextOf(*e.Body)
	}
	title, body := e.Stale(snap)
	out.Stale = title || body
	return out
}

// FromSnapshot shows s, with the URL made from the repository's names and the number of
// the GitHub threads not handed to the agent.
func FromSnapshot(s review.PRSnapshot, url string, notHanded int) *PRState {
	out := &PRState{Number: s.Number, URL: termsafe.TextOf(url), State: termsafe.String(s.State), IsDraft: s.IsDraft,
		ReviewDecision: termsafe.String(s.ReviewDecision), Mergeable: termsafe.String(s.Mergeable),
		MergeState: termsafe.String(s.MergeState), GitHubHeadOID: termsafe.String(s.HeadOID),
		ViewerLogin: termsafe.TextOf(s.ViewerLogin), ReadAt: timeText(s.ReadAt), SyncedAt: s.SyncedAt,
		Complete: s.Complete, NotHanded: notHanded,
		Checks: PRChecks{State: termsafe.String(s.Checks.State), Failing: []termsafe.Text{}, Passed: s.Checks.Passed}}
	// Only those that failed: a check still running is not failing (GitHub's merge state is
	// UNSTABLE meanwhile all the same).
	for _, name := range s.Checks.Failed() {
		out.Checks.Failing = append(out.Checks.Failing, termsafe.TextOf(name))
	}
	for _, r := range s.Reviewers {
		out.Reviewers = append(out.Reviewers, PRReviewer{Login: termsafe.TextOf(r.Login), Insider: r.Insider,
			State: termsafe.String(r.State), Requested: r.Requested, At: r.SubmittedAt, Withdrawn: r.Withdrawn})
	}
	return out
}

// OriginCode is the code a thread was made on, as it was at the commit it was made on
// (design.md 5.3: the lines above the review on the response screen). The texts went
// through termsafe.Visible.
type OriginCode struct {
	// Missing is why there are no lines ("" when there are).
	Missing string       `json:"missing,omitempty"`
	Lines   []OriginLine `json:"lines"`
}

// OriginLine is one line of OriginCode.
type OriginLine struct {
	N      int           `json:"n"`
	Text   termsafe.Text `json:"text"`
	Target bool          `json:"target"` // a line the thread points at (not one of the lines before)
	// Changed: a commit here since the thread's commit changed or removed the line (a fix).
	Changed bool `json:"changed"`
}

// GHBoard is the pull request's side of a change in the TUI's list.
type GHBoard struct {
	State          string `json:"state,omitempty"` // OPEN, CLOSED, MERGED ("" before the first sync)
	ReviewDecision string `json:"review_decision,omitempty"`
	ChecksState    string `json:"checks_state,omitempty"`
	MergeState     string `json:"-"`        // GitHub's mergeStateStatus (the TUI's only)
	Threads        int    `json:"threads"`  // GitHub threads, the conversation included
	Awaiting       int    `json:"awaiting"` // waiting for an answer
	New            int    `json:"new"`      // with a comment the user has not seen
	// LinkUnverified: the link to the pull request is not signed, or its signature does
	// not check out (L links it again).
	LinkUnverified bool `json:"link_unverified"`
	NewComments    int  `json:"new_count"`   // comments the user has not seen
	NeedsAgent     int  `json:"needs_agent"` // GitHub threads that wait for the agent (未対応)
	Picked         int  `json:"picked"`      // reply drafts put in what to send (送る)
	Held           int  `json:"held"`        // open GitHub threads kept from the agent (渡さない)
	// SyncedAt is this computer's time of the last sync (nil before the first).
	SyncedAt *time.Time `json:"-"`
	// Another person's pull request: its author's login, and whether GitHub has a head
	// not fetched yet (新しい push, F).
	Author      termsafe.Text `json:"author,omitempty"`
	FetchNeeded bool          `json:"fetch_needed,omitempty"`
}
