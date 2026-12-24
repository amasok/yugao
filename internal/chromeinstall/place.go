package chromeinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/termsafe"
)

// The checks of the places (design-bridge.md 4 章): what Chrome is made to run, and where
// yugao writes, must not be what a sandboxed agent or another user can change. Every link is
// followed one at a time, and what is passed on the way is looked at as well as the end.

// maxLinks is how many links one path may go through.
const maxLinks = 40

// step is one thing on the way to a path: a folder, a link or the end.
type step struct {
	path string // the folders above it have no links
	fi   fs.FileInfo
}

func (s step) link() bool { return s.fi.Mode()&fs.ModeSymlink != 0 }

// way are the steps from the root to path, its links followed. missing is whether the end,
// or a folder on the way, is not there (steps are those that are).
func way(path string) (steps []step, missing bool, err error) {
	root, err := os.Lstat("/")
	if err != nil {
		return nil, false, i18n.Errorf(tCannotLook, shown(path))
	}
	steps = []step{{"/", root}}
	cur, rest, links := "/", split(path), 0
	for len(rest) > 0 {
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		p := filepath.Join(cur, name)
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return steps, true, nil
		}
		if err != nil {
			return nil, false, i18n.Errorf(tCannotLook, shown(p))
		}
		steps = append(steps, step{p, fi})
		if fi.Mode()&fs.ModeSymlink == 0 {
			cur = p
			continue
		}
		if links++; links > maxLinks {
			return nil, false, i18n.Errorf(tLinks, shown(path))
		}
		to, err := os.Readlink(p)
		if err != nil {
			return nil, false, i18n.Errorf(tCannotLook, shown(p))
		}
		if filepath.IsAbs(to) {
			cur = "/"
		}
		rest = append(split(to), rest...)
	}
	return steps, false, nil
}

func split(p string) []string { return strings.Split(p, "/") }

// shown is a path as the errors and the screens show it.
func shown(p string) termsafe.Text { return termsafe.PathText(p) }

// yours reports whether fi is the user's or root's.
func yours(fi fs.FileInfo) bool { return safefile.OwnedByMe(fi) || safefile.OwnedBy(fi, 0) }

// onTheWay checks a folder or link passed on the way to a place: the user's or root's, and
// no folder where anyone may put another thing in its place (one with the sticky bit, /tmp,
// lets only the owner).
func onTheWay(s step) error {
	switch {
	case !yours(s.fi):
		return i18n.Errorf(tOwner, shown(s.path))
	case !s.link() && s.fi.Mode().Perm()&0o002 != 0 && s.fi.Mode()&fs.ModeSticky == 0:
		return i18n.Errorf(tAnyone, shown(s.path))
	}
	return nil
}

// checkProgram refuses the program at path (absolute) when someone else could change what it
// runs, and returns the real file and whether the group could.
func (o Options) checkProgram(path string) (end string, group bool, err error) {
	steps, missing, err := way(path)
	if err != nil {
		return "", false, err
	}
	last := steps[len(steps)-1]
	if missing || !last.fi.Mode().IsRegular() {
		return "", false, i18n.Errorf(tNotFile, shown(path))
	}
	// The folders that hold the program, or a link to it: every link's, and the end's.
	holds := map[string]bool{filepath.Dir(last.path): true}
	for _, s := range steps {
		if s.link() {
			holds[filepath.Dir(s.path)] = true
		}
	}
	for _, s := range steps {
		if err := onTheWay(s); err != nil {
			return "", false, err
		}
		if s.link() {
			continue
		}
		perm := s.fi.Mode().Perm()
		if perm&0o002 != 0 && (holds[s.path] || s.path == last.path) {
			return "", false, i18n.Errorf(tAnyone, shown(s.path))
		}
		// Passing /tmp is no way in for the group either: with the sticky bit only the owner
		// puts another thing in the place of the next step.
		if perm&0o020 != 0 && (s.fi.Mode()&fs.ModeSticky == 0 || holds[s.path] || s.path == last.path) {
			group = true
		}
	}
	for _, s := range steps {
		if o.Inside(s.path) {
			return "", false, i18n.Errorf(tInRepo, shown(s.path))
		}
	}
	return last.path, group, nil
}

// checkPlace refuses path, a folder or file yugao writes, when it is there and is a link,
// another user's, or one the group or others may write, or when it is in a registered
// repository (there or not yet). there is whether it is.
func (o Options) checkPlace(path string) (there bool, err error) {
	steps, missing, err := way(path)
	if err != nil {
		return false, err
	}
	for _, s := range steps {
		if err := onTheWay(s); err != nil {
			return false, err
		}
		// A link in a repository on the way could be turned elsewhere, though its end is not
		// in one.
		if o.Inside(s.path) {
			return false, i18n.Errorf(tInRepo, shown(s.path))
		}
	}
	for p := path; ; p = filepath.Dir(p) { // what is not there yet, by the folders above it
		if o.Inside(p) {
			return false, i18n.Errorf(tInRepo, shown(path))
		}
		if _, err := os.Lstat(p); err == nil || p == filepath.Dir(p) {
			break
		}
	}
	fi, err := os.Lstat(path)
	if missing && errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	switch {
	case err != nil:
		return false, i18n.Errorf(tCannotLook, shown(path))
	case fi.Mode()&fs.ModeSymlink != 0:
		return false, i18n.Errorf(tPlaceLink, shown(path))
	case !safefile.OwnedByMe(fi):
		return false, i18n.Errorf(tPlaceOwner, shown(path))
	case fi.Mode().Perm()&0o022 != 0:
		return false, i18n.Errorf(tPlaceOthers, shown(path))
	}
	return true, nil
}
