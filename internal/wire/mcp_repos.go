package wire

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The other repositories of one `yugao mcp` (openspec/changes/archive/2026-12-15-mcp-repos design.md): the
// settings' [mcp] repos, read again on every call, kept only when the guards of design.md
// 6 章 pass, and matched with the global registration by scope (owner/name). What an agent
// names is looked at before anything is opened or read; a repository allowed is opened as
// if `yugao mcp` had been started in it, its store neither migrated nor (by a reading
// tool) made.

// The errors of the other repositories, in the agent's words (design-mcp.md 3 章). None
// holds the agent's input or a path.
var (
	ErrRepoArg         = i18n.Errorf(tRepoArg)
	ErrRepoNotAllowed  = i18n.Errorf(tRepoNotAllowed)
	ErrRepoMissing     = i18n.Errorf(tRepoMissing)
	ErrRepoBare        = i18n.Errorf(tRepoBare)
	ErrRepoOldStore    = i18n.Errorf(tRepoOldStore)
	ErrRepoNewStore    = i18n.Errorf(tRepoNewStore)
	ErrRepoNoData      = i18n.Errorf(tRepoNoData)
	ErrRepoUnavailable = i18n.Errorf(tRepoUnavailable)
)

// maxRepoArg is the longest repo an agent may pass (design.md 2 章).
const maxRepoArg = 256

// WithMCPLog makes NewMCPRepos write its lines for the user (design.md 8 章) to w: the
// MCP client's log (`yugao mcp`'s standard error). None are written without it.
func WithMCPLog(w io.Writer) Option {
	return func(o *options) { o.mcpLog = w }
}

// OutsideRepo reports whether git says dir is in no repository (gitrepo.Locate's
// Outside): the only place the MCP server starts without a repository of its own
// (openspec/changes/archive/2026-12-15-mcp-repos design.md 4 章). A bare repository and any error of git are
// not outside: OpenMCP refuses them as before.
func OutsideRepo(ctx context.Context, dir string, opts ...Option) bool {
	o := newOptions(opts)
	loc, err := gitrepo.Locate(ctx, o.env, dir)
	return err == nil && loc.Outside
}

// MCPRepos are the repositories the MCP server may handle besides its own (home).
type MCPRepos struct {
	o    options
	opts []Option // given to Open for every repository opened (after WithEnv)
	// registry is the global registration, kept between calls while its files look the
	// same.
	registry *workspace.CachedBook
	home     *Services // nil: the server runs outside a repository
	enabled  bool

	mu      sync.Mutex
	seats   map[string]*mcpSeat    // by ScopeKey: the open repository of each scope
	opening map[string]*sync.Mutex // by ScopeKey: one opening at a time
	logged  string                 // the lines last written
	opened  map[string]string      // by ScopeKey: the line last written of not opening it
	closed  bool
}

// mcpSeat is one open repository and how many calls use it.
type mcpSeat struct {
	s       *Services
	common  os.FileInfo // its common directory when it was opened
	users   int
	retired bool // replaced: closed when no call uses it
}

// NewMCPRepos is the other repositories of the MCP server whose own repository is home
// (nil when it runs outside one). Whether there are any (Enabled) is decided now, after
// the guards (design.md 4 章), and the lines for the user are written once.
func NewMCPRepos(ctx context.Context, home *Services, opts ...Option) *MCPRepos {
	o := newOptions(opts)
	m := &MCPRepos{o: o, opts: opts, registry: workspace.NewBook(o.registry(), nil), home: home,
		seats: map[string]*mcpSeat{}, opening: map[string]*sync.Mutex{}, opened: map[string]string{}}
	a := m.Allowed(ctx)
	m.enabled = a.listed
	return m
}

// Enabled reports whether [mcp] repos was not empty when the server started: the tools
// take repo, and list_repos is there.
func (m *MCPRepos) Enabled() bool { return m.enabled }

// MCPAllowed are the repositories allowed now.
type MCPAllowed struct {
	// ByScope are the registered entries of [mcp] repos that may be used, by ScopeKey.
	ByScope map[string]workspace.Entry
	// listed is whether [mcp] repos names any after the guards.
	listed bool
}

// Allowed reads config.toml and the registration again (design.md 2 章 の 2) and returns
// what [mcp] repos allows now: none when the settings cannot be read, were refused, name a
// repository in a wrong form, or fail a guard of design.md 6 章. A name not registered (or
// registered twice) is left out alone. The lines for the user are written when they differ
// from the ones written last.
func (m *MCPRepos) Allowed(ctx context.Context) MCPAllowed {
	a, lines := m.allowed(ctx)
	m.log(lines)
	return a
}

func (m *MCPRepos) allowed(ctx context.Context) (MCPAllowed, []string) {
	l := i18n.Default()
	none := MCPAllowed{ByScope: map[string]workspace.Entry{}}
	cfg, err := config.Load(m.o.env)
	if err != nil {
		// The settings cannot be read (TOML, a check): as if [mcp] repos were empty.
		return none, []string{tMCPLogUnreadable.In(l)}
	}
	if cfg.MCPReposRefused != "" {
		return none, []string{tMCPLogRefused.F(l, termsafe.Visible(cfg.MCPReposRefused))}
	}
	var names []string
	seen := map[string]bool{}
	for i, n := range cfg.MCP.Repos {
		if !validRepoArg(n) {
			return none, []string{tMCPLogBadName.F(l, i+1)}
		}
		if k := workspace.ScopeKey(n); !seen[k] {
			seen[k] = true
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return none, nil
	}
	es, err := m.registry.Load()
	if err != nil || es.Refused != "" {
		return none, []string{tMCPLogNoRegistry.In(l)}
	}
	// 6 章 の 1・3: the way to config.toml is inside no registered repository, nor the
	// server's own.
	var dirs []string
	for _, e := range es.Repos {
		d, ok := m.entryDirs(e, es.Planned)
		if !ok {
			return none, []string{tMCPLogNoHome.In(l)}
		}
		dirs = append(dirs, d...)
	}
	dirs = append(dirs, m.homeDirs()...)
	for _, p := range cfg.ReadChain {
		if pathInside(p, dirs) {
			return none, []string{tMCPLogConfigInRepo.In(l)}
		}
	}
	sc := es.Scopes()
	out := MCPAllowed{ByScope: map[string]workspace.Entry{}, listed: true}
	var lines []string
	for _, n := range names {
		k := workspace.ScopeKey(n)
		if e, ok := sc.ByKey[k]; ok {
			out.ByScope[k] = e
			continue
		}
		if sc.IsDuplicated(n) {
			lines = append(lines, tMCPLogDuplicated.F(l, termsafe.Visible(n)))
		} else {
			lines = append(lines, tMCPLogUnregistered.F(l, termsafe.Visible(n)))
		}
	}
	// 6 章 の 2: the settings' and the state's folders are in none of the repositories
	// allowed (nor the server's own).
	dirs = m.homeDirs()
	for _, e := range out.ByScope {
		d, ok := m.entryDirs(e, "")
		if !ok {
			return none, []string{tMCPLogNoHome.In(l)}
		}
		dirs = append(dirs, d...)
	}
	for _, p := range []string{m.o.configDir(), stateDirOf(m.o)} {
		if pathInside(p, dirs) {
			return none, []string{tMCPLogStateInRepo.In(l)}
		}
	}
	return out, lines
}

// log writes lines for the user when they are not the ones written last.
func (m *MCPRepos) log(lines []string) {
	s := strings.Join(lines, "\n")
	m.mu.Lock()
	defer m.mu.Unlock()
	if s == m.logged {
		return
	}
	m.logged = s
	if m.o.mcpLog == nil || s == "" {
		return
	}
	fmt.Fprintln(m.o.mcpLog, s)
}

// homeDirs are the work tree and common directory of the server's own repository.
func (m *MCPRepos) homeDirs() []string {
	if m.home == nil {
		return nil
	}
	return []string{m.home.top.String(), m.home.common.String()}
}

// entryDirs are the places of registered entry e that a sandbox may write (design.md 6 章
// の 1): its folder, the common directory found there, and the places of its worktrees
// (its own, else planned, the registration's [planned] worktrees). ok is false when a
// place is under ~/ and the home folder is not known: the place cannot be checked, so the
// caller allows none.
func (m *MCPRepos) entryDirs(e workspace.Entry, planned string) (dirs []string, ok bool) {
	if e.Path == "" {
		return nil, true
	}
	dirs = []string{e.Path}
	if f, err := workspace.FindRepo(e.Path); err == nil {
		dirs = append(dirs, f.Common.String())
	}
	for _, rel := range []string{e.Worktrees, planned} {
		switch {
		case rel == "" || rel == ".":
		case strings.HasPrefix(rel, "~/"):
			if m.o.home == "" {
				return nil, false
			}
			dirs = append(dirs, filepath.Join(m.o.home, rel[2:]))
		case filepath.IsAbs(rel):
			dirs = append(dirs, rel)
		default:
			dirs = append(dirs, filepath.Join(e.Path, filepath.FromSlash(rel)))
		}
	}
	return dirs, true
}

// pathInside reports whether p (a link's own place, or a file or folder) is one of dirs
// or inside one: by name with the folders above p resolved, and as files with p resolved.
func pathInside(p string, dirs []string) bool {
	parent := realOrSelf(filepath.Dir(p))
	q := filepath.Join(parent, filepath.Base(p))
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if safefile.Within(q, d) || safefile.Within(q, realOrSelf(d)) {
			return true
		}
		if fi, err := os.Stat(d); err == nil && (safefile.Under(parent, fi) || safefile.Under(p, fi)) {
			return true
		}
	}
	return false
}

// validRepoArg reports whether repo is an owner/name an agent may pass (design.md 2 章 の
// 1).
func validRepoArg(repo string) bool {
	return len(repo) <= maxRepoArg && workspace.ValidRepoGitHub(repo)
}

// homeScope is the server's own repository's scope ("" when none).
func (m *MCPRepos) homeScope(ctx context.Context) string {
	if m.home == nil {
		return ""
	}
	return repoScope(registeredRepo{common: m.home.common, top: m.home.top, reg: m.o.registry(), env: m.o.env})(ctx).scope
}

// entry is the entry repo names, checked in design.md 2 章's order (form, the settings
// and registration read again, allowed, on this computer, not bare). home is set when repo
// is the server's own repository's scope.
func (m *MCPRepos) entry(ctx context.Context, repo string) (e workspace.Entry, f workspace.Found, home bool, err error) {
	if !validRepoArg(repo) {
		return e, f, false, ErrRepoArg
	}
	a := m.Allowed(ctx)
	k := workspace.ScopeKey(repo)
	if hs := m.homeScope(ctx); hs != "" && workspace.ScopeKey(hs) == k {
		return e, f, true, nil
	}
	e, ok := a.ByScope[k]
	if !ok {
		return e, f, false, ErrRepoNotAllowed
	}
	if e.Path == "" {
		return e, f, false, ErrRepoMissing
	}
	f, err = workspace.FindRepo(e.Path)
	if errors.Is(err, workspace.ErrMissing) {
		return e, f, false, ErrRepoMissing
	}
	if err != nil {
		m.logOpen(e.GitHub, err)
		return e, f, false, ErrRepoUnavailable
	}
	if f.Form.Bare() {
		return e, f, false, ErrRepoBare
	}
	return e, f, false, nil
}

// Lookup is the use cases of the repository repo names (owner/name), opened as `yugao
// mcp` started in it would open it: its store made when write and there is none
// (WithExistingOrNew), else only opened when it is there (WithExistingOnly); never
// migrated. The server's own repository is home. release must be called when the call is
// done.
func (m *MCPRepos) Lookup(ctx context.Context, repo string, write bool) (*Services, func(), error) {
	e, f, home, err := m.entry(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	if home {
		return m.home, func() {}, nil
	}
	return m.open(ctx, e, f, write)
}

func (m *MCPRepos) open(ctx context.Context, e workspace.Entry, f workspace.Found, write bool) (*Services, func(), error) {
	k := workspace.ScopeKey(e.GitHub)
	m.mu.Lock()
	lock := m.opening[k]
	if lock == nil {
		lock = &sync.Mutex{}
		m.opening[k] = lock
	}
	m.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()

	cfi, err := os.Stat(f.Common.String())
	if err != nil {
		m.logOpen(e.GitHub, err)
		return nil, nil, ErrRepoUnavailable
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, nil, ErrRepoUnavailable
	}
	if st := m.seats[k]; st != nil && os.SameFile(st.common, cfi) {
		st.users++
		m.mu.Unlock()
		return st.s, m.releaser(st), nil
	}
	m.mu.Unlock()

	mode := WithExistingOnly()
	if write {
		mode = WithExistingOrNew()
	}
	opts := append([]Option{WithEnv(m.o.env)}, m.opts...)
	opts = append(opts, WithCommonDir(f.Common), mode, func(o *options) { o.agent = true })
	s, err := Open(ctx, e.Path, opts...)
	if err != nil {
		return nil, nil, m.openError(e.GitHub, err)
	}
	st := &mcpSeat{s: s, common: cfi, users: 1}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		s.Close()
		return nil, nil, ErrRepoUnavailable
	}
	if old := m.seats[k]; old != nil {
		old.retired = true
		if old.users == 0 {
			old.s.Close()
		}
	}
	m.seats[k] = st
	delete(m.opened, k) // opened: the next failure is written again
	m.mu.Unlock()
	return s, m.releaser(st), nil
}

// releaser ends a call's use of st: a seat replaced meanwhile is closed by its last call.
func (m *MCPRepos) releaser(st *mcpSeat) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			st.users--
			if st.users == 0 && (st.retired || m.closed) {
				st.s.Close()
			}
		})
	}
}

// openError is the agent's words for an error opening repository scope: the store's
// version and its absence by kind, any other in fixed words, its own text (which may hold
// a path) for the user's log only.
func (m *MCPRepos) openError(scope string, err error) error {
	var ve *store.VersionError
	switch {
	case errors.As(err, &ve) && ve.Older():
		return ErrRepoOldStore
	case errors.As(err, &ve):
		return ErrRepoNewStore
	case errors.Is(err, store.ErrNoData):
		return ErrRepoNoData
	}
	m.logOpen(scope, err)
	return ErrRepoUnavailable
}

// logOpen writes why repository scope could not be opened to the user's log.
func (m *MCPRepos) logOpen(scope string, err error) {
	if m.o.mcpLog == nil {
		return
	}
	line := tMCPLogOpen.F(i18n.Default(), termsafe.Visible(scope), reason(err))
	key := workspace.ScopeKey(scope)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.opened[key] == line { // once while it stays the same (design.md 8 章)
		return
	}
	m.opened[key] = line
	fmt.Fprintln(m.o.mcpLog, line)
}

// ReadOnly is get_status's and list_approvals's reading of the repository repo names
// (design.md 3 章): from the common directory FindRepo finds, the store opened only to
// read, no git, nothing made. The server's own repository's are home's.
func (m *MCPRepos) ReadOnly(ctx context.Context, repo string) (*app.Status, *app.ApprovalList, error) {
	e, f, home, err := m.entry(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	if home {
		return m.home.Status, m.home.ApprovalList, nil
	}
	scope := termsafe.Visible(e.GitHub)
	name := termsafe.Visible(entryName(e))
	one := oneRepo{name: name, common: f.Common, scope: func(context.Context) string { return scope }, fixed: true}
	st := app.NewStatus(readmodel.StatusRepo, one, one, app.SystemClock{})
	inside := []string{e.Path, f.Common.String()}
	st.WithReviews(countedReviews(m.o, fixedRegistration{name: name, github: e.GitHub}, othersGateOf(m.o, inside...),
		func() ([]string, error) { return inside, nil }))
	reg := m.o.registry()
	reads := &app.PlannedReads{}
	st.WithPlanned(app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		es, err := m.registry.Load()
		if err != nil {
			return readmodel.PlannedNotRead(app.ErrNoPlannedPlace.Error())
		}
		p := singlePlannedRepo{name: name, common: f.Common, entry: e, planned: es.Planned, reg: reg}
		return reads.Of(ctx, p, fixedHeads{p}, name)
	}))
	list := RepoApprovalList(f.Common, func(context.Context) repoScoped { return repoScoped{scope: e.GitHub} })
	return st, list, nil
}

// fixedRegistration is one repository of a known owner/name as the reviews' registration.
type fixedRegistration struct{ name, github string }

func (r fixedRegistration) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: []app.RegisteredRepo{{Name: r.name, GitHub: r.github}}}, nil
}

// List is list_repos's output (design-mcp.md 2.1): the repositories allowed, by scope, in
// ScopeKey's order. Only the registration is read: no store, no git.
func (m *MCPRepos) List(ctx context.Context) (readmodel.MCPRepos, error) {
	a := m.Allowed(ctx)
	out := readmodel.MCPRepos{SchemaVersion: readmodel.MCPReposSchemaVersion, Repos: []readmodel.MCPRepo{}}
	for _, k := range slices.Sorted(maps.Keys(a.ByScope)) {
		e := a.ByScope[k]
		missing, bare := e.Path == "", false
		if !missing {
			f, err := workspace.FindRepo(e.Path)
			missing = errors.Is(err, workspace.ErrMissing) // as Lookup says ErrRepoMissing
			bare = err == nil && f.Form.Bare()
		}
		out.Repos = append(out.Repos, readmodel.MCPRepoOf(e.GitHub, missing, bare))
	}
	return out, nil
}

// FolderStatus is get_status's status outside a repository (design-mcp.md 2.2): `yugao
// status`'s outside one, on the repositories allowed only, the reasons of the rows in
// fixed words. The caller reads it with what the agent asked (ReadWith).
func (m *MCPRepos) FolderStatus(ctx context.Context) (*app.Status, error) {
	book := allowedBook{m: m, snap: &allowedSnap{}}
	clock := app.SystemClock{}
	st := app.NewStatus(readmodel.StatusFolder, registryAdapter{book: book},
		fixedPeeker{registryPeeker{book: book, clock: clock}}, clock)
	st.WithReviews(registryReviews(m.o, book))
	reads := &app.PlannedReads{}
	st.WithPlanned(app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		return reads.Read(ctx, registryAdapter{book: book}, fixedHeads{registryPeeker{book: book, clock: clock}})
	}))
	return st, nil
}

// Close closes every repository opened (a call still running closes its own when done).
func (m *MCPRepos) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for k, st := range m.seats {
		if st.users == 0 {
			st.s.Close()
		}
		delete(m.seats, k)
	}
}

// allowedBook is the registration cut to the repositories allowed now. With snap, it is
// read once and kept for the one get_status it serves (its rows look entries up one by
// one: config.toml and its guards are not read again for each); without, again at every
// Load. It writes nothing.
type allowedBook struct {
	m    *MCPRepos
	snap *allowedSnap
}

// allowedSnap is the registration allowedBook read the first time.
type allowedSnap struct {
	once sync.Once
	es   workspace.Entries
	err  error
}

var errReadOnlyBook = errors.New("wire: the MCP server's registration is read only")

func (b allowedBook) Load() (workspace.Entries, error) {
	if b.snap == nil {
		return b.load()
	}
	b.snap.once.Do(func() { b.snap.es, b.snap.err = b.load() })
	es := b.snap.es
	es.Repos = slices.Clone(es.Repos)
	return es, b.snap.err
}

func (b allowedBook) load() (workspace.Entries, error) {
	a := b.m.Allowed(context.Background())
	es, err := b.m.registry.Load()
	if err != nil {
		return workspace.Entries{}, err
	}
	out := workspace.Entries{Planned: es.Planned}
	for _, k := range slices.Sorted(maps.Keys(a.ByScope)) {
		out.Repos = append(out.Repos, a.ByScope[k])
	}
	return out, nil
}

func (b allowedBook) Lookup(key string) (workspace.Entry, bool) {
	es, err := b.Load()
	if err != nil {
		return workspace.Entry{}, false
	}
	for _, e := range es.Repos {
		if e.Key() == key {
			return e, true
		}
	}
	return workspace.Entry{}, false
}

func (allowedBook) Folder() string                     { return "" }
func (allowedBook) Scan() (workspace.Scan, error)      { return workspace.Scan{}, errReadOnlyBook }
func (allowedBook) Add(workspace.Entry) error          { return errReadOnlyBook }
func (allowedBook) Remove(string) error                { return errReadOnlyBook }
func (allowedBook) SetWorktrees(string) error          { return errReadOnlyBook }
func (allowedBook) SetRepoWorktrees(_, _ string) error { return errReadOnlyBook }

func (b allowedBook) Worktrees(path, place string) (workspace.Worktrees, error) {
	return b.m.registry.Worktrees(path, place)
}

// fixedPeeker is a registry's peeker whose rows' reasons are words of a fixed set.
type fixedPeeker struct{ p registryPeeker }

func (f fixedPeeker) Peek(ctx context.Context, key string) (readmodel.CrossRepo, error) {
	r, err := f.p.Peek(ctx, key)
	return fixedReason(ctx, r), err
}

// fixedHeads is a heads peeker (the planned branches') whose reasons are words of a
// fixed set: the planned branches' notes show the reason as it is.
type fixedHeads struct{ p app.HeadsPeeker }

func (f fixedHeads) PeekHeads(ctx context.Context, key string, heads []string) (readmodel.CrossRepo, map[string]bool, error) {
	r, mine, err := f.p.PeekHeads(ctx, key, heads)
	return fixedReason(ctx, r), mine, err
}

// fixedReason is r with the reason of a store or folder not read in fixed words
// (listReason's set): the error's own words, which may hold a path, are dropped.
func fixedReason(_ context.Context, r readmodel.CrossRepo) readmodel.CrossRepo {
	if r.Status == readmodel.CrossUnreadable {
		r.Reason = say(tListUnreadable)
	}
	r.WorktreeNote = ""
	return r
}

var (
	_ workspace.Book  = allowedBook{}
	_ app.Peeker      = fixedPeeker{}
	_ app.HeadsPeeker = fixedHeads{}
	_ app.StatusRepos = fixedRegistration{}
)
