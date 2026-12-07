package wire

import (
	"context"
	"errors"
	"os"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The approval, only read (openspec/changes/archive/2026-12-07-approval-show design.md 2・6 章): the store is
// opened as the status opens it (store.OpenReadOnly), on every reading, never made,
// migrated or mended; git only reads. No GitHub client, no ghsync, no approval key. The
// archtest checks this file imports none of them.

// ErrApprovalOutside is approval show run outside a repository.
var ErrApprovalOutside = errors.New("リポジトリの中で動かしてください")

// OpenApproval is the approval reader of the repository dir is in (Locate, as the TUI
// decides): a folder that is not a repository is refused.
func OpenApproval(ctx context.Context, dir string) (*app.ApprovalShow, error) {
	place, err := Locate(ctx, dir)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		return nil, ErrApprovalOutside
	}
	loc, err := gitrepo.Locate(ctx, place.Folder)
	if err != nil {
		return nil, err
	}
	if loc.Outside {
		return nil, ErrApprovalOutside
	}
	// As Open (#54): the store of another repository a rewritten .git names is not read.
	if err := checkOwnTree(ctx, place.Folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	repo, err := gitrepo.Open(ctx, place.Folder)
	if err != nil {
		return nil, err
	}
	if repo.CommonDir() != loc.Common {
		return nil, ErrOtherCommonDir
	}
	return RepoApproval(repo), nil
}

// RepoApproval is the approval reader of repo: the MCP server's get_approval, and the
// CLI's through OpenApproval. The settings are read again on every reading.
func RepoApproval(repo *gitrepo.Repo) *app.ApprovalShow {
	home, _ := os.UserHomeDir()
	return app.NewApprovalShow(readOnly{common: repo.CommonDir()}, repo, app.SystemClock{}, home, approvalSettings)
}

// approvalSettings are [review] reviewers and send; settings that cannot be read are the
// defaults (the agents' entry points only show them).
func approvalSettings() ([]string, string) {
	cfg, err := config.Load()
	if err != nil {
		return nil, ""
	}
	return cfg.Review.Reviewers, cfg.Review.Send
}

// readOnly opens the store of the common directory only to read (app.ApprovalStore).
type readOnly struct{ common string }

func (r readOnly) OpenRead(ctx context.Context) (app.ReadStore, func(), error) {
	ro, err := store.OpenReadOnly(ctx, r.common)
	if err != nil {
		if se := storeState(err); se != nil {
			return nil, nil, se
		}
		return nil, nil, &app.StoreStateError{Status: readmodel.ApprovalUnreadable, Reason: "読めません: " + reason(err)}
	}
	return readOnlyView{ro}, func() { ro.Close() }, nil
}

// readOnlyView is the store opened only to read as an app.ReadStore: the transaction it
// hands has the reading functions only.
type readOnlyView struct{ ro *store.ReadOnly }

func (v readOnlyView) View(ctx context.Context, fn func(app.ReadTx) error) error {
	err := v.ro.View(ctx, func(t *store.ReadTx) error { return fn(t) })
	if se := storeState(err); se != nil {
		return se
	}
	return err
}

// storeState is the status of a store not read as it is (nil for another error).
func storeState(err error) *app.StoreStateError {
	var ve *store.VersionError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNoData):
		return &app.StoreStateError{Status: readmodel.ApprovalNoData, Reason: "データなし"}
	case errors.As(err, &ve) && ve.Older():
		return &app.StoreStateError{Status: readmodel.ApprovalOlder, Reason: "版が違います (古い yugao のデータ)。yugao で開くと移せます"}
	case errors.As(err, &ve):
		return &app.StoreStateError{Status: readmodel.ApprovalNewer, Reason: "版が違います (新しい yugao のデータ)"}
	case errors.Is(err, store.ErrTooBigValue):
		return &app.StoreStateError{Status: readmodel.ApprovalUnreadable, Reason: "store の値が大きすぎます"}
	case errors.Is(err, store.ErrBusy), errors.Is(err, store.ErrTimeout), errors.Is(err, store.ErrShape):
		return &app.StoreStateError{Status: readmodel.ApprovalUnreadable, Reason: "読めません: " + reason(err)}
	}
	return nil
}

var (
	_ app.ApprovalStore = readOnly{}
	_ app.ReadStore     = readOnlyView{}
)
