package wire

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The cross-repo view of a folder (openspec/changes/archive/2026-12-05-cross-repo-view design.md 7 章, 10 章):
// its registration in the host's settings (workspace), the registered repositories'
// stores opened only to read for the rows (store.OpenReadOnly), opened to write without
// making or migrating them for the sync of the user's own pull requests
// (store.OpenExisting), and one GitHub client that only reads. No git runs, and the key
// that signs approvals is never loaded: only the link key, to check links.

// CrossServices are the cross-repo view's use cases.
type CrossServices struct {
	Cross  *app.Cross
	Folder string
	// Home is the user's home folder ("": none), decided once from the environment
	// (openspec/changes/test-env design.md 2.1): the view shortens paths with it.
	Home      string
	folder    *workspace.Folder
	reg       *workspace.Registry
	cache     *regCache
	configDir string
	// env is the environment the repositories gone into are opened with (OpenMine,
	// OpenPlanned; the caller's options come after it).
	env env.Env
}

// OpenCross builds the global cross-repo view (launched from folder), using repos.toml
// (or read-only from folders.toml while repos.toml does not exist). It never runs ghq.
func OpenCross(ctx context.Context, folder string, opts ...Option) (*CrossServices, error) {
	o := newOptions(opts)
	cfg := o.configDir()
	f, err := workspace.New(cfg, folder)
	if err != nil {
		return nil, err
	}
	reg := o.registry()
	cache := newRegCache(reg, cfg)
	reader := ghsync.NewImporter(ghsync.ImportWith(o.newClient()))
	cross := app.NewCross(
		registryAdapter{reg: reg, cache: cache, f: f},
		registryPeeker{cache: cache},
		othersReader{reader},
		registrySyncers{cache: cache, key: filepath.Join(cfg, approvalkey.FileName), reader: reader, beforeApply: o.beforeApply},
		app.SystemClock{},
	)
	return &CrossServices{Cross: cross, Folder: f.Path(), Home: o.home, folder: f, reg: reg, cache: cache, configDir: cfg,
		env: o.env}, nil
}

var (
	_ app.Registry    = folders{}
	_ app.Registry    = registryAdapter{}
	_ app.Peeker      = peeker{}
	_ app.HeadsPeeker = peeker{}
	_ app.Peeker      = registryPeeker{}
	_ app.HeadsPeeker = registryPeeker{}
	_ app.OthersPRs   = othersReader{}
	_ app.OthersReady = othersReader{}
	_ app.Syncers     = syncers{}
	_ app.Syncers     = registrySyncers{}
	_ app.Git         = app.NoGit{}
)

func entryName(e workspace.Entry) string {
	if e.GitHub != "" {
		_, name, _ := strings.Cut(e.GitHub, "/")
		return name
	}
	return filepath.Base(e.Path)
}

func findRegistryEntry(reg *workspace.Registry, key string) (workspace.Entry, bool) {
	es, err := reg.Load()
	if err != nil || es.Refused != "" {
		return workspace.Entry{}, false
	}
	for _, e := range es.Repos {
		if e.Key() == key {
			return e, true
		}
	}
	return workspace.Entry{}, false
}

type fileStamp struct {
	exists  bool
	mode    fs.FileMode
	size    int64
	modNano int64
}

func lstatStamp(path string) (fileStamp, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fileStamp{}, true
		}
		return fileStamp{}, false
	}
	return fileStamp{
		exists:  true,
		mode:    fi.Mode(),
		size:    fi.Size(),
		modNano: fi.ModTime().UnixNano(),
	}, true
}

type regSnapshot struct {
	stamp [3]fileStamp
	es    workspace.Entries
	byKey map[string]workspace.Entry
}

// regCache caches workspace.Registry.Load and indexes entries by key, revalidating via
// os.Lstat stamps on the config directory, repos.toml, and folders.toml so N-repo scans
// avoid O(N^2) TOML reloads while external edits or swaps are still detected.
type regCache struct {
	reg    *workspace.Registry
	cfgDir string

	mu   sync.RWMutex
	snap *regSnapshot
}

func newRegCache(reg *workspace.Registry, cfgDir string) *regCache {
	return &regCache{reg: reg, cfgDir: cfgDir}
}

func (c *regCache) currentStamp() ([3]fileStamp, bool) {
	var st [3]fileStamp
	if c.cfgDir == "" {
		return st, false
	}
	var ok bool
	if st[0], ok = lstatStamp(c.cfgDir); !ok {
		return st, false
	}
	if st[1], ok = lstatStamp(filepath.Join(c.cfgDir, workspace.ReposFile)); !ok {
		return st, false
	}
	if st[2], ok = lstatStamp(filepath.Join(c.cfgDir, workspace.FoldersFile)); !ok {
		return st, false
	}
	return st, true
}

func (c *regCache) invalidate() {
	c.mu.Lock()
	c.snap = nil
	c.mu.Unlock()
}

func (c *regCache) snapshot() (*regSnapshot, error) {
	stamp, stampOK := c.currentStamp()
	if stampOK {
		c.mu.RLock()
		s := c.snap
		c.mu.RUnlock()
		if s != nil && s.stamp == stamp {
			return s, nil
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	stamp, stampOK = c.currentStamp()
	if stampOK && c.snap != nil && c.snap.stamp == stamp {
		return c.snap, nil
	}
	es, err := c.reg.Load()
	if err != nil {
		c.snap = nil
		return nil, err
	}
	byKey := make(map[string]workspace.Entry, len(es.Repos))
	for _, e := range es.Repos {
		k := e.Key()
		if _, ok := byKey[k]; !ok {
			byKey[k] = e
		}
	}
	s := &regSnapshot{stamp: stamp, es: es, byKey: byKey}
	if stampOK && es.Refused == "" && es.Unmovable.Unusable == "" {
		c.snap = s
	} else {
		c.snap = nil
	}
	return s, nil
}

func (c *regCache) load() (workspace.Entries, error) {
	s, err := c.snapshot()
	if err != nil {
		return workspace.Entries{}, err
	}
	return s.es, nil
}

func (c *regCache) lookup(key string) (workspace.Entry, bool) {
	s, err := c.snapshot()
	if err != nil || s.es.Refused != "" {
		return workspace.Entry{}, false
	}
	e, ok := s.byKey[key]
	return e, ok
}

// registryAdapter makes workspace.Registry (plus launched folder scanning) an app.Registry.
type registryAdapter struct {
	reg   *workspace.Registry
	cache *regCache
	f     *workspace.Folder
}

func (a registryAdapter) Load(context.Context) (app.Registration, error) {
	var es workspace.Entries
	var err error
	if a.cache != nil {
		es, err = a.cache.load()
	} else {
		es, err = a.reg.Load()
	}
	if err != nil {
		return app.Registration{}, err
	}
	out := app.Registration{
		Worktrees:   es.Planned,
		Skipped:     es.Skipped,
		Refused:     es.Refused,
		FromFolders: es.FromFolders,
		Unmovable: app.Unmovable{
			Unusable: es.Unmovable.Unusable,
			Over:     es.Unmovable.Over,
			Bad:      es.Unmovable.Bad,
			SamePath: es.Unmovable.SamePath,
		},
	}
	for _, e := range es.Repos {
		var form app.RepoForm
		var common string
		switch {
		case e.Duplicate:
			form = app.FormNormal
		case e.Path == "":
			form = app.FormMissing
		default:
			if f, ferr := workspace.FindRepo(e.Path); ferr == nil {
				common = f.Common
				if f.Form.Bare() {
					form = app.FormBare
				} else {
					form = app.FormNormal
				}
			} else {
				form = app.FormNormal
			}
		}
		out.Repos = append(out.Repos, app.RegisteredRepo{
			Key:       e.Key(),
			Name:      entryName(e),
			GitHub:    e.GitHub,
			Path:      e.Path,
			Form:      form,
			Common:    common,
			Worktrees: e.Worktrees,
			Duplicate: e.Duplicate,
		})
	}
	return out, nil
}

func (a registryAdapter) Scan(context.Context) (app.Candidates, error) {
	if a.cache != nil {
		a.cache.invalidate()
	}
	s, err := a.f.Scan()
	if err != nil {
		return app.Candidates{}, err
	}
	out := app.Candidates{Excluded: s.Excluded, Truncated: s.Truncated}
	for _, c := range s.Candidates {
		out.List = append(out.List, app.Candidate{
			Name:    c.Name,
			GitHub:  c.GitHub,
			Path:    filepath.Join(a.f.Path(), c.Name),
			HasData: c.HasData,
		})
	}
	return out, nil
}

func (a registryAdapter) Add(_ context.Context, repos []app.RegisteredRepo) error {
	if a.cache != nil {
		defer a.cache.invalidate()
	}
	for _, r := range repos {
		path := r.Path
		if path == "" && r.Key == "" && r.Form != app.FormMissing && r.Name != "" && a.f != nil {
			path = filepath.Join(a.f.Path(), r.Name)
		}
		e := workspace.Entry{
			GitHub:    r.GitHub,
			Path:      path,
			Worktrees: r.Worktrees,
		}
		if err := a.reg.Add(e, false); err != nil {
			return err
		}
	}
	return nil
}

func (a registryAdapter) Remove(_ context.Context, key string) error {
	if a.cache != nil {
		defer a.cache.invalidate()
	}
	return a.reg.Remove(key, false)
}

func (a registryAdapter) Worktrees(_ context.Context, key, dir string) (app.Worktrees, error) {
	var e workspace.Entry
	var ok bool
	if a.cache != nil {
		e, ok = a.cache.lookup(key)
	} else {
		e, ok = findRegistryEntry(a.reg, key)
	}
	if !ok {
		return app.Worktrees{}, errMissing
	}
	if e.Duplicate {
		return app.Worktrees{}, reasonError{i18n.Errorf(tDuplicateRepo)}
	}
	if e.Path == "" {
		return app.Worktrees{}, errMissing
	}
	w, err := a.reg.RepoWorktrees(e.Path, dir)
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

func (a registryAdapter) SetWorktrees(_ context.Context, dir string) error {
	if a.cache != nil {
		defer a.cache.invalidate()
	}
	return a.reg.SetPlanned(dir, false)
}

// registryPeeker reads a registered repository's store only to read through repos.toml.
type registryPeeker struct{ cache *regCache }

func (a registryPeeker) Peek(ctx context.Context, key string) (readmodel.CrossRepo, error) {
	r, _, err := a.PeekHeads(ctx, key, nil)
	return r, err
}

func (a registryPeeker) PeekHeads(ctx context.Context, key string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	e, ok := a.cache.lookup(key)
	if !ok {
		name := key
		if filepath.IsAbs(key) {
			name = filepath.Base(key)
		}
		return readmodel.CrossRepo{
			Key:       key,
			Name:      termsafe.Visible(name),
			Status:    readmodel.CrossUnreadable,
			Reason:    unreadable(errMissing),
			ReadAt:    time.Now(),
			Worktrees: -1,
		}, nil, nil
	}
	out := readmodel.CrossRepo{
		Key:       e.Key(),
		Name:      termsafe.Visible(entryName(e)),
		ReadAt:    time.Now(),
		Worktrees: -1,
	}
	if e.Duplicate {
		out.Status, out.Reason = readmodel.CrossUnreadable, say(tDuplicateRepo)
		return out, nil, nil
	}
	if e.Path == "" {
		out.Status, out.Reason = readmodel.CrossMissing, say(tMissingLocal)
		return out, nil, nil
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		// An entry with a registered path that disappeared or swapped is unreadable, never
		// "手元にありません" (design.md 1.2).
		out.Status, out.Reason = readmodel.CrossUnreadable, unreadable(err)
		return out, nil, nil
	}
	if f.Form.Bare() {
		out.Bare = true
		w, werr := a.cache.reg.RepoWorktrees(e.Path, e.Worktrees)
		if werr != nil {
			out.WorktreeNote = reason(werr)
		} else {
			out.Worktrees = len(w.List)
		}
	}
	return peekStoreHeads(ctx, out, f.Common, heads)
}

// registrySyncers opens a registered repository's store for the sync of the user's own
// pull requests through repos.toml.
type registrySyncers struct {
	cache  *regCache
	key    string
	reader *ghsync.Importer
	// beforeApply is the test's hook for the syncs (options.beforeApply).
	beforeApply func()
}

func (a registrySyncers) Open(ctx context.Context, key, _ string) (*app.Sync, func(), error) {
	e, ok := a.cache.lookup(key)
	if !ok || e.Path == "" {
		return nil, nil, errMissing
	}
	if e.Duplicate {
		return nil, nil, i18n.Errorf(tDuplicateRepo)
	}
	f, err := workspace.FindRepo(e.Path)
	if err != nil {
		if errors.Is(err, workspace.ErrMissing) {
			return nil, nil, errMissing
		}
		return nil, nil, reasonError{err}
	}
	st, err := store.OpenExisting(ctx, f.Common)
	if err != nil {
		return nil, nil, reasonError{err}
	}
	verify := linkVerifier{approvalkey.NewLinkVerifier(approvalkey.New(a.key, approvalkey.Inside{Top: f.Dir, Common: f.Common}))}
	s := hooked(app.NewSync(storeAdapter{st}, app.NoGit{}, app.SystemClock{}, a.reader, verify), a.beforeApply)
	return s, func() { st.Close() }, nil
}

// folders makes workspace.Folder an app.Registry (kept for status until Stage 4).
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
		row := readmodel.CrossRowOf(out.Name, c)
		row.Key = out.Key
		out.Rows = append(out.Rows, row)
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
	// beforeApply is the test's hook for the syncs (options.beforeApply).
	beforeApply func()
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
	verify := linkVerifier{approvalkey.NewLinkVerifier(approvalkey.New(a.key, approvalkey.Inside{Top: repo, Common: git, Folder: a.f.Path()}))}
	s := hooked(app.NewSync(storeAdapter{st}, app.NoGit{}, app.SystemClock{}, a.reader, verify), a.beforeApply)
	return s, func() { st.Close() }, nil
}
