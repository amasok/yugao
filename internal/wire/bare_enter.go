package wire

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The way into a bare repository (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 3 章,
// design-bare.md 2・4.2): its worktrees found as workspace finds them (Lstat and small
// reads, no git), the one chosen looked for again, and the repository opened in it with
// the common directory that was read (WithCommonDir), so a gitfile pointed elsewhere
// after the look is refused by git's own answer.

var (
	errNotBare     = i18n.Errorf(tNotBare)
	errBareUnknown = i18n.Errorf(tBareUnknown)
	errBareNoPlace = i18n.Errorf(tBareNoPlace)
	// errBareNoPlaceSet is a registered form 3 with no place for its worktrees
	// (design-bare.md 2.1).
	errBareNoPlaceSet = i18n.Errorf(tBareNoPlaceSet)
	errWorktreeGone   = i18n.Errorf(tWorktreeGone)
)

// bareFolder is the folder P of the bare repository whose common directory git answered g
// (design-tui.md 3.1): P/.git and P/.bare give P, name.git itself; P must then be found as
// workspace.FindRepo finds a bare repository, with g as its common directory.
func bareFolder(g repopath.Common) (string, error) {
	gs := g.String()
	var p string
	switch base := filepath.Base(gs); {
	case base == ".git", base == ".bare":
		p = filepath.Dir(gs)
	case strings.HasSuffix(strings.ToLower(base), ".git"):
		p = gs
	default:
		return "", errBareUnknown
	}
	f, err := workspace.FindRepo(p)
	if err != nil {
		return "", err
	}
	if !f.Form.Bare() || !sameDir(f.Common.String(), gs) {
		return "", errBareUnknown
	}
	return p, nil
}

// sameDir reports whether a and b are the same folder (spelt the same, or os.SameFile).
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

// StartBare is the key of the bare repository at p the TUI started in (design-tui.md
// 3.1): its registration's, or, for forms 1 and 2 not registered, p itself, looked up
// by this view only (nothing is written to the registration). Form 3 not registered, or
// registered with no place for its worktrees, is errBareNoPlace.
func (c *CrossServices) StartBare(p string) (string, error) {
	f, err := workspace.FindRepo(p)
	if err != nil {
		return "", err
	}
	if !f.Form.Bare() {
		return "", errNotBare
	}
	if c.book != nil {
		if es, err := c.book.Load(); err == nil {
			for _, e := range es.Repos {
				if e.Duplicate || e.Path == "" || !sameDir(e.Path, p) {
					continue
				}
				if f.Form == workspace.FormNameGit && len(e.Worktrees) == 0 {
					return "", errBareNoPlace
				}
				return e.Key(), nil
			}
		}
	}
	if f.Form == workspace.FormNameGit {
		return "", errBareNoPlace
	}
	c.started = &workspace.Entry{Path: p}
	return c.started.Key(), nil
}

// bareEntry is the entry key (registered, or the one started in) and the bare repository
// found at its path.
func (c *CrossServices) bareEntry(key string) (workspace.Entry, workspace.Found, error) {
	e, ok := c.lookup(key)
	switch {
	case !ok:
		return e, workspace.Found{}, errMissing
	case e.Duplicate:
		return e, workspace.Found{}, i18n.Errorf(tDuplicateRepo)
	case e.Path == "":
		return e, workspace.Found{}, i18n.Errorf(tMissingLocal)
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		return e, f, err
	}
	if !f.Form.Bare() {
		return e, f, errNotBare
	}
	return e, f, nil
}

// shownDir is how a worktree's folder is shown: as it is when relative, its name alone
// when absolute (form 3's place may hold the home folder's path).
func shownDir(dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.Base(dir)
	}
	return dir
}

// Worktrees are the worktrees of the bare repository key to choose one of
// (design-tui.md 3 章), and its store as read only to read. Nothing is made or written.
func (c *CrossServices) Worktrees(ctx context.Context, key string) (readmodel.RepoWorktrees, error) {
	e, f, err := c.bareEntry(key)
	if err != nil {
		return readmodel.RepoWorktrees{}, err
	}
	out := readmodel.RepoWorktrees{Name: termsafe.Visible(c.displayName(key)),
		GitDir: termsafe.VisibleText(filepath.Base(f.Common.String()))}
	if f.Form == workspace.FormNameGit && len(e.Worktrees) == 0 {
		out.Note = say(tBareNoPlaceSet)
	} else {
		w, werr := c.book.Worktrees(e.Path, e.Worktrees)
		if werr != nil {
			out.Note = termsafe.TextOf(reason(werr))
		}
		out.Excluded, out.More, out.Unusable = w.Excluded+w.NoBranch, w.More, w.Unusable
		out.Head = termsafe.VisibleText(w.Head)
		for _, t := range w.List {
			out.Rows = append(out.Rows, readmodel.WorktreeRow{Dir: termsafe.VisibleText(shownDir(t.Dir)),
				Branch: termsafe.VisibleText(t.Branch), Open: termsafe.VisibleText(t.Dir)})
		}
	}
	out.Store, _, _ = peekStoreHeads(ctx, readmodel.CrossRepo{Key: key, Name: out.Name, Worktrees: -1}, f.Common, nil)
	return out, nil
}

// worktreeAt looks for the worktree wt (a WorktreeRow's Open) of the bare repository key
// again (design-bare.md 2 章): its folder and the common directory read, or
// errWorktreeGone when it no longer checks out there.
func (c *CrossServices) worktreeAt(key, wt string) (string, repopath.Common, error) {
	e, f, err := c.bareEntry(key)
	if err != nil {
		return "", repopath.Common{}, err
	}
	if f.Form == workspace.FormNameGit && len(e.Worktrees) == 0 {
		return "", repopath.Common{}, errBareNoPlaceSet
	}
	w, err := c.book.Worktrees(e.Path, e.Worktrees)
	if err != nil {
		return "", repopath.Common{}, err
	}
	// wt is the folder as shown safe: two folders shown the same (differing only in
	// control characters) cannot be told apart, and neither is gone into.
	found := ""
	for _, t := range w.List {
		if wt == "" || termsafe.Visible(t.Dir) != wt {
			continue
		}
		if found != "" {
			return "", repopath.Common{}, errWorktreeGone
		}
		found = t.Dir
	}
	if found == "" {
		return "", repopath.Common{}, errWorktreeGone
	}
	if !filepath.IsAbs(found) {
		found = filepath.Join(e.Path, filepath.FromSlash(found))
	}
	return found, f.Common, nil
}

// WorktreeOpen is how OpenWorktree opens the store: as it is (the zero value), migrated
// from From only (Migrate), or made when there is none at all (Create; with Mine, git is
// asked first about the pull request's head and base, as OpenMine does).
type WorktreeOpen struct {
	Migrate    bool
	From       int
	Create     bool
	Mine       int
	Head, Base string
}

// OpenWorktree looks for the worktree wt of the bare repository key again and opens the
// repository's services in it (design-tui.md 3 章): the common directory git answers must
// be the one read, the store is G/yugao/yugao.db.
func (c *CrossServices) OpenWorktree(ctx context.Context, key, wt string, how WorktreeOpen, opts ...Option) (*Services, error) {
	dir, common, err := c.worktreeAt(key, wt)
	if err != nil {
		return nil, err
	}
	mode := WithoutMigrate()
	switch {
	case how.Migrate:
		mode = WithMigrateFrom(how.From)
	case how.Create:
		repo, err := gitrepo.Open(ctx, c.env, dir)
		if err != nil {
			return nil, err
		}
		if repo.CommonDir().String() != common.String() {
			return nil, ErrOtherCommonDir
		}
		if how.Mine > 0 {
			if err := mineCheck(ctx, repo, how.Mine, how.Head, how.Base); err != nil {
				return nil, err
			}
		}
		mode = WithCreateNew()
	}
	return Open(ctx, dir, append([]Option{WithEnv(c.env), WithCommonDir(common), mode}, opts...)...)
}

// repoDir is the folder to open the registered repository key in and its common
// directory: the repository's own for the normal form (Repo), the worktree wt for a bare
// one (worktreeAt).
func (c *CrossServices) repoDir(key, wt string) (string, repopath.Common, error) {
	if e, ok := c.lookup(key); ok && !e.Duplicate && e.Path != "" {
		if f, err := workspace.FindRepo(e.Path); err == nil && f.Form.Bare() {
			return c.worktreeAt(key, wt)
		}
	}
	return c.Repo(key)
}
