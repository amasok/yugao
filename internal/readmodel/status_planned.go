package readmodel

import (
	"strings"

	"github.com/amasok/yugao/internal/termsafe"
)

// The planned branches of `yugao status --planned` and get_status {planned: true}
// (openspec/changes/cross-planned design.md 5・6 章): the worktrees of the registered
// repositories whose branch has no change of one's own in the repository's store. The
// keys and the sets of their values are a promise as the status's are, for as long as
// StatusSchemaVersion stays.

// The states of a status's planned branches.
const (
	PlannedOK          = "ok"          // read
	PlannedUnavailable = "unavailable" // not read: no registration, no worktrees' place
)

// The bounds of the planned branches (design.md 6 章).
const (
	MaxPlannedRows   = 200 // rows in all
	MaxPlannedBranch = 128 // characters of a branch shown
	maxPlannedText   = 200 // characters of a repository's note
)

// StatusPlanned are the planned branches of the repositories read, in the registration's
// order and, in each, in the order of the worktrees' folders.
type StatusPlanned struct {
	State  string        `json:"state"`
	Reason string        `json:"reason"`
	Rows   []PlannedRow  `json:"rows"`
	More   int           `json:"more"` // rows beyond MaxPlannedRows
	Notes  []PlannedNote `json:"notes"`
	// src is what it was made of (StatusPlannedOf): FilterPlanned bounds it again.
	src []PlannedRepo
}

// PlannedRow is a worktree whose branch has no change of one's own: Worktree is its
// folder relative to the repository (never an absolute path).
type PlannedRow struct {
	Repo     string `json:"repo"`
	Branch   string `json:"branch"`
	Worktree string `json:"worktree"`
	// Head is the branch whole (Branch is cut to MaxPlannedBranch characters): what the
	// TUI starts a review of once the user said yes. Never printed.
	Head string `json:"-"`
}

// PlannedNote is what of a repository is not a row: the folders that did not check out,
// the worktrees with no branch, those beyond the bounds, and why the repository could not
// be read (Text, "" when it could).
type PlannedNote struct {
	Repo     string `json:"repo"`
	Excluded int    `json:"excluded"`
	NoBranch int    `json:"no_branch"`
	More     int    `json:"more"`
	Text     string `json:"text"`
}

// PlannedRepo is one repository's planned branches as read (app.PlannedOf), before they
// are bounded and made safe to show.
type PlannedRepo struct {
	Name                     string
	Rows                     []PlannedRow
	Excluded, NoBranch, More int
	Text                     string
}

// StatusPlannedOf are the planned branches of repos, in their order: their texts made
// safe to show (a branch cut to MaxPlannedBranch characters), at most MaxPlannedRows rows
// (More counts the others), and a note for each repository with something to say.
func StatusPlannedOf(repos []PlannedRepo) StatusPlanned {
	out := StatusPlanned{State: PlannedOK, Rows: []PlannedRow{}, Notes: []PlannedNote{}, src: repos}
	if out.src == nil {
		out.src = []PlannedRepo{}
	}
	for _, r := range repos {
		name := termsafe.Visible(r.Name)
		for _, row := range r.Rows {
			if len(out.Rows) >= MaxPlannedRows {
				out.More++
				continue
			}
			out.Rows = append(out.Rows, PlannedRow{Repo: name, Branch: clipRunes(termsafe.Visible(row.Branch), MaxPlannedBranch),
				Worktree: termsafe.Visible(row.Worktree), Head: termsafe.Visible(row.Branch)})
		}
		n := PlannedNote{Repo: name, Excluded: count(int64(r.Excluded)), NoBranch: count(int64(r.NoBranch)),
			More: count(int64(r.More)), Text: plannedText(r.Text)}
		if n.Excluded > 0 || n.NoBranch > 0 || n.More > 0 || n.Text != "" {
			out.Notes = append(out.Notes, n)
		}
	}
	out.More = count(int64(out.More))
	return out
}

// PlannedNotRead are planned branches not read, for why.
func PlannedNotRead(why string) StatusPlanned {
	return StatusPlanned{State: PlannedUnavailable, Reason: plannedText(why), Rows: []PlannedRow{}, Notes: []PlannedNote{}}
}

// plannedText is s on one line, safe to show, at most maxPlannedText characters.
func plannedText(s string) string {
	return clipRunes(strings.Join(strings.Fields(termsafe.Visible(termsafe.String(s))), " "), maxPlannedText)
}
