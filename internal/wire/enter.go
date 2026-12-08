package wire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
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
}

// Locate tells whether the TUI started in dir opens the repository's screen or the
// cross-repo view, touching no store: outside any repository the view; in a repository
// whose root is above dir and with repositories right under dir (design.md 4 章) the
// view too; in a repository otherwise its screen. git failing otherwise (no git, refused
// by safe.directory, a bare repository, …) is the error: no empty view is opened.
func Locate(ctx context.Context, dir string) (Place, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Place{}, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Place{}, err
	}
	loc, err := gitrepo.Locate(ctx, real)
	if err != nil {
		return Place{}, err
	}
	if loc.Outside {
		return Place{Cross: true, Folder: real}, nil
	}
	if loc.Top == real {
		return Place{Folder: real}, nil
	}
	f, err := workspace.New(xdg.ConfigDir(), real)
	if err != nil {
		return Place{Folder: real}, nil
	}
	if s, err := f.Scan(); err == nil && len(s.Candidates) > 0 {
		return Place{Cross: true, Folder: real, Upper: termsafe.Visible(filepath.Base(loc.Top))}, nil
	}
	return Place{Folder: real}, nil
}

// StoreVersion is this build's version of the store.
func StoreVersion() int { return store.Version() }

// ConfigFile is where the registration is kept (folders.toml).
func (c *CrossServices) ConfigFile() string {
	return filepath.Join(c.folder.ConfigDir(), workspace.FoldersFile)
}

// Repo is the registered repository name to go into: its folder and its .git, after
// checking them again as the cross-repo view does (design.md 4 章: not a link, the
// user's, .git a folder without commondir). It runs no git. The .git is not resolved: the
// folder is a real path and the name one element, so it is the real path of the .git
// checked; a .git made a link afterwards resolves elsewhere and is refused
// (WithCommonDir).
func (c *CrossServices) Repo(name string) (dir, common string, err error) {
	if err := c.folder.CheckRepo(name); err != nil {
		return "", "", err
	}
	dir = c.folder.RepoDir(name)
	return dir, filepath.Join(dir, ".git"), nil
}

// Stamp is the size and time of the registered repository name's yugao.db and -wal, by
// Lstat only: the view reads a store again when its stamp changed (design.md 8.3). ""
// when there is none (or the name may not be read).
func (c *CrossServices) Stamp(name string) string {
	if !workspace.ValidName(name) {
		return ""
	}
	base := filepath.Join(c.folder.RepoDir(name), ".git", "yugao", "yugao.db")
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

// EnterError is why the registered repository name could not be gone into, in words to
// show (design.md 8.4, 8.5): migrating says it was to be migrated first. The paths in it
// are the repository's name and below.
func (c *CrossServices) EnterError(name string, migrating bool, err error) string {
	n := termsafe.Visible(name)
	why := func(e error) string {
		s := reason(e)
		if dir := c.folder.RepoDir(name); dir != "" {
			s = strings.ReplaceAll(s, termsafe.Visible(dir), n)
		}
		return s
	}
	var me *store.MigrateError
	var ve *store.VersionError
	switch {
	case migrating && errors.As(err, &me):
		s := fmt.Sprintf("%s を移せませんでした: 移行 %d で失敗しました (%s)。版 %d のままで、何も移していません", n, me.Step, why(me.Err), me.Reached)
		if me.Backup != "" {
			s += "。移す前の写しは backups/" + termsafe.Visible(me.Backup) + " です"
		}
		return s
	case errors.Is(err, store.ErrBusy):
		return n + " はほかの yugao が使っています。しばらくしてからもう一度"
	case migrating && errors.Is(err, store.ErrVersionChanged):
		return n + " の版が変わりました。何も変えていません"
	case migrating && errors.Is(err, store.ErrBackup):
		return n + " を移せませんでした: 写しを作れません (" + strings.TrimPrefix(why(err), store.ErrBackup.Error()+": ") + ")。何も変えていません"
	case migrating:
		return n + " を移せませんでした: " + why(err) + "。何も変えていません"
	case errors.Is(err, store.ErrNoData):
		return n + " を開けませんでした: データがありません (作りません)"
	case errors.As(err, &ve) && ve.Older():
		return n + " を開けませんでした: 版が違います (古い yugao のデータ)。enter で移して開けます"
	case errors.As(err, &ve):
		return n + " を開けませんでした: 版が違います (新しい yugao のデータ)。新しい yugao で開いてください"
	}
	return n + " を開けませんでした: " + why(err)
}
