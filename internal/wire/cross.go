package wire

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The cross-repo view of a folder (openspec/changes/archive/2026-12-05-cross-repo-view design.md 7 章, 10 章):
// its registration in the host's settings (workspace), the registered repositories'
// stores opened only to read for the rows (store.OpenReadOnly), opened to write without
// making or migrating them for the sync of the user's own pull requests
// (store.OpenExisting), and one GitHub client that only reads. No git runs, and the key
// that signs approvals is never loaded: only the link key, to check links.

// CrossServices are the cross-repo view's use case of one folder.
type CrossServices struct {
	Cross *app.Cross
	// Folder is the folder's real path.
	Folder string
	folder *workspace.Folder
}

// OpenCross builds the cross-repo view of folder (a folder that is not a repository).
func OpenCross(ctx context.Context, folder string, opts ...Option) (*CrossServices, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	cfg := xdg.ConfigDir()
	f, err := workspace.New(cfg, folder)
	if err != nil {
		return nil, err
	}
	var iopts []ghsync.ImporterOption
	if o.client != nil {
		iopts = append(iopts, ghsync.ImportWith(o.client))
	}
	reader := ghsync.NewImporter(iopts...)
	cross := app.NewCross(folders{f}, peeker{f}, othersReader{reader}, syncers{f: f, key: filepath.Join(cfg, approvalkey.FileName),
		reader: reader}, app.SystemClock{})
	return &CrossServices{Cross: cross, Folder: f.Path(), folder: f}, nil
}

var (
	_ app.Folders     = folders{}
	_ app.Peeker      = peeker{}
	_ app.HeadsPeeker = peeker{}
	_ app.OthersPRs   = othersReader{}
	_ app.OthersReady = othersReader{}
	_ app.Syncers     = syncers{}
	_ app.Git         = app.NoGit{}
)

// folders makes workspace.Folder an app.Folders.
type folders struct{ f *workspace.Folder }

func (a folders) Load(context.Context) (app.Registration, error) {
	reg, err := a.f.Load()
	if err != nil {
		return app.Registration{}, err
	}
	out := app.Registration{Worktrees: reg.Worktrees, Skipped: reg.Skipped, Refused: reg.Refused}
	for _, r := range reg.Repos {
		out.Repos = append(out.Repos, app.RegisteredRepo{Name: r.Name, GitHub: r.GitHub})
	}
	return out, nil
}

func (a folders) Scan(context.Context) (app.Candidates, error) {
	s, err := a.f.Scan()
	if err != nil {
		return app.Candidates{}, err
	}
	out := app.Candidates{Excluded: s.Excluded, Truncated: s.Truncated}
	for _, c := range s.Candidates {
		out.List = append(out.List, app.Candidate{Name: c.Name, GitHub: c.GitHub, HasData: c.HasData})
	}
	return out, nil
}

func (a folders) Add(_ context.Context, repos []app.RegisteredRepo) error {
	rs := make([]workspace.Repo, len(repos))
	for i, r := range repos {
		rs[i] = workspace.Repo{Name: r.Name, GitHub: r.GitHub}
	}
	return a.f.Add(rs)
}

func (a folders) Remove(_ context.Context, name string) error { return a.f.Remove(name) }

// Worktrees are the worktrees of the registered repository name under dir
// (openspec/changes/cross-planned design.md 2 章): Lstat and small files only, no git.
func (a folders) Worktrees(_ context.Context, name, dir string) (app.Worktrees, error) {
	w, err := a.f.Worktrees(name, dir)
	if errors.Is(err, workspace.ErrMissing) {
		return app.Worktrees{}, errMissing
	}
	if err != nil {
		return app.Worktrees{}, reasonError{err}
	}
	out := app.Worktrees{Excluded: w.Excluded, NoBranch: w.NoBranch, More: w.More}
	for _, t := range w.List {
		out.List = append(out.List, app.Worktree{Dir: t.Dir, Branch: t.Branch})
	}
	return out, nil
}

func (a folders) SetWorktrees(_ context.Context, dir string) error { return a.f.SetWorktrees(dir) }

// peeker reads a registered repository's store only to read (design.md 5.1, 5.2).
type peeker struct{ f *workspace.Folder }

func (a peeker) Peek(ctx context.Context, name string) (readmodel.CrossRepo, error) {
	out := readmodel.CrossRepo{Name: termsafe.Visible(name), ReadAt: time.Now()}
	if err := a.f.CheckRepo(name); err != nil {
		if errors.Is(err, workspace.ErrMissing) {
			out.Status, out.Reason = readmodel.CrossMissing, say(tMissing)
		} else {
			out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
		}
		return out, nil
	}
	return peekStore(ctx, out, filepath.Join(a.f.RepoDir(name), ".git"))
}

// peekStore reads the store of the repository whose git folder is common only to read
// into out (design.md 5.1, 5.2).
func peekStore(ctx context.Context, out readmodel.CrossRepo, common string) (readmodel.CrossRepo, error) {
	r, _, err := peekStoreHeads(ctx, out, common, nil)
	return r, err
}

// PeekHeads reads a registered repository's store only to read, as Peek does, and in the
// same transaction which of heads one's own changes have as their head
// (openspec/changes/cross-planned design.md 3 章, app.HeadsPeeker).
func (a peeker) PeekHeads(ctx context.Context, name string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	out := readmodel.CrossRepo{Name: termsafe.Visible(name), ReadAt: time.Now()}
	if err := a.f.CheckRepo(name); err != nil {
		if errors.Is(err, workspace.ErrMissing) {
			out.Status, out.Reason = readmodel.CrossMissing, say(tMissing)
		} else {
			out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
		}
		return out, nil, nil
	}
	return peekStoreHeads(ctx, out, filepath.Join(a.f.RepoDir(name), ".git"), heads)
}

// peekStoreHeads is peekStore with which of heads one's own changes have as their head.
func peekStoreHeads(ctx context.Context, out readmodel.CrossRepo, common string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	var a peeker
	ro, err := store.OpenReadOnly(ctx, common)
	if err != nil {
		r, err := a.failed(out, err)
		return r, nil, err
	}
	defer ro.Close()
	sum, err := ro.CrossSummary(ctx, heads...)
	if err != nil {
		r, err := a.failed(out, err)
		return r, nil, err
	}
	out.Status = readmodel.CrossOK
	out.Rows = make([]readmodel.CrossRow, 0, len(sum.Changes))
	for _, c := range sum.Changes {
		out.Rows = append(out.Rows, readmodel.CrossRowOf(out.Name, c))
	}
	readmodel.SortCrossRows(out.Rows)
	out.More = int(min(sum.More, readmodel.MaxCount+1))
	if len(sum.Theirs) > 0 {
		out.Theirs = sum.Theirs
	}
	for n, k := range sum.TheirsAwaiting {
		if _, ok := sum.Theirs[n]; !ok || k <= 0 {
			continue
		}
		if out.TheirsAwaiting == nil {
			out.TheirsAwaiting = map[int]int{}
		}
		out.TheirsAwaiting[n] = int(min(k, readmodel.MaxCount+1))
	}
	if len(sum.Linked) > 0 {
		out.Linked = sum.Linked
	}
	out.LinkedFull = sum.LinkedFull
	return out, sum.MineHeads, nil
}

// failed is the status row of a store that could not be read; busy and out of time are
// worth trying again, and are the error.
func (peeker) failed(out readmodel.CrossRepo, err error) (readmodel.CrossRepo, error) {
	var ve *store.VersionError
	switch {
	case errors.Is(err, store.ErrNoData):
		out.Status, out.Reason = readmodel.CrossNoData, say(tNoData)
	case errors.As(err, &ve) && ve.Older():
		out.Status, out.Version = readmodel.CrossOlder, ve.Have
		out.Reason = say(tOlderEnter)
	case errors.As(err, &ve):
		out.Status, out.Version = readmodel.CrossNewer, ve.Have
		out.Reason = say(tNewerOpenNew)
	case errors.Is(err, store.ErrBusy), errors.Is(err, store.ErrTimeout):
		out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
		return out, err
	default:
		out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
	}
	return out, nil
}

// reason is err shown on one line, made safe, at most 200 characters, in i18n.Default().
func reason(err error) string { return reasonIn(i18n.Default(), err) }

// reasonIn is reason in l (an error of a pair, i18n.Message).
func reasonIn(l i18n.Lang, err error) string {
	s := strings.Join(strings.Fields(termsafe.Visible(termsafe.String(i18n.Message(l, err)))), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// say is t in i18n.Default(): a reason kept in a read model's field.
func say(t i18n.Text) string { return t.In(i18n.Default()) }

// unreadable is the reason of a store or folder that could not be read for err.
func unreadable(err error) string { return tUnreadable.F(i18n.Default(), reason(err)) }

// reasonError is an error shown as reason shows it, in the language of whoever shows it.
// It does not wrap err (errors.Is does not see through it), as the text it stood for.
type reasonError struct{ err error }

func (e reasonError) Error() string               { return reason(e.err) }
func (e reasonError) Localize(l i18n.Lang) string { return reasonIn(l, e.err) }

// errMissing is a registered repository that is not there any more.
var errMissing = i18n.Errorf(tMissing)

// othersReader makes ghsync.Importer an app.OthersPRs.
type othersReader struct{ imp *ghsync.Importer }

func (a othersReader) Read(ctx context.Context, repos []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	return a.imp.OthersPRs(ctx, repos, withOrg)
}

// Ready is whether there is a token, without asking GitHub (app.OthersReady).
func (a othersReader) Ready(ctx context.Context) error { return a.imp.Ready(ctx) }

// syncers open a registered repository's store for the sync of the user's own pull
// requests, only when it may be written (design.md 5.4 の 1-3).
type syncers struct {
	f      *workspace.Folder
	key    string // approval.key, whose link key checks the links
	reader *ghsync.Importer
}

func (a syncers) Open(ctx context.Context, name, _ string) (*app.Sync, func(), error) {
	if err := a.f.CheckRepo(name); err != nil {
		if errors.Is(err, workspace.ErrMissing) {
			return nil, nil, errMissing
		}
		return nil, nil, reasonError{err}
	}
	repo := a.f.RepoDir(name)
	git := filepath.Join(repo, ".git")
	st, err := store.OpenExisting(ctx, git)
	if err != nil {
		return nil, nil, reasonError{err}
	}
	// The key may be in neither the opened folder nor the repository (a sandbox can write
	// them).
	verify := linkVerifier{approvalkey.NewLinkVerifier(approvalkey.New(a.key, a.f.Path(), repo, git))}
	s := app.NewSync(storeAdapter{st}, app.NoGit{}, app.SystemClock{}, a.reader, verify)
	return s, func() { st.Close() }, nil
}
