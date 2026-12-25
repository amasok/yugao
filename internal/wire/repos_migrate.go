package wire

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// `yugao repos migrate --all` (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 6 章):
// the stores of the registered repositories read as the cross-repo view reads them, and
// those of an older yugao migrated as its migration on opening migrates them
// (migrateStore). No git runs, and nothing is written to a store but its migration.

// Stores reads every registered repository's store, in the registration's order: which
// are of an older yugao (Result readmodel.StoreOlder, From the version read), and how
// the others are (current, or not to be migrated and why). The stores are only read
// (registryPeeker, as `yugao repos list`); nothing is migrated. No path of this computer
// is in what it gives to print (shownDetail).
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
	// The entries that could not be read may have stores of an older yugao.
	out.Skipped = es.Skipped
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
			row.Reason, row.Detail, row.Old = MigrateBusy, shownDetail(string(c.Reason), e), true
		case err != nil:
			row.Reason, row.Detail, row.Old = MigrateRefused, shownDetail(string(c.Reason), e), true
		case c.Status == readmodel.CrossOK:
			row.Result = readmodel.StoreCurrent
		case c.Status == readmodel.CrossOlder && c.Bare:
			row.From, row.Reason, row.Detail, row.Old = c.Version, MigrateBare, say(tMigrateBare), true
		case c.Status == readmodel.CrossOlder:
			row.Result, row.From, row.Old = readmodel.StoreOlder, c.Version, true
		case c.Status == readmodel.CrossNewer:
			row.From, row.Reason, row.Detail = c.Version, MigrateNewer, say(tMigrateNewer)
		case c.Status == readmodel.CrossNoData:
			row.Reason, row.Detail = MigrateNoStore, shownDetail(string(c.Reason), e)
		case e.Duplicate:
			// Not read: its store may be of an older yugao.
			row.Reason, row.Detail, row.Old = MigrateDuplicate, say(tDuplicateRepo), true
		case c.Status == readmodel.CrossMissing:
			row.Reason, row.Detail = MigrateMissing, say(tMissingLocal)
		default:
			// Its version could not be read: it may be of an older yugao.
			row.Reason, row.Detail, row.Old = MigrateRefused, shownDetail(string(c.Reason), e), true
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

// absPath finds what looks like an absolute path in a reason: a / that begins a word.
var absPath = regexp.MustCompile(`(^|[\s:"'(=\[<])/[^\s/]`)

// shownDetail is the reason detail of e's row without a path of this computer: e's
// registered path, where its links lead and the folders found there are replaced with
// its name, and a reason that still holds a path (another one, or one cut short) is not
// shown at all. `yugao repos migrate` prints it where an agent's shell may read it.
func shownDetail(detail string, e workspace.Entry) termsafe.Text {
	name := termsafe.Visible(entryName(e))
	var paths []string
	if e.Path != "" {
		paths = append(paths, e.Path)
		if real, err := filepath.EvalSymlinks(e.Path); err == nil {
			paths = append(paths, real)
		}
		if f, err := workspace.FindRepo(e.Path); err == nil {
			paths = append(paths, f.Dir, f.Common.String())
		}
	}
	// The longest first: one may be inside another.
	slices.SortFunc(paths, func(a, b string) int { return len(b) - len(a) })
	for _, p := range paths {
		if p != "" && p != string(filepath.Separator) {
			detail = strings.ReplaceAll(detail, termsafe.Visible(p), name)
		}
	}
	if absPath.MatchString(detail) {
		return say(tMigratePathHidden)
	}
	return termsafe.TextOf(detail)
}

// MigrateStore migrates the store of row (one Stores gave as readmodel.StoreOlder) from
// the version it was read at, and gives the row as it ended: migrateStore, the migration
// of the cross-repo view on opening (no git; a bare repository's store and one with a
// copy of that version already are left).
func (r *ReposServices) MigrateStore(ctx context.Context, row readmodel.StoreMigration) readmodel.StoreMigration {
	m := migrateStore(ctx, r.book, row.Key, row.From)
	row.Result, row.Reason, row.Backup = m.Result, m.Reason, termsafe.Visible(m.Backup)
	e, _ := r.book.Lookup(row.Key)
	row.Detail = ""
	if d := m.Detail(i18n.Default()); d != "" {
		row.Detail = shownDetail(d, e)
	}
	// Left as a store of an older yugao, or as one that could not be told, unless there is
	// none by now (no store, not here) or it is a newer yugao's.
	row.Old = m.Result == StoreNotMigrated && m.Reason != MigrateNoStore && m.Reason != MigrateMissing && m.Reason != MigrateNewer
	if m.Result == StoreCurrent {
		row.From = 0
	}
	return row
}
