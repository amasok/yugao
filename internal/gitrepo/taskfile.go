package gitrepo

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

// TaskFile reads asagao's .asana.json at the top of the work tree branch is checked out in
// (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 2・3 章), as a file a sandboxed agent can
// write: the work tree found and checked as the fast-forward finds it (BranchWorktree);
// the file not a link, a plain file of the user's, at most outbox.MaxTaskFile, opened
// without following a link or waiting on a FIFO and checked to be the file looked at. No
// other folder is looked in. outbox.ErrNoTaskFile: the branch is checked out nowhere, or
// its work tree has no .asana.json.
func (r *Repo) TaskFile(ctx context.Context, branch string) (outbox.TaskFile, error) {
	wt, err := r.BranchWorktree(ctx, branch)
	if err != nil {
		return outbox.TaskFile{}, &outbox.TaskFileError{Why: outbox.TaskNoWorktree.In(i18n.Default())}
	}
	if !wt.CheckedOut || wt.Path == "" {
		return outbox.TaskFile{}, outbox.ErrNoTaskFile
	}
	p := filepath.Join(wt.Path, outbox.TaskFileName)
	data, err := readTaskFile(p)
	if err != nil {
		return outbox.TaskFile{}, err
	}
	return outbox.TaskFile{Data: data, Where: r.shown(p)}, nil
}

// unreadable is a .asana.json that is there and is not read, saying why.
func unreadable(why i18n.Text) error {
	l := i18n.Default()
	return &outbox.TaskFileError{Why: outbox.TaskUnreadable.F(l, why.In(l))}
}

// readTaskFile reads p (design.md 3 章 の 1〜3).
func readTaskFile(p string) ([]byte, error) {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, outbox.ErrNoTaskFile
	}
	if err != nil {
		return nil, unreadable(tTaskUnreadable)
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return nil, unreadable(tTaskSymlink)
	case !fi.Mode().IsRegular():
		return nil, unreadable(tTaskNotRegular)
	case !ownedByMe(fi):
		return nil, unreadable(tTaskNotMine)
	case fi.Size() > outbox.MaxTaskFile:
		return nil, unreadable(tTaskTooLarge)
	}
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK|noFollow, 0)
	if err != nil {
		return nil, unreadable(tTaskChanged)
	}
	defer f.Close()
	if now, err := f.Stat(); err != nil || !now.Mode().IsRegular() || !os.SameFile(fi, now) {
		return nil, unreadable(tTaskChanged)
	}
	b, err := io.ReadAll(io.LimitReader(f, outbox.MaxTaskFile+1))
	if err != nil {
		return nil, unreadable(tTaskUnreadable)
	}
	if len(b) > outbox.MaxTaskFile {
		return nil, unreadable(tTaskTooLarge)
	}
	return b, nil
}

// shown is where p is, to show: relative to the main work tree (the common directory's
// folder) when it is in it, else its last folder and name.
func (r *Repo) shown(p string) string {
	if rel, err := filepath.Rel(filepath.Dir(r.common), p); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p)))
}
