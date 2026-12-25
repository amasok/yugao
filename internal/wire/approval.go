package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/workspace"
)

// The approval, only read (openspec/changes/archive/2026-12-07-approval-show design.md 2・6 章): the store is
// opened as the status opens it (store.OpenReadOnly), on every reading, never made,
// migrated or mended; git only reads. No GitHub client, no ghsync, no approval key. The
// archtest checks this file imports none of them.

// ErrApprovalOutside is approval show run outside a repository.
var ErrApprovalOutside = i18n.Errorf(tApprovalOutside)

// OpenApproval is the approval reader of the repository dir is in (Locate, as the TUI
// decides): a folder that is not a repository is refused.
func OpenApproval(ctx context.Context, dir string, opts ...Option) (*app.ApprovalShow, error) {
	o := newOptions(opts)
	place, err := Locate(ctx, dir, opts...)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		return nil, ErrApprovalOutside
	}
	loc, err := gitrepo.Locate(ctx, o.env, place.Folder)
	if err != nil {
		return nil, err
	}
	if loc.Outside {
		return nil, ErrApprovalOutside
	}
	if loc.Bare {
		return nil, gitrepo.ErrBare
	}
	// As Open (#54): the store of another repository a rewritten .git names is not read.
	if err := checkOwnTree(ctx, o.env, place.Folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	repo, err := gitrepo.Open(ctx, o.env, place.Folder)
	if err != nil {
		return nil, err
	}
	if repo.CommonDir().String() != loc.Common.String() {
		return nil, ErrOtherCommonDir
	}
	registry, err := o.registry()
	if err != nil {
		return nil, err
	}
	reg := registeredRepo{common: repo.CommonDir(), top: loc.Top, reg: registry, env: o.env}
	return RepoApproval(repo, o.env, o.home, reg, o.noArtifacts), nil
}

// RepoApproval is the approval reader of repo: the MCP server's get_approval, and the
// CLI's through OpenApproval. The settings (their file found from e) are read again on
// every reading. home is the user's home folder ("": none). reg is the registration the
// record's URLs take their owner/name from (openspec/changes/archive/2026-12-18-hub-feed design.md 1.2): the
// same as get_status's. [review] approve_proposal is read as the TUI's screen reads it, but
// why it is not used is not handed on: an agent is not told (openspec/changes/archive/2026-12-23-approve-proposal
// design.md 5 章). noArtifacts leaves the artifacts to put out ([github] artifacts = false).
func RepoApproval(repo *gitrepo.Repo, e env.Env, home string, reg registeredRepo, noArtifacts bool) *app.ApprovalShow {
	approve := approveProposal(reg, home)
	a := app.NewApprovalShow(readOnly{common: repo.CommonDir()}, repo, app.SystemClock{}, home, approvalSettings(e)).
		WithRegisteredRepo(reg).WithApproveProposal(func() bool {
		on, _ := approve()
		return on
	})
	if noArtifacts {
		a.WithoutArtifacts()
	}
	return a
}

// approvalSettings reads [review] reviewers and send from the settings of e; settings
// that cannot be read are the defaults (the agents' entry points only show them).
func approvalSettings(e env.Env) func() ([]string, string) {
	return func() ([]string, string) {
		cfg, err := config.Load(e)
		if err != nil {
			return nil, ""
		}
		return cfg.Review.Reviewers, cfg.Review.Send
	}
}

// readOnly opens the store of the common directory only to read (app.ApprovalStore).
type readOnly struct{ common repopath.Common }

func (r readOnly) OpenRead(ctx context.Context) (app.ReadStore, func(), error) {
	ro, err := store.OpenReadOnly(ctx, r.common)
	if err != nil {
		if se := storeState(err); se != nil {
			return nil, nil, se
		}
		return nil, nil, &app.StoreStateError{Status: readmodel.ApprovalUnreadable, Reason: unreadable(err)}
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
		return &app.StoreStateError{Status: readmodel.ApprovalNoData, Reason: say(tNoData)}
	case errors.As(err, &ve) && ve.Older():
		return &app.StoreStateError{Status: readmodel.ApprovalOlder, Reason: say(tOlderOpenYugao)}
	case errors.As(err, &ve):
		return &app.StoreStateError{Status: readmodel.ApprovalNewer, Reason: say(tNewer)}
	case errors.Is(err, store.ErrTooBigValue):
		return &app.StoreStateError{Status: readmodel.ApprovalUnreadable, Reason: say(tStoreTooBig)}
	case errors.Is(err, store.ErrBusy), errors.Is(err, store.ErrTimeout), errors.Is(err, store.ErrShape):
		return &app.StoreStateError{Status: readmodel.ApprovalUnreadable, Reason: unreadable(err)}
	}
	return nil
}

var (
	_ app.ApprovalStore = readOnly{}
	_ app.ReadStore     = readOnlyView{}
)

// openRepoApprovalList is the list of approvals of the repository folder is in (the
// part of approval_list.go's OpenApprovalList that runs git: as OpenStatus, Locate's and
// checkOwnTree's only).
func openRepoApprovalList(ctx context.Context, o options, folder string) (*app.ApprovalList, error) {
	loc, err := gitrepo.Locate(ctx, o.env, folder)
	if err != nil {
		return nil, err
	}
	if loc.Bare {
		return nil, gitrepo.ErrBare
	}
	if err := checkOwnTree(ctx, o.env, folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	registry, err := o.registry()
	if err != nil {
		return nil, err
	}
	return RepoApprovalList(loc.Common, repoScope(registeredRepo{common: loc.Common, top: loc.Top, reg: registry, env: o.env}), o.noArtifacts), nil
}

// openRepoEvents is the events of the repository folder is in (the part of events.go's
// OpenEvents that runs git: as openRepoApprovalList).
func openRepoEvents(ctx context.Context, o options, folder string) (*app.Events, error) {
	loc, err := gitrepo.Locate(ctx, o.env, folder)
	if err != nil {
		return nil, err
	}
	if loc.Bare {
		return nil, gitrepo.ErrBare
	}
	if err := checkOwnTree(ctx, o.env, folder, loc.Top, loc.Common); err != nil {
		return nil, err
	}
	registry, err := o.registry()
	if err != nil {
		return nil, err
	}
	return RepoEvents(loc.Common, repoScope(registeredRepo{common: loc.Common, top: loc.Top, reg: registry, env: o.env})), nil
}

// webScope is the owner/name a group's items are opened at in the cross-repo web (#213,
// design-store.md 3.3 web_path): scope's, as the list's web_path, "" for a bare form.
func webScope(scope func(context.Context) repoScoped) func(context.Context) string {
	return func(ctx context.Context) string {
		sc := scope(ctx)
		if sc.bare {
			return ""
		}
		return sc.scope
	}
}

// repoScope is the scope of the repository r is (approval-list design.md 2.1): the
// owner/name of the one registered entry r matches (registeredRepo's matching), unless
// another entry has the same owner/name. It is read again at every list.
func repoScope(r registeredRepo) func(context.Context) repoScoped {
	return func(ctx context.Context) repoScoped {
		es, entry, ok := r.registration(ctx)
		if !ok || entry.GitHub == "" || !workspace.ValidRepoGitHub(entry.GitHub) {
			return repoScoped{note: say(tListUnregistered)}
		}
		if es.Scopes().IsDuplicated(entry.GitHub) {
			return repoScoped{note: say(tListDuplicate), dup: true}
		}
		out := repoScoped{scope: entry.GitHub}
		if f, err := workspace.FindRepo(entry.Path); err == nil {
			out.bare = f.Form.Bare()
		}
		return out
	}
}
