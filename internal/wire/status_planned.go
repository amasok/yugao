package wire

import (
	"context"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/workspace"
)

// The status's planned branches (openspec/changes/cross-planned design.md 5 章): the
// worktrees under the place set in folders.toml (the host's settings), of the registered
// repositories only, each found with Lstat and small files (workspace, no git), and the
// registered repository's store opened only to read from its .git (never from a
// worktree). No GitHub client, no approval key, nothing written.

// WithStatusPlanned makes OpenStatus give its status the reader of the planned branches
// (app.Status.ReadWith with Planned).
func WithStatusPlanned() Option {
	return func(o *options) { o.planned = true }
}

// folderPlanned is the reader of the planned branches of the folder f's registered
// repositories.
func folderPlanned(f *workspace.Folder) app.StatusPlannedReader {
	reads := &app.PlannedReads{}
	return app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		return reads.Read(ctx, folders{f}, peeker{f})
	})
}

// repoPlanned is the reader of the planned branches of the repository whose common
// directory is common, run in the work tree top (the repository's own or a linked
// worktree of it): those of its registration's folder, matched as the owner/name is
// (registeredRepo), read again at every reading. None when it is not registered. A
// reading given up on (out of time) that still runs is not joined by another (the MCP
// server reads at every get_status).
func repoPlanned(common, top string) app.StatusPlannedReader {
	reads := &app.PlannedReads{}
	return app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		f, repo, ok := registeredRepo{common: common, top: top}.registration(ctx)
		if !ok {
			return readmodel.PlannedNotRead(app.ErrNoPlannedPlace.Error())
		}
		return reads.Of(ctx, folders{f}, peeker{f}, repo.Name)
	})
}
