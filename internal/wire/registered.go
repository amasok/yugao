package wire

import (
	"context"
	"os"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// registeredRepo is the GitHub owner/name the user registered, in the host's
// registration (repos.toml, or folders.toml while repos.toml does not exist; neither can
// be written by a sandbox), for the repository whose common directory is common (#50).
// The MCP server starts other people's pull requests of that repository only: the store's
// repo_meta and .git/config can be written from a sandbox. It is read again at every
// start, so a registration made or taken away while the server runs counts at once.
type registeredRepo struct {
	common repopath.Common // the repository's common directory (its real path)
	top    repopath.Top    // the work tree the server runs in (git's toplevel, resolved)
	// reg is the global registration (repos.toml) read at every use.
	reg *workspace.Registry
	// env is what git runs with (checkOwnTree).
	env env.Env
}

// RegisteredRepo is "" when the repository is not one registered with an owner/name:
// the work tree is not the registered repository's own (or a linked worktree of it), its
// common directory does not match any single registered path's common directory (by
// os.SameFile, after workspace.FindRepo), two entries share that common directory, or the
// matched entry has no valid GitHub owner/name.
func (r registeredRepo) RegisteredRepo(ctx context.Context) (string, error) {
	_, entry, ok := r.registration(ctx)
	if !ok || entry.GitHub == "" || !workspace.ValidRepoGitHub(entry.GitHub) {
		return "", nil
	}
	return entry.GitHub, nil
}

// registeredScope is the scope of a status's row of r's repository
// (readmodel.CrossRepo.Scope, openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.2): its
// registration's owner/name when that is the one entry's alone, else "".
func registeredScope(r registeredRepo) func(context.Context) string {
	return func(ctx context.Context) string {
		return termsafe.Visible(repoScope(r)(ctx).scope)
	}
}

// registration returns the loaded entries and the single entry whose path's common
// directory (checked with workspace.FindRepo, supporting normal and bare forms) is the
// same file (os.SameFile) as r.common, after checking r.ownTree. It returns false when
// r.ownTree fails, the registration is refused, no entry matches, or two entries share the
// same common directory. It never runs ghq or reads GHQ_ROOT / PATH.
func (r registeredRepo) registration(ctx context.Context) (workspace.Entries, workspace.Entry, bool) {
	if r.common.IsZero() || r.reg == nil || !r.ownTree(ctx) {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	cfi, err := os.Stat(r.common.String())
	if err != nil {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	es, err := r.reg.Load()
	if err != nil || es.Refused != "" {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	var matched workspace.Entry
	hits := 0
	for _, e := range es.Repos {
		if e.Path == "" {
			continue
		}
		f, ferr := workspace.FindRepo(e.Path)
		if ferr != nil {
			continue
		}
		ffi, serr := os.Stat(f.Common.String())
		if serr != nil {
			continue
		}
		if os.SameFile(cfi, ffi) {
			if e.Duplicate {
				return workspace.Entries{}, workspace.Entry{}, false
			}
			matched = e
			hits++
			if hits > 1 {
				return workspace.Entries{}, workspace.Entry{}, false
			}
		}
	}
	if hits != 1 || matched.Duplicate {
		return workspace.Entries{}, workspace.Entry{}, false
	}
	return es, matched, true
}

// ownTree reports whether the work tree the server runs in is the repository's whose
// common directory is common (checkOwnTree). A .git a sandbox made a link or a gitfile to
// another repository's .git is not: that repository's registration is not this work
// tree's.
func (r registeredRepo) ownTree(ctx context.Context) bool {
	return checkOwnTree(ctx, r.env, r.top.String(), r.top, r.common) == nil
}

// ErrForeignGitDir is a work tree whose .git is not the repository's git found from it
// (#54): its store, another repository's records, is not opened.
var ErrForeignGitDir = i18n.Errorf(tForeignGitDir)

// checkOwnTree is nil when dir, in the work tree top (git's toplevel) of the repository
// whose common directory is common, is in that repository's own work tree
// (gitrepo.OwnTree), else ErrForeignGitDir. git runs with e.
func checkOwnTree(ctx context.Context, e env.Env, dir string, top repopath.Top, common repopath.Common) error {
	if !gitrepo.OwnTree(ctx, e, dir, top, common) {
		return ErrForeignGitDir
	}
	return nil
}
