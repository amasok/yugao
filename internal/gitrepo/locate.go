package gitrepo

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
)

// Location is where a folder is (openspec/changes/archive/2026-12-05-cross-repo-view design.md 2 章):
// outside any repository, or in one whose common directory and working tree's root are
// known.
type Location struct {
	// Outside: git said the folder is not in a repository.
	Outside bool
	// Common and Top are the repository's common directory and the root of its working
	// tree, both real paths (when not Outside).
	Common, Top string
}

// Locate tells where dir is, running git rev-parse in it with git's messages in English
// (LC_ALL=C), and touching no store: outside a repository (git failed with "not a git
// repository"), in one (a Location with Common and Top), or neither (the error: no git,
// out of time, refused by safe.directory, a bare repository, …). ErrNotRepo is not used
// to tell them apart: it wraps every failure of git.
func Locate(ctx context.Context, dir string) (Location, error) {
	out, err := runC(ctx, dir, maxOutput, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) {
			if strings.Contains(ge.Msg, "not a git repository") {
				return Location{Outside: true}, nil
			}
			if strings.Contains(ge.Msg, "path-format") {
				return Location{}, ErrOldGit
			}
		}
		return Location{}, err
	}
	common := strings.TrimSpace(string(out))
	if !filepath.IsAbs(common) {
		return Location{}, ErrOldGit
	}
	if common, err = filepath.EvalSymlinks(common); err != nil {
		return Location{}, err
	}
	// As Open: a bare repository, and a worktree attached to one, are refused.
	bare, err := runC(ctx, common, maxOutput, "--git-dir="+common, "rev-parse", "--is-bare-repository")
	if err != nil {
		return Location{}, err
	}
	if strings.TrimSpace(string(bare)) == "true" {
		return Location{}, ErrBare
	}
	top, err := runC(ctx, dir, maxOutput, "rev-parse", "--show-toplevel")
	if err != nil {
		return Location{}, err
	}
	t, err := filepath.EvalSymlinks(strings.TrimSpace(string(top)))
	if err != nil {
		return Location{}, err
	}
	return Location{Common: common, Top: t}, nil
}
