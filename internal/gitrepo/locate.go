package gitrepo

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/repopath"
)

// Location is where a folder is (openspec/changes/archive/2026-12-05-cross-repo-view design.md 2 章):
// outside any repository, or in one whose common directory and working tree's root are
// known.
type Location struct {
	// Outside: git said the folder is not in a repository.
	Outside bool
	// Bare: the folder is a bare repository outside any of its worktrees. Common is set,
	// Top is not. The CLI and MCP refuse it as ErrBare.
	Bare bool
	// Common and Top are the repository's common directory and the root of its working
	// tree, both real paths (when not Outside; Top not when Bare).
	Common repopath.Common
	Top    repopath.Top
}

// Locate tells where dir is, running git rev-parse in it with git's messages in English
// (LC_ALL=C), and touching no store: outside a repository (git failed with "not a git
// repository"), in one (a Location with Common and Top), or neither (the error: no git,
// out of time, refused by safe.directory, a repository's .git, …), or a bare repository
// outside its worktrees (Bare). ErrNotRepo is not used
// to tell them apart: it wraps every failure of git.
func Locate(ctx context.Context, e env.Env, dir string) (Location, error) {
	out, err := runC(ctx, e, dir, maxOutput, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) {
			if strings.Contains(ge.Msg, "not a git repository") {
				return Location{Outside: true}, nil
			}
			if strings.Contains(ge.Msg, "path-format") {
				return Location{}, ErrOldGit
			}
			// git's own words after the path ("cannot use bare repository '<path>'
			// (safe.bareRepository is 'explicit')"): a folder named so does not pass.
			if strings.Contains(ge.Msg, "(safe.bareRepository is '") {
				return Location{}, ErrBareRefused
			}
		}
		return Location{}, err
	}
	common := strings.TrimSpace(string(out))
	if !filepath.IsAbs(common) {
		return Location{}, ErrOldGit
	}
	loc, err := repopath.ResolveCommon(common)
	if err != nil {
		return Location{}, err
	}
	common = loc.String()
	// A worktree attached to a bare repository is in a repository like any other; the bare
	// repository itself (outside every work tree) is told as Bare (openspec/changes/
	// ghq-anywhere design-bare.md 4.1). A plain repository's .git is not: it fails below
	// as before (no work tree).
	bare, err := runC(ctx, e, common, maxOutput, "--git-dir="+common, "rev-parse", "--is-bare-repository")
	if err != nil {
		return Location{}, err
	}
	if strings.TrimSpace(string(bare)) == "true" {
		inside, err := runC(ctx, e, dir, maxOutput, "rev-parse", "--is-inside-work-tree")
		if err != nil || strings.TrimSpace(string(inside)) != "true" {
			return Location{Bare: true, Common: loc}, nil
		}
	}
	top, err := runC(ctx, e, dir, maxOutput, "rev-parse", "--show-toplevel")
	if err != nil {
		return Location{}, err
	}
	t, err := repopath.ResolveTop(strings.TrimSpace(string(top)))
	if err != nil {
		return Location{}, err
	}
	return Location{Common: loc, Top: t}, nil
}
