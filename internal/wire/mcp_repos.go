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
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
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
	ErrRepoOldStore    = i18n.Errorf(tRepoOldStore)
	ErrRepoNewStore    = i18n.Errorf(tRepoNewStore)
	ErrRepoNoData      = i18n.Errorf(tRepoNoData)
	ErrRepoUnavailable = i18n.Errorf(tRepoUnavailable)

	// The errors of a repository registered in bare form (openspec/changes/archive/2026-12-15-mcp-repos-bare
	// design-mcp.md 2 章). ErrRepoNeedsBranch and ErrRepoBranchArg come as an argument's
	// error (*app.InputError, of repo and of head).
	ErrRepoNeedsBranch   = i18n.Errorf(tRepoNeedsBranch)
	ErrRepoBranchArg     = i18n.Errorf(tRepoBranchArg)
	ErrRepoNoWorktree    = i18n.Errorf(tRepoNoWorktree)
	ErrRepoWorktreeTwice = i18n.Errorf(tRepoWorktreeTwice)
	ErrRepoNoPlace       = i18n.Errorf(tRepoNoPlace)
)

// maxBareSeats is how many worktrees of one bare repository are kept open at once
// (design.md 4.5): the one used least recently gives way to a fifth.
const maxBareSeats = 4

// MCPTarget is what a tool names of the branch whose worktree a repository registered in
// bare form is opened in (design.md 4.1). A repository of the normal form does not look at
// it.
type MCPTarget struct {
	Head   string // start_review's head
	PR     int    // start_review's pr: another person's pull request, no branch decided
	Change string // a change's id, a branch's name or pr:<number>
	Thread string // a thread's id
}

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
	reg      *workspace.Registry // the registration registry reads (nil when noDirs)
	noDirs   error               // why yugao's folders are not known (nothing is allowed then)
	home     *Services           // nil: the server runs outside a repository
	enabled  bool

	mu sync.Mutex
	// seats are the open repositories by ScopeKey + "\x00" + the worktree opened in (its
	// links resolved; "" for the normal form).
	seats   map[string]*mcpSeat
	opening map[string]*sync.Mutex // by ScopeKey: one opening at a time
	logged  string                 // the lines last written
	opened  map[string]string      // by ScopeKey: the line last written of not opening it
	closed  bool
}

// mcpSeat is one open repository and how many calls use it.
type mcpSeat struct {
	s       *Services
	common  os.FileInfo // its common directory when it was opened
	dir     os.FileInfo // the worktree it was opened in (nil for the normal form)
	used    time.Time   // when a call last took it
	users   int
	retired bool // replaced: closed when no call uses it
}

// NewMCPRepos is the other repositories of the MCP server whose own repository is home
// (nil when it runs outside one). Whether there are any (Enabled) is decided now, after
// the guards (design.md 4 章), and the lines for the user are written once.
func NewMCPRepos(ctx context.Context, home *Services, opts ...Option) *MCPRepos {
	o := newOptions(opts)
	// With yugao's folders not known (no absolute home folder, #232), no registration is
	// read: allowed is none (noDirs).
	reg, noDirs := o.registry()
	m := &MCPRepos{o: o, opts: opts, registry: workspace.NewBook(reg, nil), reg: reg, noDirs: noDirs, home: home,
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
	if m.noDirs != nil {
		return none, []string{tMCPLogNoDirs.In(l)}
	}
	es, err := m.registry.Load()
	if err != nil || es.Refused != "" {
		return none, []string{tMCPLogNoRegistry.In(l)}
	}
	// 6 章 の 1・3: the way to config.toml is inside no registered repository, nor the
	// server's own.
	switch inside, _, ok := chainInRepos(cfg.ReadChain, es, m.homeDirs(), m.o.home); {
	case !ok:
		return none, []string{tMCPLogNoHome.In(l)}
	case inside:
		return none, []string{tMCPLogConfigInRepo.In(l)}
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
	dirs := m.homeDirs()
	for _, e := range out.ByScope {
		d, ok := entryDirs(e, "", m.o.home)
		if !ok {
			return none, []string{tMCPLogNoHome.In(l)}
		}
		dirs = append(dirs, d...)
	}
	cfgDir, err := m.o.configDir()
	if err != nil {
		return none, []string{tMCPLogNoDirs.In(l)}
	}
	stateDir, err := stateDirOf(m.o)
	if err != nil {
		return none, []string{tMCPLogNoDirs.In(l)}
	}
	for _, p := range []string{cfgDir, stateDir} {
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
// (all its own, and planned, the registration's [planned] worktrees;
// openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 3.1). ok is false when a place is under ~/
// and the home folder (home) is not known: the place cannot be checked, so the caller
// allows none.
func entryDirs(e workspace.Entry, planned, home string) (dirs []string, ok bool) {
	if e.Path == "" {
		return nil, true
	}
	dirs = []string{e.Path}
	if f, err := workspace.FindRepo(e.Path); err == nil {
		dirs = append(dirs, f.Common.String())
	}
	more, ok := placeDirs(e.Path, append(slices.Clone(e.Worktrees), planned), home)
	if !ok {
		return nil, false
	}
	return append(dirs, more...), true
}

// chainInRepos reports whether the way to config.toml (chain, config.Load's ReadChain)
// passes a place a sandbox may write: one of a registered repository of es (entryDirs), or
// of here, the places of the repository yugao runs in. ok is false when a place cannot be
// checked (entryDirs), and bad names the entry it is of (entryShown).
func chainInRepos(chain []string, es workspace.Entries, here []string, home string) (inside bool, bad string, ok bool) {
	dirs := slices.Clone(here)
	for _, e := range es.Repos {
		d, ok := entryDirs(e, es.Planned, home)
		if !ok {
			return false, entryShown(e), false
		}
		dirs = append(dirs, d...)
	}
	return slices.ContainsFunc(chain, func(p string) bool { return pathInside(p, dirs) }), "", true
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
	if m.home == nil || m.reg == nil {
		return ""
	}
	return repoScope(registeredRepo{common: m.home.common, top: m.home.top, reg: m.reg, env: m.o.env})(ctx).scope
}

// entry is the entry repo names, checked in design.md 2 章's order (form, the settings
// and registration read again, allowed, on this computer; a bare form is the caller's to
// handle, openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 4.1). home is set when repo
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
	return e, f, false, nil
}

// Lookup is the use cases of the repository repo names (owner/name), opened as `yugao
// mcp` started in it would open it: its store made when write and there is none
// (WithExistingOrNew), else only opened when it is there (WithExistingOnly); never
// migrated. The server's own repository is home. A repository registered in bare form
// is opened in the worktree of the branch t names (bareWorktree,
// openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 4 章); t is not looked at for the others.
// release must be called when the call is done.
func (m *MCPRepos) Lookup(ctx context.Context, repo string, t MCPTarget, write bool) (*Services, func(), error) {
	e, f, home, err := m.entry(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	if home {
		return m.home, func() {}, nil
	}
	dir := ""
	if f.Form.Bare() {
		if dir, err = m.bareWorktree(ctx, e, f, t); err != nil {
			return nil, nil, err
		}
	}
	return m.open(ctx, e, f, dir, write)
}

// bareWorktree is the worktree W of the bare repository e (found f) to open for t
// (design.md 4.2): the branch decided first (head, start_review's pr, or the change or
// thread read from the store), then the worktrees found in the registered places (looked
// for again on every call) chosen from. Neither the errors nor anything the agent sees
// holds W, P or a worktree's name; why one cannot be looked for goes to the user's log.
func (m *MCPRepos) bareWorktree(ctx context.Context, e workspace.Entry, f workspace.Found, t MCPTarget) (string, error) {
	theirs, branch := false, ""
	noPlace := f.Form == workspace.FormNameGit && len(e.Worktrees) == 0
	switch {
	case t.Head != "":
		if !workspace.ValidBranch(t.Head) {
			return "", &app.InputError{Field: "head", Err: ErrRepoBranchArg}
		}
		branch = t.Head
	case t.PR != 0:
		theirs = true
	case t.Change != "" || t.Thread != "":
		if noPlace { // no store is opened for a branch that could not be opened
			return "", ErrRepoNoPlace
		}
		var err error
		if theirs, branch, err = m.targetOf(ctx, e, f, t); err != nil {
			return "", err
		}
	default:
		return "", &app.InputError{Field: "repo", Err: ErrRepoNeedsBranch}
	}
	if noPlace {
		return "", ErrRepoNoPlace
	}
	if m.noDirs != nil {
		return "", ErrRepoUnavailable
	}
	w, err := m.registry.Worktrees(e.Path, e.Worktrees)
	if err != nil {
		m.logOpen(e.GitHub, err)
		return "", ErrRepoUnavailable
	}
	dir, err := m.chooseWorktree(e.GitHub, w, theirs, branch)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(e.Path, filepath.FromSlash(dir))
	}
	return dir, nil
}

// chooseWorktree is the folder (as found) of the worktree of branch among w, or for
// another person's pull request (theirs) the one of G/HEAD's branch, else the first found
// (design.md 4.2 の 3). Worktrees not looked at (More) make "none" not certain: then the
// repository is unavailable, and the user's log says why.
func (m *MCPRepos) chooseWorktree(scope string, w workspace.Worktrees, theirs bool, branch string) (string, error) {
	dir, n := "", 0
	if theirs {
		for _, x := range w.List {
			if w.Head != "" && x.Branch == w.Head {
				dir, n = x.Dir, 1
				break
			}
		}
		if n == 0 && len(w.List) > 0 {
			dir, n = w.List[0].Dir, 1
		}
	} else if branch != "" {
		for _, x := range w.List {
			if x.Branch == branch {
				dir = x.Dir
				n++
			}
		}
	}
	switch {
	case n == 0 && w.More > 0:
		m.logLine(scope, tMCPLogWorktreesMore.F(i18n.Default(), termsafe.Visible(scope)))
		return "", ErrRepoUnavailable
	case n == 0:
		return "", ErrRepoNoWorktree
	case n > 1:
		return "", ErrRepoWorktreeTwice
	}
	return dir, nil
}

// targetOf is the branch the change or thread of t names, read from the store of the bare
// repository e (design.md 4.4): through a seat of its scope open on the same common
// directory when there is one, else the store opened as it is (store.OpenExisting:
// neither made nor migrated) and closed.
func (m *MCPRepos) targetOf(ctx context.Context, e workspace.Entry, f workspace.Found, t MCPTarget) (bool, string, error) {
	change, thread := t.Change, t.Thread
	if change != "" {
		thread = ""
	}
	if s, release := m.seatOf(e.GitHub, f.Common.String()); s != nil {
		defer release()
		return app.TargetOf(ctx, storeAdapter{s.store}, change, thread)
	}
	st, err := store.OpenExisting(ctx, f.Common)
	if err != nil {
		return false, "", m.openError(e.GitHub, err)
	}
	defer st.Close()
	return app.TargetOf(ctx, storeAdapter{st}, change, thread)
}

// seatOf is an open seat of scope whose common directory is still common (nil when none),
// taken until release is called.
func (m *MCPRepos) seatOf(scope, common string) (*Services, func()) {
	cfi, err := os.Stat(common)
	if err != nil {
		return nil, nil
	}
	prefix := workspace.ScopeKey(scope) + "\x00"
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil
	}
	for k, st := range m.seats {
		if strings.HasPrefix(k, prefix) && !st.retired && os.SameFile(st.common, cfi) {
			st.users++
			st.used = time.Now()
			return st.s, m.releaser(st)
		}
	}
	return nil, nil
}

// open is the services of e opened in dir (a bare repository's worktree W; "" for the
// normal form, opened at its path): a seat of the same scope and W kept while its common
// directory and W are the same folders (design.md 4.5).
func (m *MCPRepos) open(ctx context.Context, e workspace.Entry, f workspace.Found, dir string, write bool) (*Services, func(), error) {
	scope := workspace.ScopeKey(e.GitHub)
	var dfi os.FileInfo
	at, key := e.Path, scope+"\x00"
	if dir != "" {
		at = dir
		key += realOrSelf(dir)
	}
	m.mu.Lock()
	lock := m.opening[scope]
	if lock == nil {
		lock = &sync.Mutex{}
		m.opening[scope] = lock
	}
	m.mu.Unlock()
	lock.Lock()
	defer lock.Unlock()

	cfi, err := os.Stat(f.Common.String())
	if err == nil && dir != "" {
		dfi, err = os.Stat(dir)
	}
	if err != nil {
		m.logOpen(e.GitHub, err)
		return nil, nil, ErrRepoUnavailable
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, nil, ErrRepoUnavailable
	}
	if st := m.seats[key]; st != nil && os.SameFile(st.common, cfi) && (dfi == nil || st.dir != nil && os.SameFile(st.dir, dfi)) {
		st.users++
		st.used = time.Now()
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
	s, err := Open(ctx, at, opts...)
	if err != nil {
		return nil, nil, m.openError(e.GitHub, err)
	}
	st := &mcpSeat{s: s, common: cfi, dir: dfi, used: time.Now(), users: 1}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		s.Close()
		return nil, nil, ErrRepoUnavailable
	}
	if old := m.seats[key]; old != nil {
		m.retire(key, old)
	}
	if dir != "" {
		m.makeRoom(scope + "\x00")
	}
	m.seats[key] = st
	delete(m.opened, scope) // opened: the next failure is written again
	m.mu.Unlock()
	return s, m.releaser(st), nil
}

// makeRoom retires the seats of a scope (keys beginning with prefix) used least recently
// until one more fits in maxBareSeats. m.mu is held.
func (m *MCPRepos) makeRoom(prefix string) {
	for {
		oldest, n := "", 0
		for k, st := range m.seats {
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			n++
			if oldest == "" || st.used.Before(m.seats[oldest].used) {
				oldest = k
			}
		}
		if n < maxBareSeats {
			return
		}
		m.retire(oldest, m.seats[oldest])
	}
}

// retire takes seat st (key) away: closed now when no call uses it, else by its last
// call. m.mu is held.
func (m *MCPRepos) retire(key string, st *mcpSeat) {
	st.retired = true
	if st.users == 0 {
		st.s.Close()
	}
	delete(m.seats, key)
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
	m.logLine(scope, tMCPLogOpen.F(i18n.Default(), termsafe.Visible(scope), reason(err)))
}

// logLine writes line about repository scope to the user's log, once while it stays the
// same.
func (m *MCPRepos) logLine(scope, line string) {
	if m.o.mcpLog == nil {
		return
	}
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
	clock := app.SystemClock{}
	one := oneRepo{name: name, common: f.Common, clock: clock, scope: func(context.Context) string { return scope }, fixed: true}
	st := app.NewStatus(readmodel.StatusRepo, one, one, clock)
	inside := []approvalkey.Inside{{Top: e.Path, Common: f.Common.String()}}
	st.WithReviews(countedReviews(m.o, fixedRegistration{name: name, github: e.GitHub}, othersGateOf(m.o, inside),
		func() ([]approvalkey.Inside, error) { return inside, nil }))
	reg := m.reg
	reads := &app.PlannedReads{}
	st.WithPlanned(app.PlannedReaderFunc(func(ctx context.Context) readmodel.StatusPlanned {
		es, err := m.registry.Load()
		if err != nil {
			return readmodel.PlannedNotRead(app.ErrNoPlannedPlace.Error())
		}
		p := singlePlannedRepo{name: name, common: f.Common, entry: e, planned: es.Planned, reg: reg}
		return reads.Of(ctx, p, fixedHeads{p}, name)
	}))
	// A bare form's rows have no web_path: the cross-repo web does not open its stages
	// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 4.1).
	bare := f.Form.Bare()
	list := RepoApprovalList(f.Common, func(context.Context) repoScoped { return repoScoped{scope: e.GitHub, bare: bare} }, m.o.noArtifacts)
	st.WithWatchers(watchReaderOf(m.o), nil).WithAutoRequest(autoRequestMode(m.o)) // the watchers: only when asked
	return st, list, nil
}

// Events is list_events's reader (#197 design.md 4 章): of the repository repo names
// (the server's own is its own reader), or, with repo "", of every repository allowed.
// Positions of repositories out of that range are carried, never dropped. No store is
// made and no git runs.
func (m *MCPRepos) Events(ctx context.Context, repo string) (*app.Events, error) {
	if repo == "" {
		return app.NewEvents(registryEvents{book: allowedBook{m: m}}, app.SystemClock{}), nil
	}
	e, f, home, err := m.entry(ctx, repo)
	if err != nil {
		return nil, err
	}
	if home {
		return m.home.Events, nil
	}
	return app.NewEvents(fixedEvents{entry: eventEntry(e.GitHub, f.Common)}, app.SystemClock{}), nil
}

// fixedEvents is one store as the events' range.
type fixedEvents struct{ entry app.EventEntry }

func (f fixedEvents) Load(context.Context) (app.EventStoreSet, error) {
	return app.EventStoreSet{Entries: []app.EventEntry{f.entry}}, nil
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
	st.WithWatchers(watchReaderOf(m.o), nil).WithAutoRequest(autoRequestMode(m.o)) // the watchers: only when asked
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
	if b.m.noDirs != nil {
		return workspace.Entries{}, b.m.noDirs
	}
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

func (allowedBook) Folder() string                                  { return "" }
func (allowedBook) Scan() (workspace.Scan, error)                   { return workspace.Scan{}, errReadOnlyBook }
func (allowedBook) Add(workspace.Entry) error                       { return errReadOnlyBook }
func (allowedBook) Remove(string) error                             { return errReadOnlyBook }
func (allowedBook) SetWorktrees(string) error                       { return errReadOnlyBook }
func (allowedBook) SetRepoWorktrees(string, workspace.Places) error { return errReadOnlyBook }

func (b allowedBook) Worktrees(path string, places workspace.Places) (workspace.Worktrees, error) {
	if b.m.noDirs != nil {
		return workspace.Worktrees{}, b.m.noDirs
	}
	return b.m.registry.Worktrees(path, places)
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
