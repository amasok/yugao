package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// RepoWorktrees are the worktrees of a bare repository to choose one of
// (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 3 章): those found right under its folder
// (forms 1 and 2) or under the place set with p (form 3) whose gitfile, record and HEAD
// check out, and its store as read only to read. The TUI's only.
type RepoWorktrees struct {
	// Name is the repository's name to show.
	Name string
	// Rows are the worktrees, in the order of their folders' names.
	Rows []WorktreeRow
	// Excluded are the folders that did not check out or name no branch; More those
	// beyond the bounds.
	Excluded, More int
	// Unusable are the places written that were left out (a link, another's, unreadable;
	// openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3 章 の 2).
	Unusable int
	// Head is the branch the bare repository's HEAD names ("" when not read).
	Head termsafe.Text
	// Store is its store as read only to read: Status (CrossOK, CrossNoData, …), Version
	// and Reason.
	Store CrossRepo
	// Note is why no worktree was looked for or read (form 3 with no place, …): "" none.
	Note termsafe.Text
	// GitDir is the name of its git directory (.git, .bare, name.git), where its store
	// is made (GitDir/yugao).
	GitDir termsafe.Text
}

// WorktreeRow is a worktree of a bare repository.
type WorktreeRow struct {
	// Dir is its folder as shown: relative to the repository, the name alone when absolute.
	Dir    termsafe.Text
	Branch termsafe.Text
	// Open is the folder as found (relative, or form 3's absolute path): what is given back
	// to go into it, looked for again. Never shown: it may hold the home folder's path.
	Open termsafe.Text
}
