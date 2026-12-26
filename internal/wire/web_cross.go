package wire

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The cross-repo `yugao web` (openspec/changes/archive/2026-12-15-web-anywhere design.md 2〜5 章, ADR 0114):
// started outside a repository, it reads the registration's approvals only (as `approval
// list` does: no git, no store made or migrated, no web.lock), and opens a repository
// (its Services, its web.lock) only when the user opens its section. One cross-repo web
// runs at a time (CrossWebLockFile in every folder of SocketDirs' candidates), and the
// approval key, the passkeys' file and those folders must be outside every registered
// repository.

var (
	// ErrWebCross is `yugao web` run outside a repository: cmd/yugao opens the cross-repo
	// web (OpenCrossWeb) instead.
	ErrWebCross = i18n.Errorf(tWebCross)
	// ErrWebRunning is another `yugao web` (the cross-repo one included) holding the
	// repository's web.lock.
	ErrWebRunning = i18n.Errorf(tWebRunning)
	// ErrCrossWebRunning is another cross-repo `yugao web` running.
	ErrCrossWebRunning = i18n.Errorf(tCrossWebRunning)
	// ErrNoRunDir is no folder to keep the cross-repo web's lock in.
	ErrNoRunDir = i18n.Errorf(tNoRunDir)
	// ErrKeyInRegistered is the approval key, the passkeys' file or the lock's folder
	// inside a registered repository: a sandbox there could write them.
	ErrKeyInRegistered = i18n.Errorf(tKeyInRegistered)
)

const (
	// CrossWebLockFile is the cross-repo web's lock, in each folder of runDirs.
	CrossWebLockFile = "web.lock"
	// MaxWebRepos is how many repositories the cross-repo web keeps open at once.
	MaxWebRepos = 20
)

// CrossWeb is the running cross-repo `yugao web`'s repositories.
type CrossWeb struct {
	o    options
	opts []Option // the caller's, given again to each repository's Open
	book workspace.Book

	// Credentials are the passkeys' file (read again at each check), Prover the one
	// prover every repository's approvals share (design.md 7.2).
	Credentials app.WebCredentials
	Prover      *app.WebProver

	configDir string
	runDirs   []string
	unlockRun []func()
	limit     int

	mu      sync.Mutex
	repos   map[string]*WebRepo    // the open ones, by ScopeKey
	opening map[string]*sync.Mutex // one open at a time a scope
	pending int                    // opens past the limit's check, not in repos yet
	closed  bool
	now     func() time.Time
}

// OpenCrossWeb starts the cross-repo web's wiring: refused (nothing kept) when another
// cross-repo web runs, when the approval key does not pass its checks or lies inside a
// registered repository, and when no passkey is registered. It opens no repository and
// runs no git.
func OpenCrossWeb(ctx context.Context, opts ...Option) (*CrossWeb, error) {
	o := newOptions(opts)
	reg, cfgDir, err := o.registryAndConfig()
	if err != nil {
		return nil, err
	}
	c := &CrossWeb{o: o, opts: opts, book: workspace.NewBook(reg, nil), configDir: cfgDir,
		limit: MaxWebRepos, repos: map[string]*WebRepo{}, opening: map[string]*sync.Mutex{}, now: time.Now}
	// The folders are checked against the registration before any is made in it, and
	// again once made (as files).
	c.runDirs = runDirCandidates(o.env)
	if err := c.keyOutsideRegistry(); err != nil {
		return nil, err
	}
	dirs, err := runDirs(o.env)
	if err != nil {
		return nil, err
	}
	c.runDirs = dirs
	if err := c.keyOutsideRegistry(); err != nil {
		return nil, err
	}
	for _, d := range dirs {
		unlock, err := filelock.LockOr(filepath.Join(d, CrossWebLockFile), 0, ErrCrossWebRunning)
		if err != nil {
			c.letGoRun()
			return nil, err
		}
		c.unlockRun = append(c.unlockRun, unlock)
	}
	fail := func(err error) (*CrossWeb, error) {
		c.letGoRun()
		return nil, err
	}
	creds, err := c.passkeys()
	if err != nil {
		return fail(err)
	}
	c.Credentials = creds
	c.Prover = app.NewWebProver(creds, rand.Reader)
	return c, nil
}

// letGoRun lets go of the cross-repo web's locks.
func (c *CrossWeb) letGoRun() {
	for i := len(c.unlockRun) - 1; i >= 0; i-- {
		c.unlockRun[i]()
	}
	c.unlockRun = nil
}

// runDirCandidates are the folders runDirs may use, as paths only (nothing made or
// checked): the socket's one rule (xdg.WebRunDirs, webui.SocketDirs).
func runDirCandidates(e env.Env) []string { return xdg.WebRunDirs(e) }

// RunDirs are the folders whose cross-repo web's lock this web holds: its sockets go
// there (design-open.md 2.1).
func (c *CrossWeb) RunDirs() []string { return slices.Clone(c.runDirs) }

// CrossWebStarting reports whether a cross-repo web holds its lock in one of the folders
// (design-open.md 4 章: it is running, or starting and not listening yet). A folder that
// is not there, or not the user's own 0700 one, is not looked in (nothing is made).
func CrossWebStarting(e env.Env) bool {
	for _, d := range runDirCandidates(e) {
		if fi, err := os.Lstat(d); err != nil || !privateDir(fi) {
			continue
		}
		unlock, err := filelock.LockOr(filepath.Join(d, CrossWebLockFile), 0, ErrCrossWebRunning)
		if err != nil {
			return errors.Is(err, ErrCrossWebRunning)
		}
		unlock()
	}
	return false
}

// CheckCrossWeb does the light checks of the cross-repo web's start (design-open.md 4 章
// の 2), before `yugao web open` starts one: the approval key and the passkeys' file
// usable, outside every registered repository with the lock's folders, and a passkey
// registered. Nothing is made, locked or opened.
func CheckCrossWeb(ctx context.Context, opts ...Option) error {
	o := newOptions(opts)
	reg, cfgDir, err := o.registryAndConfig()
	if err != nil {
		return err
	}
	c := &CrossWeb{o: o, book: workspace.NewBook(reg, nil), configDir: cfgDir,
		runDirs: runDirCandidates(o.env)}
	if err := c.keyOutsideRegistry(); err != nil {
		return err
	}
	_, err = c.passkeys()
	return err
}

// passkeys checks the approval key and that a passkey is registered: the passkeys' file.
func (c *CrossWeb) passkeys() (*approvalkey.WebCredentials, error) {
	key := approvalkey.NewOutsideRepo(filepath.Join(c.configDir, approvalkey.FileName))
	if err := key.Check(); err != nil {
		if errors.Is(err, approvalkey.ErrNoKey) {
			return nil, i18n.Errorf(tNoKeyYet, err)
		}
		return nil, i18n.Errorf(tKeyUnusable, err)
	}
	creds := approvalkey.NewWebCredentials(key)
	list, err := creds.Load()
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, app.ErrNoWebCredentials
	}
	return creds, nil
}

// runDirs are the folders of the cross-repo web's lock (design-open.md 2.1): every one of
// $XDG_RUNTIME_DIR/yugao (when $XDG_RUNTIME_DIR is an absolute path, a folder of the
// user's own, 0700) and $XDG_STATE_HOME/yugao/run, each made 0700 when it is not there and
// checked (not a link, the user's own, 0700). A folder that does not check is refused,
// not mended.
func runDirs(e env.Env) ([]string, error) {
	var out []string
	if rt := xdg.RuntimeDir(e); rt != "" {
		if fi, err := os.Lstat(rt); err == nil && privateDir(fi) {
			d := filepath.Join(rt, xdg.AppName)
			if err := ensurePrivateDir(d); err != nil {
				return nil, err
			}
			out = append(out, d)
		}
	}
	state := xdg.StateDir(e)
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, ErrNoRunDir
	}
	d := filepath.Join(state, "run")
	if err := ensurePrivateDir(d); err != nil {
		return nil, err
	}
	return append(out, d), nil
}

// ensurePrivateDir makes d (0700) when it is not there and checks it is a folder of the
// user's own, not a link, 0700.
func ensurePrivateDir(d string) error {
	if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return i18n.Errorf(tRunDirUnsafe, termsafe.Visible(d))
	}
	fi, err := os.Lstat(d)
	if err != nil || !privateDir(fi) {
		return i18n.Errorf(tRunDirUnsafe, termsafe.Visible(d))
	}
	return nil
}

// privateDir reports whether fi is a folder (not a link) of the user's own that no one
// else may use (0700; Windows has no such mode).
func privateDir(fi fs.FileInfo) bool {
	if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 || !safefile.OwnedByMe(fi) {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode().Perm()&0o077 == 0
}

// guarded are the folders that must be outside every registered repository: the
// settings' (the approval key, the passkeys' file) and the lock's.
func (c *CrossWeb) guarded() []string { return append([]string{c.configDir}, c.runDirs...) }

// keyOutsideRegistry refuses when a guarded folder is inside a registered repository: the
// path written in the registration or the common directory found there (Lstat, no git),
// compared by name (with links resolved) and as files (design.md 2 章).
func (c *CrossWeb) keyOutsideRegistry() error {
	es, err := c.book.Load()
	if err != nil {
		return err
	}
	if es.Unmovable.Inside || insideRepos(c.guarded(), es.Repos) {
		return ErrKeyInRegistered
	}
	return nil
}

// insideRepos reports whether one of files is inside one of the repositories es: the path
// written there, or the common directory found there (Lstat, no git).
func insideRepos(files []string, es []workspace.Entry) bool {
	for _, e := range es {
		if e.Path == "" {
			continue
		}
		dirs := []string{e.Path}
		if f, err := workspace.FindRepo(e.Path); err == nil {
			dirs = append(dirs, f.Common.String())
		}
		if insideAny(files, dirs) {
			return true
		}
	}
	return false
}

// insideAny reports whether one of files is one of dirs or inside it.
func insideAny(files, dirs []string) bool {
	for _, d := range dirs {
		if d == "" {
			continue
		}
		rd := realOrSelf(d)
		fi, statErr := os.Stat(d)
		for _, f := range files {
			there, rest := realThere(f)
			if safefile.Within(f, d) || safefile.Within(filepath.Join(there, rest), rd) || (statErr == nil && safefile.Under(there, fi)) {
				return true
			}
		}
	}
	return false
}

// realOrSelf is p with its links resolved as far as it is there, or p when nothing of it
// resolves.
func realOrSelf(p string) string { return filepath.Join(realThere(p)) }

// realThere is the nearest of p and the folders it is in that is there, with its links
// resolved, and the rest of p, not made yet (p itself and "" when none resolves).
func realThere(p string) (there, rest string) {
	for q := p; ; {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return r, rest
		}
		parent := filepath.Dir(q)
		if parent == q {
			return p, ""
		}
		q, rest = parent, filepath.Join(filepath.Base(q), rest)
	}
}

// Repos are the sections (design.md 2.1): the registration's repositories as `approval
// list` reads them (stores read only, no git), a bare form's status WebBare and the
// version's statuses in the web's words. The list is of the version the browser approves
// (readmodel.WebSchemaVersion): an artifact_pr item, approved in the TUI only, is not in it.
func (c *CrossWeb) Repos(ctx context.Context) (readmodel.ApprovalList, error) {
	l, err := approvalListOf(readmodel.StatusFolder, registryApprovals{book: c.book}, c.o.noArtifacts).
		ListAt(ctx, "", readmodel.WebSchemaVersion, "")
	if err != nil {
		return l, err
	}
	for i, r := range l.Repos {
		switch {
		case r.Status == readmodel.CrossOK && r.Bare:
			l.Repos[i].Status, l.Repos[i].Reason = readmodel.WebBare, say(tWebBare)
		case r.Status == readmodel.CrossOlder:
			l.Repos[i].Reason = say(tWebOlder)
		case r.Status == readmodel.CrossNewer:
			l.Repos[i].Reason = say(tWebNewer)
		}
	}
	return l, nil
}

// webState is a section's status with its reason, as an error.
func webState(status string, reason termsafe.Text) error {
	return &app.StoreStateError{Status: status, Reason: reason}
}

// Open opens the repository of scope (design.md 3 章), once: a scope open already is
// returned as it is. A section that does not open is an *app.StoreStateError of its
// status. The scope is only looked up in the registration (its ScopeKey), never made a
// path.
func (c *CrossWeb) Open(ctx context.Context, scope string) (*WebRepo, error) {
	key := workspace.ScopeKey(scope)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, context.Canceled
	}
	m := c.opening[key]
	if m == nil {
		m = &sync.Mutex{}
		c.opening[key] = m
	}
	c.mu.Unlock()
	m.Lock()
	defer m.Unlock()
	c.mu.Lock()
	if r := c.repos[key]; r != nil && !r.Closed() {
		r.touch()
		c.mu.Unlock()
		return r, nil
	}
	c.mu.Unlock()
	if err := c.makeRoom(); err != nil {
		return nil, err
	}
	r, err := c.open(ctx, scope)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending--
	if err != nil {
		return nil, err
	}
	if c.closed {
		go r.Release("")
		return nil, context.Canceled
	}
	r.touch()
	c.repos[key] = r
	return r, nil
}

// makeRoom keeps a place for one more repository: past the limit, the one used longest
// ago that is pinned by no approval is let go (design.md 9 章の 4 の A); WebLimit when
// every one is.
func (c *CrossWeb) makeRoom() error {
	c.mu.Lock()
	if len(c.repos)+c.pending < c.limit {
		c.pending++
		c.mu.Unlock()
		return nil
	}
	var oldest *WebRepo
	var oldestAt time.Time
	for _, r := range c.repos {
		at, pinned := r.usedAt()
		if pinned {
			continue
		}
		if oldest == nil || at.Before(oldestAt) {
			oldest, oldestAt = r, at
		}
	}
	if oldest == nil {
		c.mu.Unlock()
		return webState(readmodel.WebLimit, termsafe.TextOf(tWebLimit.F(i18n.Default(), c.limit)))
	}
	delete(c.repos, oldest.key)
	c.pending++
	c.mu.Unlock()
	oldest.Release("")
	return nil
}

// open is design.md 3 章's 1 to 6 for scope.
func (c *CrossWeb) open(ctx context.Context, scope string) (*WebRepo, error) {
	key := workspace.ScopeKey(scope)
	// 1: the registration read again: scope's own entry, read, not bare.
	es, err := c.book.Load()
	if err != nil {
		return nil, webState(readmodel.CrossUnreadable, say(tWebNotListed))
	}
	sc := es.Scopes()
	if sc.IsDuplicated(scope) {
		return nil, webState(readmodel.CrossDuplicate, say(tListDuplicate))
	}
	e, ok := sc.ByKey[key]
	if !ok {
		return nil, webState(readmodel.CrossUnreadable, say(tWebNotListed))
	}
	le := listEntry(e)
	if le.Status != "" {
		return nil, webState(le.Status, le.Reason)
	}
	if le.Bare {
		return nil, webState(readmodel.WebBare, say(tWebBare))
	}
	common := le.Store.(listStore).common
	// 2: the store's version, read only (nothing made or migrated); the key's place
	// checked against this repository again.
	if err := storeVersionOK(ctx, common); err != nil {
		return nil, err
	}
	if insideAny(c.guarded(), []string{e.Path, common.String()}) {
		return nil, webState(readmodel.CrossUnreadable, say(tWebKeyInside))
	}
	// 3: the repository's services, the store neither made nor migrated, git asked first
	// whether it finds the common directory read.
	opts := append([]Option{WithEnv(c.o.env)}, c.opts...)
	s, err := Open(ctx, e.Path, append(opts, WithCommonDir(common), WithoutMigrate())...)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, webOpenReason(err)
	}
	fail := func(err error) (*WebRepo, error) {
		s.Close()
		return nil, err
	}
	// The key's place once more, with the work tree git found (a worktree outside the
	// registered path).
	if err := s.approvalKey.Check(); err != nil {
		return fail(webState(readmodel.CrossUnreadable, say(tWebKeyInside)))
	}
	// 4: the repository's web.lock, not waited for.
	unlock, err := s.store.LockWeb(ctx)
	if err != nil {
		if errors.Is(err, store.ErrWebLocked) {
			return fail(webState(readmodel.WebHeld, say(tWebHeld)))
		}
		return fail(webState(readmodel.CrossUnreadable, say(tWebCannotOpen)))
	}
	failLocked := func(err error) (*WebRepo, error) {
		unlock()
		return fail(err)
	}
	// 5: the store sends to the scope's repository.
	var meta string
	if err := s.store.View(ctx, func(tx *store.Tx) error {
		m, _, err := tx.RepoMeta()
		meta = m.Repo()
		return err
	}); err != nil {
		return failLocked(webState(readmodel.CrossUnreadable, say(tWebCannotOpen)))
	}
	switch {
	case meta == "":
		return failLocked(webState(readmodel.WebNoMeta, say(tWebNoMeta)))
	case workspace.ScopeKey(meta) != key:
		return failLocked(webState(readmodel.CrossMismatch, say(tListMismatch)))
	}
	// 6: the approvals go to the scope's part of a challenge.
	s.Publish.WithScope(e.GitHub)
	// link_pr reads of the scope only (openspec/changes/archive/2026-12-15-link-own-pr design.md 4.2), not of
	// the registration the store's folder is found under.
	s.Sync.WithScope(e.GitHub)
	return &WebRepo{c: c, key: key, scope: e.GitHub, s: s, unlock: unlock}, nil
}

// storeVersionOK is nil when the store at common is of this build's version, read only.
func storeVersionOK(ctx context.Context, common repopath.Common) error {
	ro, err := store.OpenReadOnly(ctx, common)
	if err != nil {
		return webOpenReason(listReason(ctx, err))
	}
	defer ro.Close()
	v, err := ro.Version(ctx)
	switch {
	case err != nil:
		return webOpenReason(listReason(ctx, err))
	case v < store.Version():
		return webState(readmodel.CrossOlder, say(tWebOlder))
	case v > store.Version():
		return webState(readmodel.CrossNewer, say(tWebNewer))
	}
	return nil
}

// webOpenReason is err of opening a repository as a section's status: the version's in
// the web's words, a status already made as it is, anything else "cannot be opened" (the
// error's own words, which may hold a path, are not shown).
func webOpenReason(err error) error {
	var ve *store.VersionError
	var se *app.StoreStateError
	switch {
	case errors.As(err, &ve) && ve.Older():
		return webState(readmodel.CrossOlder, say(tWebOlder))
	case errors.As(err, &ve):
		return webState(readmodel.CrossNewer, say(tWebNewer))
	case errors.As(err, &se):
		switch se.Status {
		case readmodel.CrossOlder:
			return webState(se.Status, say(tWebOlder))
		case readmodel.CrossNewer:
			return webState(se.Status, say(tWebNewer))
		}
		return se
	}
	return webState(readmodel.CrossUnreadable, say(tWebCannotOpen))
}

// Close lets go of every repository and the cross-repo web's locks.
func (c *CrossWeb) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	rs := make([]*WebRepo, 0, len(c.repos))
	for _, r := range c.repos {
		rs = append(rs, r)
	}
	c.repos = map[string]*WebRepo{}
	c.mu.Unlock()
	for _, r := range rs {
		r.Release("")
	}
	c.letGoRun()
}

// WebRepo is one repository the cross-repo web opened: its services under its web.lock,
// how many operations use it, how many approvals pin it, and whether it is being closed.
type WebRepo struct {
	c      *CrossWeb
	key    string
	scope  string
	s      *Services
	unlock func()

	mu       sync.Mutex
	ops      sync.WaitGroup
	pins     int
	closing  bool
	status   string // why it was let go ("" for none given)
	lastUsed time.Time
	once     sync.Once
}

// Scope is the registration's owner/name it was opened for.
func (r *WebRepo) Scope() string { return r.scope }

// Publish is its use cases (WithScope given).
func (r *WebRepo) Publish() *app.Publish { return r.s.Publish }

// Groups are its agents' groups of approvals (#213): read, excluded, restored and
// discarded by the browser's user.
func (r *WebRepo) Groups() *app.Groups { return r.s.Groups }

// Cleanup does what is cleaned up after its merges (#258), nil without WithCleanup.
func (r *WebRepo) Cleanup() *app.Cleanup { return r.s.Cleanup }

// Use marks an operation on it (making screens, approving, sending): false once it is
// being closed. release must be called when the operation ends.
func (r *WebRepo) Use() (release func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closing {
		return nil, false
	}
	r.ops.Add(1)
	r.lastUsed = r.c.now()
	var once sync.Once
	return func() { once.Do(r.ops.Done) }, true
}

// Pin keeps it from being let go to make room for another (an approval begun on it, a
// send whose result has not been read): unpin lets it go again.
func (r *WebRepo) Pin() (unpin func()) {
	r.mu.Lock()
	r.pins++
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			r.pins--
			r.mu.Unlock()
		})
	}
}

// usedAt is when it was last used, and whether an approval pins it.
func (r *WebRepo) usedAt() (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastUsed, r.pins > 0
}

func (r *WebRepo) touch() {
	r.mu.Lock()
	r.lastUsed = r.c.now()
	r.mu.Unlock()
}

// VersionChanged is "" while its store is of this build's version, else the section's
// status (older, newer). A failed read is no change (the next look reads again).
func (r *WebRepo) VersionChanged(ctx context.Context) string {
	v, err := r.s.store.SchemaVersion(ctx)
	switch {
	case err != nil || v == store.Version():
		return ""
	case v < store.Version():
		return readmodel.CrossOlder
	}
	return readmodel.CrossNewer
}

// Release lets it go (design.md 5 章): (1) marked closing (2) new operations refused (3)
// those running waited for (4) the store closed (5) web.lock let go. status is why ("" for
// room made, or the server stopping).
func (r *WebRepo) Release(status string) {
	r.once.Do(func() {
		r.mu.Lock()
		r.closing, r.status = true, status
		r.mu.Unlock()
		r.ops.Wait()
		r.s.Close()
		r.unlock()
		r.c.mu.Lock()
		if r.c.repos[r.key] == r {
			delete(r.c.repos, r.key)
		}
		r.c.mu.Unlock()
	})
}

// Closed reports whether it was let go (or is being).
func (r *WebRepo) Closed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closing
}
