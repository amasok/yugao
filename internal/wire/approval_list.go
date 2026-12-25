package wire

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The list of approvals, only read (openspec/changes/archive/2026-12-14-approval-list design.md 3 章): the
// stores are opened only to read (store.OpenReadOnly), never made, migrated or mended; no
// git runs here (the repository's own part, which runs Locate's, is approval.go's); no
// GitHub client, no approval key. The scope of a repository is its registration's
// owner/name only (workspace.Scopes), never its store's nor its .git/config's, and no path
// goes out: the reasons are words of a fixed set (listReason). The archtest checks this
// file imports neither github, ghsync, approvalkey nor gitrepo.

// OpenApprovalList is the list of where dir is, decided as status decides it (Locate):
// the registered repositories outside one, the one repository inside.
func OpenApprovalList(ctx context.Context, dir string, opts ...Option) (*app.ApprovalList, error) {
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
		book := workspace.NewBook(registry, nil)
		return approvalListOf(readmodel.StatusFolder, registryApprovals{book: book}, o.noArtifacts), nil
	}
	return openRepoApprovalList(ctx, o, place.Folder)
}

// repoScoped is the scope of the one repository a list runs in (approval.go's repoScope).
type repoScoped struct {
	scope string        // its registration's owner/name ("" when none may be shown)
	bare  bool          // the registration is of a bare form
	note  termsafe.Text // why scope is "" (not registered, registered twice)
	dup   bool          // scope is "" for being registered twice
}

// RepoApprovalList is the list of the one repository whose common directory is common,
// its scope from scope (the MCP server's list_approvals, and the CLI's inside a
// repository): no registration but that one entry is read. noArtifacts is approvalListOf's.
func RepoApprovalList(common repopath.Common, scope func(context.Context) repoScoped, noArtifacts bool) *app.ApprovalList {
	return approvalListOf(readmodel.StatusRepo, repoApprovals{common: common, scope: scope}, noArtifacts)
}

// approvalListOf is the list of repos; noArtifacts leaves the artifacts to put out
// ([github] artifacts = false).
func approvalListOf(mode string, repos app.ApprovalListRepos, noArtifacts bool) *app.ApprovalList {
	l := app.NewApprovalList(mode, repos, app.SystemClock{})
	if noArtifacts {
		l.WithoutArtifacts()
	}
	return l
}

// repoApprovals is the one repository as the list's registration.
type repoApprovals struct {
	common repopath.Common
	scope  func(context.Context) repoScoped
}

func (r repoApprovals) Load(ctx context.Context, repo string) (app.ApprovalListLoad, error) {
	if repo != "" {
		return app.ApprovalListLoad{}, app.ErrStatusRepoInRepo
	}
	sc := r.scope(ctx)
	return app.ApprovalListLoad{
		Entries: []app.ApprovalListEntry{{Scope: sc.scope, Bare: sc.bare, Store: listStore{common: r.common, scope: sc.scope}}},
		Note:    sc.note,
	}, nil
}

// registryApprovals is the registration (workspace.Book) as the list's.
type registryApprovals struct{ book workspace.Book }

// The bounds of --repo, as status's.
const (
	maxListRepoName = 100
	maxListRepoKey  = 4096
)

func (a registryApprovals) Load(_ context.Context, repo string) (app.ApprovalListLoad, error) {
	es, err := a.book.Load()
	if err != nil {
		return app.ApprovalListLoad{}, err
	}
	if es.Refused != "" {
		if repo != "" {
			return app.ApprovalListLoad{}, app.ErrStatusRepoUnknown
		}
		return app.ApprovalListLoad{Note: termsafe.TextOf(es.Refused)}, nil
	}
	sc := es.Scopes()
	out := app.ApprovalListLoad{Unscoped: sc.Unscoped}
	if repo != "" {
		key, err := listRepo(repo, es, sc)
		if err != nil {
			return app.ApprovalListLoad{}, err
		}
		out.Entries = []app.ApprovalListEntry{listEntry(sc.ByKey[key])}
		return out, nil
	}
	for _, d := range sc.Duplicated {
		out.Entries = append(out.Entries, app.ApprovalListEntry{Scope: d, Status: readmodel.CrossDuplicate, Reason: say(tListDuplicate)})
	}
	// In the scopes' order: which are read before the whole's time runs out is the same
	// every time.
	for _, k := range slices.Sorted(maps.Keys(sc.ByKey)) {
		out.Entries = append(out.Entries, listEntry(sc.ByKey[k]))
	}
	return out, nil
}

// listRepo is the ScopeKey of the entry repo names: its registration key (path or
// owner/name), its scope in any case, or a name no other entry with a scope has.
func listRepo(repo string, es workspace.Entries, sc workspace.Scopes) (string, error) {
	if termsafe.Visible(repo) != repo || utf8.RuneCountInString(repo) > maxListRepoKey {
		return "", app.ErrStatusRepoUnknown
	}
	// of is the scope's key of entry e ("" when it has none to list).
	of := func(e workspace.Entry) (string, error) {
		if e.GitHub == "" || !workspace.ValidRepoGitHub(e.GitHub) {
			return "", app.ErrStatusRepoUnknown
		}
		if sc.IsDuplicated(e.GitHub) {
			return "", app.ErrScopeDuplicated
		}
		return workspace.ScopeKey(e.GitHub), nil
	}
	for _, e := range es.Repos {
		if e.Key() == repo {
			return of(e)
		}
	}
	if sc.IsDuplicated(repo) {
		return "", app.ErrScopeDuplicated
	}
	if _, ok := sc.ByKey[workspace.ScopeKey(repo)]; ok {
		return workspace.ScopeKey(repo), nil
	}
	if utf8.RuneCountInString(repo) > maxListRepoName {
		return "", app.ErrStatusRepoUnknown
	}
	var hit workspace.Entry
	hits := 0
	for _, e := range es.Repos {
		if entryName(e) == repo {
			hit = e
			hits++
		}
	}
	switch hits {
	case 0:
		return "", app.ErrStatusRepoUnknown
	case 1:
		return of(hit)
	}
	return "", app.ErrStatusRepoAmbiguous
}

// listEntry is registered entry e (with a scope of its own) as the list reads it: its
// store found as the cross-repo view finds it (Lstat and small reads, no git).
func listEntry(e workspace.Entry) app.ApprovalListEntry {
	out := app.ApprovalListEntry{Scope: e.GitHub}
	if e.Path == "" {
		out.Status, out.Reason = readmodel.CrossMissing, say(tMissingLocal)
		return out
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		out.Status, out.Reason = readmodel.CrossUnreadable, say(tListUnreadable)
		if errors.Is(err, fs.ErrNotExist) {
			out.Status, out.Reason = readmodel.CrossMissing, say(tMissingLocal)
		}
		return out
	}
	out.Bare = f.Form.Bare()
	out.Store = listStore{common: f.Common, scope: e.GitHub}
	return out
}

// listStore reads one store's candidates for the list, its errors made reasons of a
// fixed set: opened only to read, closed at once.
type listStore struct {
	common repopath.Common
	scope  string // the registration's owner/name the store must send to ("" none checked)
}

func (s listStore) ApprovalCandidates(ctx context.Context, max int) (review.ApprovalCandidates, error) {
	ro, err := store.OpenReadOnly(ctx, s.common)
	if err != nil {
		return review.ApprovalCandidates{}, listReason(ctx, err)
	}
	defer ro.Close()
	out, err := ro.ApprovalCandidates(ctx, max)
	if err != nil {
		return review.ApprovalCandidates{}, listReason(ctx, err)
	}
	// A store that sends elsewhere than the registration says is not listed (design.md
	// 2.1): a sandbox may have rewritten its repo_meta. One that has not read it yet is.
	if s.scope != "" && (out.Owner != "" || out.Name != "") &&
		workspace.ScopeKey(out.Owner+"/"+out.Name) != workspace.ScopeKey(s.scope) {
		return review.ApprovalCandidates{}, &app.StoreStateError{Status: readmodel.CrossMismatch, Reason: say(tListMismatch)}
	}
	return out, nil
}

// listReason is err of a store made a reason of a fixed set by its kind (sentinel, type):
// the error's own words, which may hold a path, are dropped. ctx's end is returned as it
// is.
func listReason(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ve *store.VersionError
	switch {
	case errors.Is(err, store.ErrNoData):
		return &app.StoreStateError{Status: readmodel.CrossNoData, Reason: say(tNoData)}
	case errors.As(err, &ve) && ve.Older():
		return &app.StoreStateError{Status: readmodel.CrossOlder, Reason: say(tOlderOpenYugao)}
	case errors.As(err, &ve):
		return &app.StoreStateError{Status: readmodel.CrossNewer, Reason: say(tNewer)}
	case errors.Is(err, store.ErrTooBigValue):
		return &app.StoreStateError{Status: readmodel.CrossUnreadable, Reason: say(tListTooBig)}
	case errors.Is(err, store.ErrBusy), errors.Is(err, store.ErrTimeout):
		return &app.StoreStateError{Status: readmodel.CrossUnreadable, Reason: say(tListBusy)}
	}
	return &app.StoreStateError{Status: readmodel.CrossUnreadable, Reason: say(tListUnreadable)}
}

var (
	_ app.ApprovalListRepos      = registryApprovals{}
	_ app.ApprovalListRepos      = repoApprovals{}
	_ app.ApprovalCandidateStore = listStore{}
)
