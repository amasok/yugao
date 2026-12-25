package readmodel

import (
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// ArtifactPreview is the values of the screen that puts one artifact on one's own pull
// request (artifact_pr, #387, openspec/changes/pr-artifacts design-write.md 4 章): one
// proposal, as the store has it. It waits in no group and the browser does not approve it.
//
// So far it holds the store's stage only, which approval show writes (8 章): the screen
// that reads GitHub (what is replaced there, the commit the artifact is tied to) and its
// approval come with the confirmation screen.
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
}

func (p ArtifactPreview) ScreenKind() string   { return ScreenArtifact }
func (p ArtifactPreview) ScreenChange() string { return p.ChangeID }
func (p ArtifactPreview) ScreenRepo() string   { return p.Repo.String() }
func (p ArtifactPreview) isScreen()            {}
