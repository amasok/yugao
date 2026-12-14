package wire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// Where yugao starts (openspec/changes/archive/2026-12-05-cross-repo-view design.md 2 章) and the way from
// the cross-repo view into one of its repositories (8.4, 8.5).

// Place is where `yugao` (the TUI) was started.
type Place struct {
	// Cross: open the cross-repo view on Folder (a folder outside any repository, or one
	// with repositories right under it inside a repository above).
	Cross bool
	// Folder is the folder's real path.
	Folder string
	// Upper is the last element of the repository above that was passed over ("" none),
	// made safe to show.
	Upper string
	// Bare is the folder P of the bare repository the TUI started in, outside its
	// worktrees (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 3.1): the global view opens
	// with the screen to choose one of its worktrees (CrossServices.StartBare). "" none.
	Bare string
	// Notice is why the view opened instead of what the folder asked for (the bare
	// repository could not be used, git's safe.bareRepository refused it): shown on top
	// of the view. nil none.
	Notice error
}

// Locate tells whether the TUI started in dir opens the repository's screen or the
// cross-repo view, touching no store: outside any repository the view; in a repository
// whose root is above dir and with repositories right under dir (design.md 2.1) the view
// too; in a repository otherwise its screen. git failing otherwise (no git, refused by
// safe.directory, a bare repository, …) is the error: no empty view is opened. The CLI,
// the MCP server and yugao web use it (a bare repository itself is gitrepo.ErrBare); the
// TUI uses LocateTUI.
//
// opts are the caller's: git runs with the Env of WithEnv.
func Locate(ctx context.Context, dir string, opts ...Option) (Place, error) {
	return locate(ctx, dir, false, opts)
}

// LocateTUI is Locate for the TUI (openspec/changes/archive/2026-12-14-ghq-anywhere design.md 2.1,
// design-tui.md 3.1): in a bare repository itself (outside its worktrees) the global view
// with its worktrees to choose one of (Place.Bare), or with why it cannot (Place.Notice,
// git's safe.bareRepository refusing it too).
func LocateTUI(ctx context.Context, dir string, opts ...Option) (Place, error) {
	return locate(ctx, dir, true, opts)
}

func locate(ctx context.Context, dir string, tui bool, opts []Option) (Place, error) {
	o := newOptions(opts)
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Place{}, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Place{}, err
	}
	loc, err := gitrepo.Locate(ctx, o.env, real)
	if !tui && errors.Is(err, gitrepo.ErrBareRefused) {
		return Place{}, gitrepo.ErrBare
	}
	if errors.Is(err, gitrepo.ErrBareRefused) {
		// git's safe.bareRepository: the global view, saying why (design-tui.md 3.1).
		return Place{Cross: true, Folder: real, Notice: err}, nil
	}
	if err != nil {
		return Place{}, err
	}
	if loc.Outside {
		return Place{Cross: true, Folder: real}, nil
	}
	// The bare repository itself (outside its worktrees): the global view with the screen
	// to choose one of its worktrees, or the view saying why it cannot (design-tui.md 3.1).
	if loc.Bare && !tui {
		return Place{}, gitrepo.ErrBare
	}
	if loc.Bare {
		p, err := bareFolder(loc.Common)
		if err != nil {
			return Place{Cross: true, Folder: real, Notice: err}, nil
		}
		return Place{Cross: true, Folder: real, Bare: p}, nil
	}
	if loc.Top.String() == real {
		return Place{Folder: real}, nil
	}
	if hasDirectRepo(real) {
		return Place{Cross: true, Folder: real, Upper: termsafe.Path(filepath.Base(loc.Top.String()))}, nil
	}
	return Place{Folder: real}, nil
}

// hasDirectRepo reports whether dir has at least one repository directly under it (checked
// with Lstat and small config reads only; no git runs, no store is made).
func hasDirectRepo(dir string) bool {
	d, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer d.Close()
	seen := 0
	for seen < workspace.MaxEntries {
		names, err := d.Readdirnames(256)
		for _, name := range names {
			if strings.HasPrefix(name, ".") {
				continue
			}
			seen++
			if seen > workspace.MaxEntries {
				return false
			}
			if _, ferr := workspace.FindRepo(filepath.Join(dir, name)); ferr == nil {
				return true
			}
		}
		if err != nil || len(names) == 0 {
			break
		}
	}
	return false
}

// StoreVersion is this build's version of the store.
func StoreVersion() int { return store.Version() }

// ConfigFile is where the global registration is kept (repos.toml).
func (c *CrossServices) ConfigFile() string {
	if c.configDir == "" {
		return filepath.Join(c.folder.ConfigDir(), workspace.ReposFile)
	}
	return filepath.Join(c.configDir, workspace.ReposFile)
}

func (c *CrossServices) lookup(key string) (workspace.Entry, bool) {
	if c.book != nil {
		if e, ok := c.book.Lookup(key); ok {
			return e, true
		}
	}
	if c.started != nil && key == c.started.Key() {
		return *c.started, true
	}
	return workspace.Entry{}, false
}

func (c *CrossServices) displayName(key string) string {
	if e, ok := c.lookup(key); ok {
		return entryName(e)
	}
	if filepath.IsAbs(key) {
		return filepath.Base(key)
	}
	return key
}

// Repo is the registered repository identified by key to go into: its folder and its git
// directory, after checking them again with workspace.FindRepo. It runs no git.
func (c *CrossServices) Repo(key string) (dir string, common repopath.Common, err error) {
	e, ok := c.lookup(key)
	if !ok {
		return "", repopath.Common{}, errMissing
	}
	if e.Duplicate {
		return "", repopath.Common{}, i18n.Errorf(tDuplicateRepo)
	}
	if e.Path == "" {
		return "", repopath.Common{}, i18n.Errorf(tMissingLocal)
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		return "", repopath.Common{}, err
	}
	if f.Form.Bare() {
		return "", repopath.Common{}, gitrepo.ErrBare
	}
	return f.Dir, f.Common, nil
}

// Stamp is the size and time of the registered repository key's yugao.db and -wal, by
// Lstat only: the view reads a store again when its stamp changed (design.md 8.3). ""
// when there is none (or the repository may not be read).
func (c *CrossServices) Stamp(key string) string {
	e, ok := c.lookup(key)
	if !ok || e.Duplicate || e.Path == "" {
		return ""
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		return ""
	}
	base := filepath.Join(f.Common.String(), "yugao", "yugao.db")
	var b strings.Builder
	for _, p := range []string{base, base + "-wal"} {
		fi, err := os.Lstat(p)
		if err != nil {
			b.WriteString("-;")
			continue
		}
		fmt.Fprintf(&b, "%d:%d:%d;", fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
	}
	return b.String()
}

// EnterError is why the registered repository key could not be gone into, in words to
// show (design.md 8.4, 8.5): migrating says it was to be migrated first. Any path of the
// repository is replaced with its display name.
func (c *CrossServices) EnterError(key string, migrating bool, err error) string {
	return c.enterError(i18n.Default(), key, migrating, err)
}

// enterError is EnterError in l.
func (c *CrossServices) enterError(l i18n.Lang, key string, migrating bool, err error) string {
	name := key
	var dir string
	if e, ok := c.lookup(key); ok {
		name = entryName(e)
		dir = e.Path
	} else {
		if filepath.IsAbs(key) {
			name = filepath.Base(key)
			dir = key
		} else if c.folder != nil && workspace.ValidName(key) {
			dir = c.folder.RepoDir(key)
		}
	}
	n := termsafe.Visible(name)
	why := func(e error) string {
		s := reasonIn(l, e)
		if dir != "" {
			s = strings.ReplaceAll(s, termsafe.Visible(dir), n)
		}
		return s
	}
	var me *store.MigrateError
	var ve *store.VersionError
	switch {
	case migrating && errors.As(err, &me):
		if me.Backup != "" {
			return tMigrateFailedBackup.F(l, n, me.Step, why(me.Err), me.Reached, termsafe.Visible(me.Backup))
		}
		return tMigrateFailed.F(l, n, me.Step, why(me.Err), me.Reached)
	case errors.Is(err, store.ErrBusy):
		return tEnterBusy.F(l, n)
	case migrating && errors.Is(err, store.ErrVersionChanged):
		return tEnterVersionChanged.F(l, n)
	case migrating && errors.Is(err, store.ErrBackup):
		// ErrBackup's own words are the same in every language: only what follows is shown.
		return tEnterNoBackup.F(l, n, strings.TrimPrefix(why(err), store.ErrBackup.Error()+": "))
	case migrating:
		return tEnterMigrateFailed.F(l, n, why(err))
	case errors.Is(err, store.ErrNoData):
		return tEnterNoData.F(l, n)
	case errors.As(err, &ve) && ve.Older():
		return tEnterOlder.F(l, n)
	case errors.As(err, &ve):
		return tEnterNewer.F(l, n)
	}
	return tEnterFailed.F(l, n, why(err))
}
