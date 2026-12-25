package wire

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// `yugao repos migrate --all` (#377, openspec/changes/store-auto-migrate design.md 6 章):
// the stores of the registered repositories read as the cross-repo view reads them, and
// those of an older yugao migrated as its migration on opening migrates them
// (migrateStore). No git runs, and nothing is written to a store but its migration.

// Stores reads every registered repository's store, in the registration's order: which
// are of an older yugao (Result readmodel.StoreOlder, From the version read), and how
// the others are (current, or not to be migrated and why). The stores are only read
// (registryPeeker, as `yugao repos list`); nothing is migrated.
func (r *ReposServices) Stores(ctx context.Context) (readmodel.StoreMigrations, error) {
	out := readmodel.StoreMigrations{SchemaVersion: readmodel.StoreMigrationsVersion, Version: store.Version(),
		Repos: []readmodel.StoreMigration{}}
	es, err := r.book.Load()
	switch {
	case err != nil:
		return out, err
	case es.Refused != "":
		return out, errors.New(termsafe.String(es.Refused))
	}
	peek := registryPeeker{book: r.book, clock: r.clock}
	for _, e := range es.Repos {
		row := readmodel.StoreMigration{Key: e.Key(), Scope: entryScope(r.book, e), Name: termsafe.Visible(entryName(e)),
			Result: readmodel.StoreNotMigrated}
		if !e.Duplicate && missingEntry(e) {
			row.Reason, row.Detail = MigrateMissing, say(tMissingLocal)
			out.Repos = append(out.Repos, row)
			continue
		}
		c, err := peek.Peek(ctx, e.Key())
		switch {
		case errors.Is(err, store.ErrBusy):
			row.Reason, row.Detail, row.Old = MigrateBusy, c.Reason, true
		case err != nil:
			row.Reason, row.Detail, row.Old = MigrateRefused, c.Reason, true
		case c.Status == readmodel.CrossOK:
			row.Result = readmodel.StoreCurrent
		case c.Status == readmodel.CrossOlder && c.Bare:
			row.From, row.Reason, row.Detail, row.Old = c.Version, MigrateBare, say(tMigrateBare), true
		case c.Status == readmodel.CrossOlder:
			row.Result, row.From, row.Old = readmodel.StoreOlder, c.Version, true
		case c.Status == readmodel.CrossNewer:
			row.From, row.Reason, row.Detail = c.Version, MigrateNewer, say(tMigrateNewer)
		case c.Status == readmodel.CrossNoData:
			row.Reason, row.Detail = MigrateNoStore, c.Reason
		case c.Status == readmodel.CrossMissing:
			row.Reason, row.Detail = MigrateMissing, c.Reason
		case e.Duplicate:
			row.Reason, row.Detail = MigrateDuplicate, c.Reason
		default:
			// Its version could not be read: it may be of an older yugao.
			row.Reason, row.Detail, row.Old = MigrateRefused, c.Reason, true
		}
		out.Repos = append(out.Repos, row)
	}
	return out, nil
}

// missingEntry reports whether e's repository is not on this computer: registered without
// a folder, or with one that is not there (as migrateStore tells it: no store of an older
// yugao is left behind by it).
func missingEntry(e workspace.Entry) bool {
	if e.Path == "" {
		return true
	}
	_, err := workspace.FindRepo(e.Path)
	return errors.Is(err, workspace.ErrMissing)
}

// MigrateStore migrates the store of row (one Stores gave as readmodel.StoreOlder) from
// the version it was read at, and gives the row as it ended: migrateStore, the migration
// of the cross-repo view on opening (no git; a bare repository's store and one with a
// copy of that version already are left).
func (r *ReposServices) MigrateStore(ctx context.Context, row readmodel.StoreMigration) readmodel.StoreMigration {
	m := migrateStore(ctx, r.book, row.Key, row.From)
	row.Result, row.Reason, row.Backup = m.Result, m.Reason, termsafe.Visible(m.Backup)
	row.Detail = termsafe.TextOf(m.Detail(i18n.Default()))
	// Left as a store of an older yugao, or as one that could not be told, unless there is
	// none by now (no store, not here) or it is a newer yugao's.
	row.Old = m.Result == StoreNotMigrated && m.Reason != MigrateNoStore && m.Reason != MigrateMissing && m.Reason != MigrateNewer
	if m.Result == StoreCurrent {
		row.From = 0
	}
	return row
}
