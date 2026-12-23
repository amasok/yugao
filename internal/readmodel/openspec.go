package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// The openspec changes a review found (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 7
// 章): what the TUI's openspec tab, `yugao openspec` and get_openspec show alike.

// Where a file of an openspec change was read from.
const (
	SpecFromHead    = "head"    // the pull request's head (the file is in its diff)
	SpecFromDefault = "default" // the default branch's remote-tracking ref (or its local branch)
	SpecFromBase    = "base"    // the merge-base (the diff deletes the file)
)

// The kinds of a file of an openspec change: only a file is read.
const (
	SpecFile      = "file"
	SpecSymlink   = "symlink"
	SpecSubmodule = "submodule"
)

// Where a change was found.
const (
	SpecPlaceDescription = "description" // the pull request's description
	SpecPlaceComment     = "comment"     // a GitHub comment
	SpecPlaceDiff        = "diff"        // the pull request's diff has files of it
)

// Openspec is the openspec changes of a review: those its description and its GitHub
// comments name or its diff has files of (8 at most; More counts the rest), with the oids
// their files were read from.
type Openspec struct {
	ChangeID      string          `json:"change_id"`
	HeadOID       string          `json:"head_oid"`
	DefaultBranch string          `json:"default_branch,omitempty"`
	DefaultOID    string          `json:"default_oid,omitempty"`
	NoDefault     bool            `json:"no_default,omitempty"` // no default branch is here: only the diff's files are read
	HeadMissing   bool            `json:"head_missing,omitempty"`
	DiffUnread    bool            `json:"diff_unread,omitempty"` // the diff could not be read (too large, …): only the texts were looked at
	Changes       []OpenspecEntry `json:"changes"`
	More          int             `json:"more,omitempty"`
}

// OpenspecEntry is one openspec change: Found is false when its name is in neither tree
// (it is then only named). Places are where it was found, 3 at most and the diff; Hidden counts the
// places an agent is not shown (comments not handed to it).
type OpenspecEntry struct {
	Name      string          `json:"name"`
	Archived  bool            `json:"archived,omitempty"`
	Dir       string          `json:"dir"`
	Found     bool            `json:"found"`
	Files     []OpenspecFile  `json:"files"`
	Truncated bool            `json:"truncated,omitempty"` // more than 64 files
	Places    []OpenspecPlace `json:"places"`
	Hidden    int             `json:"hidden_places,omitempty"`
}

// OpenspecFile is one Markdown file of a change: its path under the change's folder, the
// commit it is read from and why (From), how the diff changes it ("" not in it), its kind
// (only a file is read) and, for tasks.md, its boxes.
type OpenspecFile struct {
	Path  string         `json:"path"`
	From  string         `json:"from"`
	OID   string         `json:"oid"`
	Diff  string         `json:"diff,omitempty"`
	Kind  string         `json:"kind"`
	Tasks *OpenspecTasks `json:"tasks,omitempty"`
}

// InDiff reports whether the pull request's diff has the file.
func (f OpenspecFile) InDiff() bool { return f.Diff != "" }

// OpenspecTasks are the boxes of a tasks.md: how many are ticked of how many, and (when
// read with the file, and both the merge-base and the head have it) the ones the pull
// request ticked.
type OpenspecTasks struct {
	Done   int             `json:"done"`
	Total  int             `json:"total"`
	Ticked []termsafe.Text `json:"ticked_here,omitempty"`
}

// OpenspecPlace is where a change was found: the description's line, a GitHub comment's
// (its writer, when, its thread), or the diff (its kind alone).
type OpenspecPlace struct {
	Kind   string        `json:"kind"`
	Line   int           `json:"line,omitempty"`
	Author termsafe.Text `json:"author,omitempty"`
	At     string        `json:"at,omitempty"`
	Thread string        `json:"thread,omitempty"`
}

// OpenspecContent is one file of an openspec change, read.
type OpenspecContent struct {
	Change string `json:"change"`
	OpenspecFile
	Text termsafe.Text `json:"text"`
}

// OpenspecResult is get_openspec's (and `yugao openspec --json`'s) result: the changes
// found (only the one named, when a name is given), and the file read when one is.
type OpenspecResult struct {
	Openspec
	File *OpenspecContent `json:"file,omitempty"`
}
