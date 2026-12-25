package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// ArtifactPreview is the values of the screen that puts one artifact on one's own pull
// request (artifact_pr, #387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章): one
// proposal. It waits in no group and the browser does not approve it.
//
// approval show writes the store's stage of it (8 章); the TUI's confirmation screen, which
// reads GitHub, has Confirm besides (never in JSON).
type ArtifactPreview struct {
	ChangeID string        `json:"change_id"`
	Repo     termsafe.Text `json:"repo"` // owner/name (shown only)
	Number   int           `json:"number"`
	// Name and Type are the artifact's; Body what is sent (the proposal's).
	Name termsafe.Text `json:"name"`
	Type string        `json:"type"`
	Body termsafe.Text `json:"body"`
	// Replaces is the number of the viewer's artifact of the same name among the store's
	// copies (0: none, a new one would be made). A hint: the screen reads GitHub.
	Replaces int `json:"replaces,omitempty"`
	// The proposal's writer (the store's column: shown only, never trusted) and when it
	// was last written.
	ProposedBy   termsafe.Text `json:"proposed_by,omitempty"`
	ProposerKind string        `json:"proposer_kind,omitempty"`
	ProposedAt   time.Time     `json:"proposed_at,omitzero"`
	// Confirm is what the TUI's screen read on GitHub, and what its approval is made on
	// (nil: the store's stage only, which is not approved).
	Confirm *ArtifactConfirm `json:"-"`
}

// ArtifactConfirm is the part of ArtifactPreview read on GitHub when the screen opened
// (app.Publish.PrepareArtifact). The approval compares it with the store in its
// transaction, and the sender reads GitHub again (design-write.md 5・6 章).
type ArtifactConfirm struct {
	// The pull request, by the change's signed link, and the account.
	Owner, RepoName string
	PRNodeID        string
	Viewer          termsafe.Text
	ViewerID        string // GraphQL's node id
	ViewerDBID      int64  // the REST API's id: what tells which artifacts the viewer made
	ReadAt          time.Time
	// DraftMark is the version of the proposal shown (review.ArtifactDraft.Mark).
	DraftMark string
	// CommitOID is the commit the artifact is bound to: the head read on GitHub.
	CommitOID string
	// Before is GitHub's artifact of the viewer's of that very name (nil: a new one is
	// made).
	Before *ArtifactBefore
	// Diff is the lines of the before's body to Body (empty without a before); Added and
	// Removed count its "+" and "-" lines.
	Diff           []EditLine
	Added, Removed int
	// Reapprove: an earlier approval of this name is held or failed (this one discards it);
	// Earlier says why, one a line.
	Reapprove bool
	Earlier   []termsafe.Text
}

// ArtifactBefore is the artifact on GitHub that is replaced.
type ArtifactBefore struct {
	Number    int
	SHA       string // of its whole body (review.ArtifactBodySHA)
	CommitOID string // "" when it is bound to none
	UpdatedAt time.Time
	// Mine: the viewer changed it last; else By is who did.
	Mine bool
	By   termsafe.Text
}

// ArtifactPut is an artifact a send put on a change's pull request, with its number there.
type ArtifactPut struct {
	ChangeID string
	Name     termsafe.Text
	Number   int
}

func (p ArtifactPreview) ScreenKind() string   { return ScreenArtifact }
func (p ArtifactPreview) ScreenChange() string { return p.ChangeID }
func (p ArtifactPreview) ScreenRepo() string   { return p.Repo.String() }
func (p ArtifactPreview) isScreen()            {}
