package wire

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The stores of an older yugao migrated without the user asked for each (#377,
// openspec/changes/archive/2026-12-25-store-auto-migrate design.md 2・3・5 章): whether the setting [store]
// migrate = "auto" may be used, and the migration of one registered repository's store.
// `yugao tui` and `yugao repos migrate` use both; nothing else reads the setting.

// StoreAutoMigrate reports whether cfg's [store] migrate = "auto" is used by a yugao
// started in dir, and why it is not (refused: a whole line to show, "" when it is used or
// just not set). It is used only when internal/config took it (a config.toml that is the
// user's, no one else can write, and whose links can be followed), release is set (the
// build is a release's: a build under development would move every registered store to a
// version no release has), and the way to config.toml passes no registered repository,
// none of their worktrees, nor the repository dir is in (settingsOutside): a sandbox
// working in one of them cannot have turned it on. git runs in dir only, as it did to
// decide the screen.
func StoreAutoMigrate(ctx context.Context, dir string, cfg settings.Config, release bool, opts ...Option) (auto bool, refused string) {
	l := i18n.Default()
	no := func(why string) (bool, string) { return false, tStoreMigrateUnused.F(l, why) }
	switch {
	case cfg.StoreMigrateRefused != "":
		return no(termsafe.Visible(cfg.StoreMigrateRefused))
	case !cfg.Store.Auto():
		return false, ""
	case !release:
		return no(tStoreMigrateDev.In(l))
	}
	o := newOptions(opts)
	reg, err := o.registry()
	if err != nil {
		return no(tApproveNoRegistry.In(l))
	}
	here, err := placesOf(ctx, o, dir)
	if err != nil {
		return no(tApproveNoPlaces.In(l))
	}
	switch bad := settingsOutside(cfg.ReadChain, reg, here, o.home); {
	case bad == nil:
		return true, ""
	case bad.entry != "":
		return false, tStoreMigrateUnusedFor.F(l, bad.why.In(l), bad.entry)
	default:
		return no(bad.why.In(l))
	}
}

// placesOf gives the places a sandbox working in the repository dir is in may write
// (hereDirs; of a bare repository outside its worktrees, the repository itself and the
// worktrees it records), or nil when dir is in no repository. The error is git's: where
// dir is cannot be told.
func placesOf(ctx context.Context, o options, dir string) (func() ([]string, bool), error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	loc, err := gitrepo.Locate(ctx, o.env, real)
	switch {
	case err != nil:
		return nil, err
	case loc.Outside:
		return nil, nil
	case loc.Bare:
		common := loc.Common.String()
		return func() ([]string, bool) {
			linked, ok := recordedWorktrees(common)
			dirs := append([]string{common}, linked...)
			// The folder around P/.git or P/.bare is the repository's too.
			if p, err := bareFolder(loc.Common); err == nil && p != common {
				dirs = append(dirs, p)
			}
			return dirs, ok
		}, nil
	}
	return func() ([]string, bool) { return hereDirs(registeredRepo{common: loc.Common, top: loc.Top}) }, nil
}

// How MigrateStore ended (StoreMigration.Result).
const (
	StoreMigrated    = readmodel.StoreMigrated    // migrated to this build's version
	StoreCurrent     = readmodel.StoreCurrent     // of this build's version already (another yugao migrated it)
	StoreNotMigrated = readmodel.StoreNotMigrated // left as it was: Reason says why
)

// Why a store was not migrated (StoreMigration.Reason): words that do not change.
const (
	MigrateBusy           = "busy"             // another yugao holds its lock
	MigrateBackupFailed   = "backup_failed"    // the copy could not be made
	MigrateBackupExists   = "backup_exists"    // a copy of this version is there already
	MigrateBare           = "bare"             // a bare repository: a worktree is chosen first
	MigrateNewer          = "newer"            // a store of a newer yugao
	MigrateNoStore        = "no_store"         // no store
	MigrateMissing        = "missing"          // not registered, or not on this computer
	MigrateDuplicate      = "duplicate"        // registered twice
	MigrateVersionChanged = "version_changed"  // not of the version it was read at
	MigrateFailed         = "migration_failed" // a migration failed (nothing was migrated)
	MigrateRefused        = "refused"          // its place or its shape was refused, or anything else
)

// StoreMigration is how the migration of one registered repository's store went.
type StoreMigration struct {
	Result string // StoreMigrated, StoreCurrent or StoreNotMigrated
	// From is the version it was migrated from, or was to be.
	From int
	// Backup is the name, in the repository's backups/, of the copy taken (a name yugao
	// gave): of a store migrated, or of one whose migration failed after it.
	Backup string
	Reason string // why it was not migrated ("" when it was, or is current)

	err       error
	name, dir string
}

// MigrateStore migrates the store of the registered repository key from version from
// (the one it was read at) to this build's, and closes it: the repository looked for
// again by its registered path (workspace.FindRepo: Lstat and small reads), then the
// store of the common directory found there migrated as the way in does after the user's
// y (store.OpenMigrateFrom: its place, its shape and its version under the lock checked,
// the copy taken first, one transaction). It runs no git (design.md 3.2): nothing of the
// repository is used but its store. A bare repository's store is left (a worktree is
// chosen first), and so is one with a copy of version from in backups/ already (3.1: a
// migration that failed before, or a store put back from a copy). A store that is of
// this build's version by then (another yugao migrated it) is StoreCurrent, whatever
// stopped the migration.
func (c *CrossServices) MigrateStore(ctx context.Context, key string, from int) StoreMigration {
	return migrateStore(ctx, c.book, key, from)
}

// migrateStore is MigrateStore (and `yugao repos migrate`'s) on the registration book.
func migrateStore(ctx context.Context, book workspace.Book, key string, from int) StoreMigration {
	m := StoreMigration{Result: StoreNotMigrated, From: from, name: key}
	not := func(reason string, err error) StoreMigration {
		m.Reason, m.err = reason, err
		return m
	}
	if book == nil {
		return not(MigrateMissing, errMissing)
	}
	e, ok := book.Lookup(key)
	if !ok {
		if filepath.IsAbs(key) {
			m.name = filepath.Base(key)
		}
		return not(MigrateMissing, errMissing)
	}
	m.name, m.dir = entryName(e), e.Path
	switch {
	case e.Duplicate:
		return not(MigrateDuplicate, i18n.Errorf(tDuplicateRepo))
	case e.Path == "":
		return not(MigrateMissing, i18n.Errorf(tMissingLocal))
	}
	f, err := workspace.FindRepo(e.Path)
	switch {
	case errors.Is(err, workspace.ErrMissing):
		return not(MigrateMissing, i18n.Errorf(tMissingLocal))
	case err != nil:
		return not(MigrateRefused, err)
	case f.Form.Bare():
		return not(MigrateBare, i18n.Errorf(tMigrateBare))
	}
	// Whatever stops it below, a store another yugao migrated meanwhile is not a failure.
	stopped := func(reason string, err error) StoreMigration {
		switch v, verr := storeVersion(ctx, f.Common); {
		case verr != nil:
		case v == store.Version():
			m.Result, m.Reason, m.err = StoreCurrent, "", nil
			return m
		case v > store.Version():
			return not(MigrateNewer, i18n.Errorf(tMigrateNewer))
		}
		return not(reason, err)
	}
	switch has, err := store.HasBackup(f.Common, from); {
	case errors.Is(err, store.ErrNoData):
		return not(MigrateNoStore, err)
	case err != nil:
		return not(MigrateRefused, err)
	case has:
		return stopped(MigrateBackupExists, i18n.Errorf(tMigrateBackupExists, from))
	}
	backup, err := store.MigrateFrom(ctx, f.Common, from)
	var me *store.MigrateError
	switch {
	case err == nil:
		m.Result, m.Backup = StoreMigrated, backup
		return m
	case errors.As(err, &me):
		m.Backup = me.Backup
		return stopped(MigrateFailed, err)
	case errors.Is(err, store.ErrBusy):
		return stopped(MigrateBusy, err)
	case errors.Is(err, store.ErrVersionChanged):
		return stopped(MigrateVersionChanged, err)
	case errors.Is(err, store.ErrBackup):
		return stopped(MigrateBackupFailed, err)
	case errors.Is(err, store.ErrNoData):
		return not(MigrateNoStore, err)
	}
	return stopped(MigrateRefused, err)
}

// storeVersion is the version of the store of the common directory common, opened only
// to read.
func storeVersion(ctx context.Context, common repopath.Common) (int, error) {
	r, err := store.OpenReadOnly(ctx, common)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	return r.Version(ctx)
}

// Detail is why the store was not migrated, in words of l to show ("" when it was, or is
// current): the words the way in says when its migration fails, without the repository's
// name. Any path of the repository is replaced with its name, and the copy's name is one
// yugao gave.
func (m StoreMigration) Detail(l i18n.Lang) string {
	if m.err == nil {
		return ""
	}
	n := termsafe.Visible(m.name)
	why := func(e error) string {
		s := reasonIn(l, e)
		if m.dir != "" {
			s = strings.ReplaceAll(s, termsafe.Visible(m.dir), n)
		}
		return s
	}
	var me *store.MigrateError
	switch {
	case errors.As(m.err, &me) && me.Backup != "":
		return tMigrateStepBackup.F(l, me.Step, why(me.Err), me.Reached, termsafe.Visible(me.Backup))
	case errors.As(m.err, &me):
		return tMigrateStep.F(l, me.Step, why(me.Err), me.Reached)
	case errors.Is(m.err, store.ErrBackup):
		// ErrBackup's own words are the same in every language: only what follows is shown.
		return tMigrateNoBackup.F(l, strings.TrimPrefix(why(m.err), store.ErrBackup.Error()+": "))
	}
	return why(m.err)
}
