package wire

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/workspace"
)

// The places of a registered repository's worktrees, checked before they are written by
// the TUI's p and `yugao repos set-worktrees` (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md
// 2 章): the one check is workspace.CheckPlaces, on the form found again now.

// placeChecker checks places for an entry with o's home, settings' and state folders.
type placeChecker struct{ o options }

// errNoPlaceChecker is a registration that is only read (no places are written there).
var errNoPlaceChecker = errors.New("wire: the places of worktrees are not written here")

// check checks places for e (workspace.CheckPlaces, its errors as app's), and says whether
// saving them would have the MCP server no longer use [mcp] repos: a place holds the way
// to config.toml (config.Load's ReadChain).
func (pc *placeChecker) check(e workspace.Entry, places []string) (app.PlaceCheck, error) {
	if pc == nil {
		return app.PlaceCheck{}, errNoPlaceChecker
	}
	form := workspace.FormNormal
	if e.Path != "" {
		if f, err := workspace.FindRepo(e.Path); err == nil {
			form = f.Form
		}
	}
	cfgDir, err := pc.o.configDir()
	if err != nil {
		return app.PlaceCheck{}, err
	}
	stateDir, err := stateDirOf(pc.o)
	if err != nil {
		return app.PlaceCheck{}, err
	}
	switch err := workspace.CheckPlaces(form, places, pc.o.home, cfgDir, stateDir); {
	case errors.Is(err, workspace.ErrPlaceMany):
		return app.PlaceCheck{}, app.ErrRepoPlaceMany
	case errors.Is(err, workspace.ErrPlaceForm):
		return app.PlaceCheck{}, app.ErrRepoPlaceForm
	case err != nil:
		return app.PlaceCheck{}, err
	}
	out := app.PlaceCheck{}
	if e.Path == "" || len(places) == 0 {
		return out, nil
	}
	cfg, err := config.Load(pc.o.env)
	if err != nil || len(cfg.MCP.Repos) == 0 {
		return out, nil // [mcp] repos is not used now: nothing changes for it
	}
	dirs, ok := placeDirs(e.Path, places, pc.o.home)
	if !ok {
		out.MCPOff = true // a place under ~/ with no home folder known: none is allowed
		return out, nil
	}
	for _, p := range cfg.ReadChain {
		if pathInside(p, dirs) {
			out.MCPOff = true
		}
	}
	return out, nil
}

// placeDirs are the folders the places rels of the repository at path name (design.md
// 3.1, mcp-repos design.md 6 章 の 1): "" and "." none (path itself), ~/… under home, an
// absolute path as it is, else relative to path. ok is false when one is under ~/ and home
// is not known.
func placeDirs(path string, rels []string, home string) (dirs []string, ok bool) {
	for _, rel := range rels {
		switch {
		case rel == "" || rel == ".":
		case strings.HasPrefix(rel, "~/"):
			if home == "" {
				return nil, false
			}
			dirs = append(dirs, filepath.Join(home, rel[2:]))
		case filepath.IsAbs(rel):
			dirs = append(dirs, rel)
		default:
			dirs = append(dirs, filepath.Join(path, filepath.FromSlash(rel)))
		}
	}
	return dirs, true
}
