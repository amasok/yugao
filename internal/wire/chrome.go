package wire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/workspace"
)

// The repositories of `yugao chrome host` (openspec/changes/archive/2026-12-24-chrome-ask design-bridge.md 3 章,
// ADR 0120): every one the user registered with an owner/name, whatever [mcp] repos says
// (that is for the agents). What the page named is only compared with the registration's
// names, never made a path. Stores are opened only when they are there and of this version;
// no approval key is loaded and no GitHub client made.

// maxChromeStores is how many stores the host keeps open to read.
const maxChromeStores = 8

// ChromeRepos are they (chromehost.Repos).
type ChromeRepos struct {
	o    options
	opts []Option
	// repos finds the worktree of a repository in bare form, as the MCP server does.
	repos *MCPRepos

	mu    sync.Mutex // one reading at a time: a seat is one connection
	seats map[string]*chromeSeat
	made  int // seats made so far
}

// chromeSeat is a store open to read.
type chromeSeat struct {
	n      int // which seat it is (the version told)
	ro     *store.ReadOnly
	common os.FileInfo
	q      *app.Query
	used   time.Time
}

var _ chromehost.Repos = (*ChromeRepos)(nil)

// NewChromeRepos is the registered repositories of the user's settings.
func NewChromeRepos(opts ...Option) *ChromeRepos {
	o := newOptions(opts)
	reg, noDirs := o.registry()
	return &ChromeRepos{o: o, opts: opts, seats: map[string]*chromeSeat{},
		repos: &MCPRepos{o: o, opts: opts, registry: workspace.NewBook(reg, nil), reg: reg, noDirs: noDirs,
			seats: map[string]*mcpSeat{}, opening: map[string]*sync.Mutex{}, opened: map[string]string{}}}
}

// Close closes the stores.
func (c *ChromeRepos) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.seats {
		c.drop(k)
	}
}

func (c *ChromeRepos) drop(key string) {
	c.seats[key].ro.Close()
	delete(c.seats, key)
}

func refused(k chromehost.Kind) error { return &chromehost.Refusal{Kind: k} }

// find is the registered entry of repo (owner/name) and what is in its folder.
func (c *ChromeRepos) find(repo string) (e workspace.Entry, f workspace.Found, err error) {
	if !validRepoArg(repo) {
		return e, f, refused(chromehost.KindNotRegistered)
	}
	if c.repos.noDirs != nil {
		return e, f, refused(chromehost.KindUnavailable)
	}
	es, err := c.repos.registry.Load()
	if err != nil || es.Refused != "" {
		return e, f, refused(chromehost.KindUnavailable)
	}
	e, ok := es.Scopes().ByKey[workspace.ScopeKey(repo)]
	if !ok {
		return e, f, refused(chromehost.KindNotRegistered)
	}
	if e.Path == "" {
		return e, f, refused(chromehost.KindUnavailable)
	}
	if f, err = workspace.FindRepo(e.Path); err != nil {
		return e, f, refused(chromehost.KindUnavailable)
	}
	return e, f, nil
}

// storeRefusal is err of a store as chromehost's refusal, nil when it is not one of the
// store's version or absence.
func storeRefusal(err error) error {
	var ve *store.VersionError
	switch {
	case errors.As(err, &ve) && ve.Older():
		return refused(chromehost.KindStoreOld)
	case errors.As(err, &ve):
		return refused(chromehost.KindStoreNew)
	case errors.Is(err, store.ErrNoData): // nothing was ever brought in
		return refused(chromehost.KindNoChange)
	}
	return nil
}

// Read runs fn on repo's store, opened only to read and kept open while it is the same file.
// The store's version is checked in every transaction (store.ReadOnly.View): a store another
// yugao migrated meanwhile is closed.
func (c *ChromeRepos) Read(ctx context.Context, repo string, fn func(chromehost.Reader) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := workspace.ScopeKey(repo)
	e, f, err := c.find(repo)
	if err != nil {
		if c.seats[key] != nil {
			c.drop(key)
		}
		return err
	}
	s, err := c.seat(ctx, key, e, f)
	if err != nil {
		if r := storeRefusal(err); r != nil {
			return r
		}
		return refused(chromehost.KindUnavailable)
	}
	err = fn(chromeReader{Query: s.q, seat: s})
	if r := storeRefusal(err); r != nil {
		c.drop(key)
		return r
	}
	return err
}

func (c *ChromeRepos) seat(ctx context.Context, key string, e workspace.Entry, f workspace.Found) (*chromeSeat, error) {
	cfi, err := os.Stat(f.Common.String())
	if err != nil {
		return nil, err
	}
	if s := c.seats[key]; s != nil {
		if os.SameFile(s.common, cfi) && !s.ro.Replaced() {
			s.used = time.Now()
			return s, nil
		}
		c.drop(key)
	}
	ro, err := store.OpenReadOnly(ctx, f.Common)
	if err != nil {
		return nil, err
	}
	for len(c.seats) >= maxChromeStores {
		oldest := ""
		for k, s := range c.seats {
			if oldest == "" || s.used.Before(c.seats[oldest].used) {
				oldest = k
			}
		}
		c.drop(oldest)
	}
	_, q := app.New(readOnlyStore{ro}, chromeGit{}, app.SystemClock{}, app.NoLinkKey{})
	q.WithWatch(watchLogOf(c.o, []approvalkey.Inside{{Top: e.Path, Common: f.Common.String()}}), "")
	c.made++
	s := &chromeSeat{n: c.made, ro: ro, common: cfi, q: q, used: time.Now()}
	c.seats[key] = s
	return s, nil
}

// chromeReader is a seat as chromehost reads it.
type chromeReader struct {
	*app.Query
	seat *chromeSeat
}

func (r chromeReader) Version(ctx context.Context) (string, error) {
	v, err := r.seat.ro.DataVersion(ctx)
	return fmt.Sprintf("%d.%d", r.seat.n, v), err
}

// readOnlyStore makes store.ReadOnly an app.Store that refuses to write.
type readOnlyStore struct{ ro *store.ReadOnly }

func (s readOnlyStore) View(ctx context.Context, fn func(app.ReadTx) error) error {
	return s.ro.View(ctx, func(t *store.ReadTx) error { return fn(t) })
}

func (readOnlyStore) Update(context.Context, func(app.Tx) error) error { return errChromeReadOnly }

var errChromeReadOnly = errors.New("the store is open only to read")

// chromeGit runs no git: a fix commit is shown without its subject.
type chromeGit struct{ app.NoGit }

func (chromeGit) Subjects(context.Context, []string) (map[string]string, error) { return nil, nil }

// Write opens repo as a writing tool of the MCP server's other repositories does (the common
// directory, the worktree and ADR 0118's settings checked; a bare form in the worktree of
// change's branch), but never makes the store, and closes it after fn.
func (c *ChromeRepos) Write(ctx context.Context, repo, change string, fn func(chromehost.Writer) error) error {
	e, f, err := c.find(repo)
	if err != nil {
		return err
	}
	at := e.Path
	if f.Form.Bare() {
		if at, err = c.repos.bareWorktree(ctx, e, f, MCPTarget{Change: change}); err != nil {
			switch {
			case errors.Is(err, ErrRepoOldStore):
				return refused(chromehost.KindStoreOld)
			case errors.Is(err, ErrRepoNewStore):
				return refused(chromehost.KindStoreNew)
			}
			return refused(chromehost.KindUnavailable)
		}
	}
	opts := append([]Option{WithEnv(c.o.env)}, c.opts...)
	s, err := Open(ctx, at, append(opts, WithCommonDir(f.Common), WithExistingOnly(), func(o *options) { o.chrome = true })...)
	if err != nil {
		if r := storeRefusal(err); r != nil {
			return r
		}
		return refused(chromehost.KindUnavailable)
	}
	defer s.Close()
	err = fn(chromeWriter{s.Review, s.Query})
	if r := storeRefusal(err); r != nil {
		return r
	}
	return err
}

type chromeWriter struct {
	*app.Review
	q *app.Query
}

func (w chromeWriter) RawDiff(ctx context.Context, change string) (app.RawDiff, error) {
	return w.q.RawDiff(ctx, change)
}

// Take counts one write of every host (chromehost.Limiter). The file must be in none of the
// registered repositories.
func (c *ChromeRepos) Take() error {
	state, err := stateDirOf(c.o)
	if err != nil {
		return err
	}
	dirs, err := c.registeredDirs()
	if err != nil {
		return err
	}
	in := approvalkey.NoRepo()
	for _, d := range dirs {
		in = append(in, approvalkey.Inside{Top: d, Common: d})
	}
	err = approvalkey.NewChromeWrites(filepath.Join(state, approvalkey.ChromeWriteFile), in).Take()
	var lim *approvalkey.ErrChromeWriteLimit
	if errors.As(err, &lim) {
		return &chromehost.Refusal{Kind: chromehost.KindRate, RetryAfter: lim.RetryAfter}
	}
	return err
}

// ErrChromeRegistration is a registration that cannot be read, so that no place can be said
// to be outside the registered repositories.
var ErrChromeRegistration = i18n.Errorf(tChromeRegistration)

// registeredDirs are the places of every registered repository that a sandbox may write
// (entryDirs).
func (c *ChromeRepos) registeredDirs() ([]string, error) {
	if c.repos.noDirs != nil {
		return nil, c.repos.noDirs
	}
	es, err := c.repos.registry.Load()
	if err != nil || es.Refused != "" {
		return nil, ErrChromeRegistration
	}
	var dirs []string
	for _, e := range es.Repos {
		d, ok := entryDirs(e, es.Planned, c.o.home)
		if !ok {
			return nil, ErrChromeRegistration
		}
		dirs = append(dirs, d...)
	}
	return dirs, nil
}

// ChromeInside is what `yugao chrome install` asks of a place: whether it is in a registered
// repository. The registration is read once, now.
func ChromeInside(opts ...Option) (func(path string) bool, error) {
	dirs, err := NewChromeRepos(opts...).registeredDirs()
	if err != nil {
		return nil, err
	}
	return func(p string) bool { return pathInside(p, dirs) }, nil
}
