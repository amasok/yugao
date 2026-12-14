// Package repopath holds a repository's paths once they were checked (Issue #154 段 c):
// its common directory (Common) and the root of its work tree (Top). They are not plain
// strings, so a path nobody checked (a folder an agent named, a registered path as it is
// written) cannot be handed where a checked one is wanted, and the two cannot be swapped.
//
// Only the functions that check a path make one (internal/archtest's
// TestOnlyCheckersMakeRepoPaths):
//   - ResolveCommon, which resolves every link, called by gitrepo on the common directory
//     git names (rev-parse --git-common-dir);
//   - FoundCommon, which keeps the path as it is, called by workspace on a git folder it
//     looked at with Lstat (not a link, the user's, without commondir);
//   - ResolveTop, which resolves every link of a work tree's root.
//
// The package uses the standard library only.
package repopath

import (
	"io/fs"
	"path/filepath"
)

// Common is a repository's common directory (its git folder). A Resolved one is absolute
// and had no symbolic link left in it when it was made (filepath.EvalSymlinks); a found
// one is kept as the caller looked at it, its last names checked with Lstat by the caller,
// the folders above them not resolved.
//
// Two Commons are compared by their String (==, which would compare how they were made
// too, does not compile).
type Common struct {
	_        [0]func() // not comparable
	path     string
	resolved bool
}

// ResolveCommon is the common directory at p (absolute) with its links resolved. Only
// gitrepo calls it, on the directory git names: resolving a folder an agent may have made
// a link (a work tree's .git) would follow the link.
func ResolveCommon(p string) (Common, error) {
	r, err := resolve(p)
	if err != nil {
		return Common{}, err
	}
	return Common{path: r, resolved: true}, nil
}

// FoundCommon is the common directory at p as it is, its links not resolved: the git
// folder workspace found and checked with Lstat. Only workspace calls it. "" is refused.
func FoundCommon(p string) (Common, error) {
	if p == "" {
		return Common{}, &fs.PathError{Op: "repopath", Path: p, Err: fs.ErrInvalid}
	}
	return Common{path: p}, nil
}

// String is the path ("" for the zero Common).
func (c Common) String() string { return c.path }

// IsZero reports whether c is the zero Common (no directory).
func (c Common) IsZero() bool { return c.path == "" }

// Resolved reports whether c had no symbolic link in it when it was made (ResolveCommon).
func (c Common) Resolved() bool { return c.resolved }

// Top is the root of a repository's work tree: an absolute path with no symbolic link in
// it when it was made (ResolveTop).
type Top struct {
	_    [0]func() // not comparable
	path string
}

// ResolveTop is the work tree's root at p (absolute) with its links resolved.
func ResolveTop(p string) (Top, error) {
	r, err := resolve(p)
	if err != nil {
		return Top{}, err
	}
	return Top{path: r}, nil
}

// String is the path ("" for the zero Top).
func (t Top) String() string { return t.path }

// IsZero reports whether t is the zero Top (no work tree: a bare repository).
func (t Top) IsZero() bool { return t.path == "" }

// resolve is p, absolute, with its links resolved.
func resolve(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", &fs.PathError{Op: "repopath", Path: p, Err: fs.ErrInvalid}
	}
	return filepath.EvalSymlinks(p)
}
