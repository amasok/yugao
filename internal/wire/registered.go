package wire

import (
	"context"
	"path/filepath"

	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// registeredRepo is the GitHub owner/name the user registered, in the cross-repo view's
// folders.toml (the host's settings, which a sandbox cannot write), for the repository
// whose common directory is common (#50). The MCP server starts other people's pull
// requests of that repository only: the store's repo_meta and .git/config can be written
// from a sandbox. It is read again at every start, so a registration made or taken away
// while the server runs counts at once.
type registeredRepo struct {
	common string // the repository's common directory (its real path)
}

// RegisteredRepo is "" when the repository is not one registered with an owner/name:
// its common directory is not <folder>/<name>/.git, the folder has no registration (or
// one that may not be used), the name is not in it, or <folder>/<name> is not what the
// cross-repo view would go into (a link, another user's, a .git that is a file or has
// commondir).
func (r registeredRepo) RegisteredRepo(context.Context) (string, error) {
	if filepath.Base(r.common) != ".git" {
		return "", nil
	}
	dir := filepath.Dir(r.common)
	name := filepath.Base(dir)
	if !workspace.ValidName(name) {
		return "", nil
	}
	f, err := workspace.New(xdg.ConfigDir(), filepath.Dir(dir))
	if err != nil {
		return "", nil
	}
	// The folder is a real path and the name one element: the repository the view would
	// go into is this one only when its .git is the common directory itself.
	if f.RepoDir(name) != dir {
		return "", nil
	}
	reg, err := f.Load()
	if err != nil || reg.Refused != "" {
		return "", nil
	}
	for _, repo := range reg.Repos {
		if repo.Name != name {
			continue
		}
		if repo.GitHub == "" || !workspace.ValidGitHub(repo.GitHub) {
			return "", nil
		}
		if err := f.CheckRepo(name); err != nil {
			return "", nil
		}
		return repo.GitHub, nil
	}
	return "", nil
}
