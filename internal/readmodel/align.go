package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// ScreenAlignBase takes the base GitHub changed a pull request to as the change's (#367,
// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章). It waits in no group, and approval show
// does not write it: an agent learns of it from the change's base_moved.
const ScreenAlignBase = "align_base"

// MaxAlignThreads is how many threads that go out of date the screen names (the rest are
// counted).
const MaxAlignThreads = 20

// AlignBasePreview is the confirmation screen align_base (design-tui.md 8 章): the pull
// request as GitHub was read again when the screen opened, what aligning would change here,
// and the fingerprint the approval is made on. Nothing of it is sent to GitHub.
type AlignBasePreview struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo"` // owner/name, the registered one
	Number   int           `json:"number"`
	PRNodeID string        `json:"pr_node_id"`
	// Theirs: another person's pull request (no local branch: no commands are offered).
	Theirs bool          `json:"theirs,omitempty"`
	Head   termsafe.Text `json:"head"`
	// From is the base the change records, To the base GitHub has now.
	From termsafe.Text `json:"from"`
	To   termsafe.Text `json:"to"`
	// LocalOID is the head here, GitHubOID the head on GitHub; HeadMoved when they differ.
	LocalOID  string `json:"local_oid"`
	GitHubOID string `json:"github_oid"`
	HeadMoved bool   `json:"head_moved,omitempty"`
	// HeadRel is how the head here stands to GitHub's when they differ (Align*; "" when it
	// cannot be told: GitHub's commit is not here).
	HeadRel  string        `json:"head_rel,omitempty"`
	Viewer   termsafe.Text `json:"viewer"`
	ViewerID string        `json:"viewer_id"`
	// Additions and Deletions are the diff's size once aligned, Was* its size now; all -1
	// when it is not known (the new base's commit is not here yet: Sized).
	Additions    int `json:"additions"`
	Deletions    int `json:"deletions"`
	WasAdditions int `json:"was_additions"`
	WasDeletions int `json:"was_deletions"`
	// Mixed: once aligned the diff takes in commits that were under the earlier base (the
	// branch still stands on it; design-base.md 5 章).
	Mixed bool `json:"mixed,omitempty"`
	// Threads counts the local line threads whose places are read again, Outdated those of
	// them that go out of date (at most MaxAlignThreads named; MoreOutdated the rest).
	Threads      int           `json:"threads"`
	Outdated     []AlignThread `json:"outdated,omitempty"`
	MoreOutdated int           `json:"more_outdated,omitempty"`
	// Dropped are the approvals not yet sent that aligning throws away: their kinds
	// (Screen*), one an approval.
	Dropped []string `json:"dropped,omitempty"`
	// BaseOID is the commit the diff starts from once aligned (the merge-base with the new
	// base; "" when it is not known yet, as the sizes), DroppedIDs the ids of the approvals
	// Dropped names, in its order. The approval compares both with what it reads again, and
	// refuses as changed when one differs (Issue #400): what the screen said aligning does
	// is what it does.
	BaseOID    string   `json:"base_oid,omitempty"`
	DroppedIDs []string `json:"dropped_ids,omitempty"`
	// Commands are what puts the local branch on GitHub's head (one's own pull request
	// whose head moved; none otherwise): made of checked names and oids only, quoted.
	Commands []string `json:"commands,omitempty"`
	// Fingerprint is review.AlignFingerprint of what was read (64 lower hex).
	Fingerprint string `json:"fingerprint"`
}

// How the head here stands to GitHub's (AlignBasePreview.HeadRel).
const (
	AlignAhead  = "ahead"  // commits here that GitHub has not (a push does)
	AlignBehind = "behind" // commits on GitHub that are not here
	AlignApart  = "apart"  // both: the branch was rewritten on one side
)

// AlignThread is a thread that goes out of date when the base is aligned.
type AlignThread struct {
	ID   string        `json:"id"`
	Path termsafe.Text `json:"path"`
	Line int           `json:"line"`
	By   termsafe.Text `json:"by"`
}

// Sized reports whether the diff's sizes are known.
func (p AlignBasePreview) Sized() bool {
	return p.Additions >= 0 && p.Deletions >= 0 && p.WasAdditions >= 0 && p.WasDeletions >= 0
}

func (p AlignBasePreview) ScreenKind() string   { return ScreenAlignBase }
func (p AlignBasePreview) ScreenChange() string { return p.ChangeID }
func (p AlignBasePreview) ScreenRepo() string   { return p.Repo.String() }
func (p AlignBasePreview) isScreen()            {}

// WebAlign is the browser's screen align_base: AlignBasePreview's values, as text made
// safe again and bounded.
type WebAlign struct {
	Theirs       bool          `json:"theirs,omitempty"`
	Head         termsafe.Text `json:"head"`
	From         termsafe.Text `json:"from"`
	To           termsafe.Text `json:"to"`
	LocalOID     string        `json:"local_oid"`
	GitHubOID    string        `json:"github_oid"`
	HeadMoved    bool          `json:"head_moved,omitempty"`
	HeadRel      string        `json:"head_rel,omitempty"`
	Commands     bool          `json:"commands,omitempty"` // the TUI's screen has commands for the local branch
	PRNodeID     string        `json:"pr_node_id"`
	Viewer       termsafe.Text `json:"viewer"`
	Sized        bool          `json:"sized,omitempty"` // the four sizes below are known
	Additions    int           `json:"additions"`
	Deletions    int           `json:"deletions"`
	WasAdditions int           `json:"was_additions"`
	WasDeletions int           `json:"was_deletions"`
	Mixed        bool          `json:"mixed,omitempty"`
	Threads      int           `json:"threads"`
	Outdated     []AlignThread `json:"outdated,omitempty"`
	MoreOutdated int           `json:"more_outdated,omitempty"`
	Dropped      []string      `json:"dropped,omitempty"`
}

// webAlign is pv as the browser's screen shows it.
func webAlign(pv *AlignBasePreview) *WebAlign {
	w := &WebAlign{Theirs: pv.Theirs, Head: vis(pv.Head), From: vis(pv.From), To: vis(pv.To),
		LocalOID: code(pv.LocalOID), GitHubOID: code(pv.GitHubOID), HeadMoved: pv.HeadMoved,
		HeadRel: oneOf(pv.HeadRel, true, AlignAhead, AlignBehind, AlignApart), Commands: len(pv.Commands) > 0, PRNodeID: code(pv.PRNodeID),
		Viewer: vis(pv.Viewer), Sized: pv.Sized(), Additions: max(pv.Additions, 0), Deletions: max(pv.Deletions, 0),
		WasAdditions: max(pv.WasAdditions, 0), WasDeletions: max(pv.WasDeletions, 0), Mixed: pv.Mixed,
		Threads: max(pv.Threads, 0), MoreOutdated: max(pv.MoreOutdated, 0)}
	for _, t := range pv.Outdated {
		if len(w.Outdated) == MaxAlignThreads {
			w.MoreOutdated++
			continue
		}
		w.Outdated = append(w.Outdated, AlignThread{ID: code(t.ID), Path: vis(t.Path), Line: max(t.Line, 0), By: vis(t.By)})
	}
	for _, k := range pv.Dropped {
		if len(w.Dropped) == maxApprovalNotes {
			break
		}
		w.Dropped = append(w.Dropped, oneOf(k, false, listedKinds...))
	}
	return w
}
