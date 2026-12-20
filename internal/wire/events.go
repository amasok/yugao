package wire

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The events, only read (#197, openspec/changes/archive/2026-12-17-external-tools design.md 3 章): the range
// and the opening are approval list's (approval_list.go). The stores are opened only to
// read (store.OpenReadOnly), never made, migrated or mended; no git runs here (the
// repository's own part, Locate's, is approval.go's); no GitHub, no approval key. A store
// is keyed by its registration's owner/name only, never by its store's nor its
// .git/config's, and no path goes out: the reasons are words of a fixed set (listReason).
// The archtest checks this file imports neither github, ghsync, approvalkey nor gitrepo.

// OpenEvents is the events of where dir is, decided as status decides it (Locate): the
// registered repositories outside one, the one repository inside.
func OpenEvents(ctx context.Context, dir string, opts ...Option) (*app.Events, error) {
	o := newOptions(opts)
	place, err := Locate(ctx, dir, opts...)
	if err != nil {
		return nil, err
	}
	if place.Cross {
		registry, err := o.registry()
		if err != nil {
			return nil, err
		}
		return app.NewEvents(registryEvents{book: workspace.NewBook(registry, nil), whole: true}, app.SystemClock{}), nil
	}
	return openRepoEvents(ctx, o, place.Folder)
}

// RepoEvents is the events of the one repository whose common directory is common, its
// scope from scope (inside a repository, and the MCP server's own).
func RepoEvents(common repopath.Common, scope func(context.Context) repoScoped) *app.Events {
	return app.NewEvents(repoEvents{common: common, scope: scope}, app.SystemClock{})
}

// repoEvents is the one repository as the events' range.
type repoEvents struct {
	common repopath.Common
	scope  func(context.Context) repoScoped
}

func (r repoEvents) Load(ctx context.Context) (app.EventStoreSet, error) {
	sc := r.scope(ctx)
	if sc.scope == "" {
		t := tEventsUnregistered
		if sc.dup {
			t = tEventsDuplicateHere
		}
		return app.EventStoreSet{Notes: []termsafe.Text{say(t)}}, nil
	}
	return app.EventStoreSet{Entries: []app.EventEntry{eventEntry(sc.scope, r.common)}}, nil
}

// registryEvents is the registration (workspace.Book) as the events' range. whole: it is
// the whole registration, so that a position of a repository no longer registered is
// dropped (the MCP server's repositories allowed are not: their others are carried).
type registryEvents struct {
	book  workspace.Book
	whole bool
}

func (a registryEvents) Load(context.Context) (app.EventStoreSet, error) {
	es, err := a.book.Load()
	if err != nil {
		return app.EventStoreSet{}, err
	}
	if es.Refused != "" {
		return app.EventStoreSet{Notes: []termsafe.Text{termsafe.TextOf(es.Refused)}}, nil
	}
	sc := es.Scopes()
	out := app.EventStoreSet{Whole: a.whole}
	for _, d := range sc.Duplicated {
		out.Kept = append(out.Kept, d)
		out.Notes = append(out.Notes, termsafe.TextOf(tEventsDuplicate.F(i18n.Default(), termsafe.Visible(d))))
	}
	if sc.Unscoped > 0 {
		out.Notes = append(out.Notes, termsafe.TextOf(tEventsUnscoped.N(i18n.Default(), sc.Unscoped, sc.Unscoped)))
	}
	for _, k := range slices.Sorted(maps.Keys(sc.ByKey)) {
		e := sc.ByKey[k]
		le := listEntry(e)
		if le.Status != "" {
			st := &app.StoreStateError{Status: le.Status, Reason: le.Reason}
			out.Entries = append(out.Entries, app.EventEntry{Scope: e.GitHub,
				Open: func(context.Context) (app.EventSource, error) { return nil, st }})
			continue
		}
		ls, _ := le.Store.(listStore)
		out.Entries = append(out.Entries, eventEntry(e.GitHub, ls.common))
	}
	return out, nil
}

// eventEntry is the store of common, registered as scope.
func eventEntry(scope string, common repopath.Common) app.EventEntry {
	return app.EventEntry{Scope: scope, Open: func(ctx context.Context) (app.EventSource, error) {
		ro, err := store.OpenReadOnly(ctx, common)
		if err != nil {
			return nil, listReason(ctx, err)
		}
		return eventStore{ro: ro, scope: scope}, nil
	}}
}

// eventStore is one store opened only to read, for the events.
type eventStore struct {
	ro    *store.ReadOnly
	scope string // the registration's owner/name the store must send to
}

func (s eventStore) ReadEvents(ctx context.Context, limit int, from func(app.EventMeta) int64) (app.EventBatch, error) {
	var out app.EventBatch
	err := s.ro.View(ctx, func(t *store.ReadTx) error {
		// A store that sends elsewhere than the registration says is not read (as approval
		// list's): a sandbox may have rewritten its repo_meta. One that has not read it yet is.
		m, ok, err := t.RepoMeta()
		if err != nil {
			return err
		}
		if ok && (m.Owner != "" || m.Name != "") && workspace.ScopeKey(m.Owner+"/"+m.Name) != workspace.ScopeKey(s.scope) {
			return &app.StoreStateError{Status: readmodel.CrossMismatch, Reason: say(tListMismatch)}
		}
		epoch, err := t.EventEpoch()
		if err != nil {
			return err
		}
		oldest, err := t.OldestEventSeq()
		if err != nil {
			return err
		}
		maxSeq, err := t.MaxEventSeq()
		if err != nil {
			return err
		}
		out.EventMeta = app.EventMeta{Epoch: epoch, Oldest: oldest, Max: maxSeq}
		after := from(out.EventMeta)
		evs, last, err := t.Events(after, min(max(limit, 1), store.MaxEventsRead))
		if err != nil {
			return err
		}
		_, next, err := t.Events(last, 1)
		if err != nil {
			return err
		}
		out.Events, out.Last, out.More = evs, last, next > last
		ids := make([]review.ChangeID, 0, len(evs))
		for _, e := range evs {
			ids = append(ids, e.ChangeID)
		}
		slices.Sort(ids)
		out.Changes, err = t.EventChanges(slices.Compact(ids))
		return err
	})
	if err != nil {
		var se *app.StoreStateError
		if errors.As(err, &se) {
			return app.EventBatch{}, se
		}
		return app.EventBatch{}, listReason(ctx, err)
	}
	return out, nil
}

func (s eventStore) DataVersion(ctx context.Context) (int64, error) { return s.ro.DataVersion(ctx) }
func (s eventStore) Replaced() bool                                 { return s.ro.Replaced() }
func (s eventStore) Close() error                                   { return s.ro.Close() }

var (
	_ app.EventStores = repoEvents{}
	_ app.EventStores = registryEvents{}
	_ app.EventSource = eventStore{}
)
