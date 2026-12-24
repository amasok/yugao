package readmodel

import (
	"strings"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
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
	Reason termsafe.Text `json:"reason"`
	Rows   []PlannedRow  `json:"rows"`
	More   int           `json:"more"` // rows beyond MaxPlannedRows
	Notes  []PlannedNote `json:"notes"`
	// src is what it was made of (StatusPlannedOf): FilterPlanned bounds it again.
	src []PlannedRepo
}

// PlannedRow is a worktree whose branch has no change of one's own: Worktree is its
// folder relative to the repository (never an absolute path).
type PlannedRow struct {
	Key      string        `json:"-"`
	Repo     string        `json:"repo"`
	Branch   termsafe.Text `json:"branch"`
	Worktree termsafe.Text `json:"worktree"`
	// Head is the branch whole (Branch is cut to MaxPlannedBranch characters): what the
	// TUI starts a review of once the user said yes. Never printed.
	Head termsafe.Text `json:"-"`
	// Open is the folder the TUI opens the worktree at: Worktree, or the absolute path of a
	// worktree of form 3 (name.git). Never printed: it may hold the home folder's path.
	Open termsafe.Text `json:"-"`
}

// OpenDir is the folder to open the row's worktree at: Open, or Worktree when Open is not
// set.
func (r PlannedRow) OpenDir() termsafe.Text {
	if r.Open != "" {
		return r.Open
	}
	return r.Worktree
}

// RepoKey returns r.Key when set, falling back to r.Repo.
func (r PlannedRow) RepoKey() string {
	if r.Key != "" {
		return r.Key
	}
	return r.Repo
}

// PlannedNote is what of a repository is not a row: the folders that did not check out,
// the worktrees with no branch, those beyond the bounds, and why the repository could not
// be read (Text, "" when it could).
type PlannedNote struct {
	Key      string `json:"-"`
	Repo     string `json:"repo"`
	Excluded int    `json:"excluded"`
	NoBranch int    `json:"no_branch"`
	More     int    `json:"more"`
	// Unusable is how many places of the worktrees were left out (the TUI's note only;
	// openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3 章 の 2).
	Unusable int           `json:"-"`
	Text     termsafe.Text `json:"text"`
}

// RepoKey returns n.Key when set, falling back to n.Repo.
func (n PlannedNote) RepoKey() string {
	if n.Key != "" {
		return n.Key
	}
	return n.Repo
}

// PlannedRepo is one repository's planned branches as read (app.PlannedReads), before
// they are bounded and made safe to show.
type PlannedRepo struct {
	Key                      string
	Name                     string
	Rows                     []PlannedRow
	Excluded, NoBranch, More int
	// Unusable is how many places of its worktrees were left out (openspec/changes/
	// mcp-repos-bare design.md 3 章 の 2): only the TUI shows it.
	Unusable int
	Text     string
}

// RepoKey returns r.Key when set, falling back to r.Name.
func (r PlannedRepo) RepoKey() string {
	if r.Key != "" {
		return r.Key
	}
	return r.Name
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
			head := termsafe.VisibleText(string(row.Branch))
			out.Rows = append(out.Rows, PlannedRow{Key: r.Key, Repo: name, Branch: head.Clip(MaxPlannedBranch),
				Worktree: termsafe.VisibleText(string(row.Worktree)), Head: head, Open: termsafe.VisibleText(string(row.Open))})
		}
		n := PlannedNote{Key: r.Key, Repo: name, Excluded: count(int64(r.Excluded)), NoBranch: count(int64(r.NoBranch)),
			More: count(int64(r.More)), Unusable: count(int64(r.Unusable)), Text: plannedText(r.Text)}
		if n.Excluded > 0 || n.NoBranch > 0 || n.More > 0 || n.Unusable > 0 || n.Text != "" {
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
func plannedText(s string) termsafe.Text {
	return termsafe.TextOf(textfit.Clip(strings.Join(strings.Fields(termsafe.Visible(termsafe.String(s))), " "), maxPlannedText))
}

func plannedBranch(r PlannedRow) termsafe.Text {
	if r.Head != "" {
		return r.Head
	}
	return r.Branch
}

// ApplyMinePlanned removes planned branches that match any unlinked mine PR's (repo, head)
// and sets that worktree on the matching MinePR rows (openspec/changes/archive/2026-12-10-cross-organize/
// design-read.md 2.3). When p is not ok, nothing changes.
func ApplyMinePlanned(mine []MinePR, p StatusPlanned) ([]MinePR, StatusPlanned) {
	if p.State != PlannedOK || len(mine) == 0 {
		return mine, p
	}
	type repoBranch struct {
		repo   string
		branch termsafe.Text
	}
	wtByKey := map[repoBranch]termsafe.Text{}
	if p.src != nil {
		for _, r := range p.src {
			rk := r.Key
			if rk == "" {
				rk = termsafe.Visible(r.Name)
			}
			for _, row := range r.Rows {
				k := repoBranch{rk, termsafe.VisibleText(string(row.Branch))}
				if _, ok := wtByKey[k]; !ok {
					wtByKey[k] = termsafe.VisibleText(string(row.Worktree))
				}
			}
		}
	} else {
		for _, row := range p.Rows {
			k := repoBranch{row.RepoKey(), plannedBranch(row)}
			if _, ok := wtByKey[k]; !ok {
				wtByKey[k] = row.Worktree
			}
		}
	}
	outMine := make([]MinePR, len(mine))
	copy(outMine, mine)
	used := map[repoBranch]bool{}
	for i := range outMine {
		k := repoBranch{outMine[i].RepoKey(), outMine[i].Head}
		if wt, ok := wtByKey[k]; ok && wt != "" {
			outMine[i].Worktree = wt
			used[k] = true
		}
	}
	if len(used) == 0 {
		return outMine, p
	}
	if p.src != nil {
		repos := make([]PlannedRepo, len(p.src))
		for i, r := range p.src {
			rk := r.Key
			if rk == "" {
				rk = termsafe.Visible(r.Name)
			}
			var kept []PlannedRow
			for _, row := range r.Rows {
				if !used[repoBranch{rk, termsafe.VisibleText(string(row.Branch))}] {
					kept = append(kept, row)
				}
			}
			r.Rows = kept
			repos[i] = r
		}
		return outMine, StatusPlannedOf(repos)
	}
	kept := make([]PlannedRow, 0, len(p.Rows))
	for _, row := range p.Rows {
		if !used[repoBranch{row.RepoKey(), plannedBranch(row)}] {
			kept = append(kept, row)
		}
	}
	if len(kept) < len(p.Rows) {
		p.More = 0
	}
	p.Rows = kept
	return outMine, p
}
