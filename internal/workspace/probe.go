package workspace

import (
	"io/fs"
	"os"
	"time"

	"github.com/amasok/yugao/internal/safefile"
)

// probe is how the files are looked at: whose they must be, and what the tests put
// between the looks (openspec/changes/archive/2026-12-14-test-env design-tests.md 3 章). Folder and Registry
// hold one; the functions without an owner (FindRepo, RepoWorktrees, Locate) use osProbe.
type probe struct {
	uid int // the user whose files are trusted
	// stat and lstat look at a path read from a file (the tests record the paths).
	stat, lstat func(string) (fs.FileInfo, error)
	// opening, when set (by a test), runs between looking at a .git/config and opening it.
	opening func(path string)
	// resolved, when set (by a test), runs after the repository and its worktrees' place
	// are found real, before they are opened.
	resolved func()
	// budget is how long one repository's worktrees are looked at.
	budget time.Duration
}

// osProbe looks at the files as the current user, with nothing put between the looks.
func osProbe() *probe {
	return &probe{uid: os.Getuid(), stat: os.Stat, lstat: os.Lstat, budget: worktreesTimeout}
}

// mine reports whether the file fi describes belongs to p's user.
func (p *probe) mine(fi fs.FileInfo) bool { return safefile.OwnedBy(fi, p.uid) }
