package ghsync

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
)

// recheckAfter is how long a kept client is used before gh's token is read again (a read
// runs `gh auth token`): long enough that a sync's queries do not each run gh, short enough
// that `gh auth switch` is seen without starting yugao again (#229). So a look (ghAs) may
// read with the token of before a `gh auth logout` for as long: only reads, and only as the
// account that approved, so it is left so (#239); a write reads the token again (fresh).
const recheckAfter = 10 * time.Second

// account is the GitHub client of the token gh gives now, kept with the account (viewer) of
// that token once asked: the pair the Sender and the Importer read and write as (#229). The
// token is gh's now, so `gh auth switch` changes it: a client made from another token takes
// the kept one's place with no viewer, and is never written as before its account is asked.
type account struct {
	source  func(ctx context.Context) (*github.Client, error)
	recheck time.Duration // how long the kept client is used without reading gh's token again

	mu     sync.Mutex
	c      *github.Client
	viewer outbox.Viewer // c's account, once asked; zero until then
	read   time.Time     // when the source last gave c's token (monotonic)
}

func newAccount(source func(ctx context.Context) (*github.Client, error)) *account {
	return &account{source: source, recheck: recheckAfter}
}

// latest runs the source: the kept pair when the token is the same as the kept client's,
// else the new client with no viewer, not kept (keep keeps it).
func (a *account) latest(ctx context.Context) (*github.Client, outbox.Viewer, error) {
	if a.source == nil {
		return nil, outbox.Viewer{}, errNoClient
	}
	c, err := a.source(ctx)
	if err != nil {
		return nil, outbox.Viewer{}, loginErr(err)
	}
	if c == nil {
		return nil, outbox.Viewer{}, errNoClient
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.c != nil && a.c.SameToken(c) {
		a.read = time.Now()
		return a.c, a.viewer, nil
	}
	return c, outbox.Viewer{}, nil
}

// keep keeps c with its account v (zero: not asked yet).
func (a *account) keep(c *github.Client, v outbox.Viewer) {
	a.mu.Lock()
	a.c, a.viewer, a.read = c, v, time.Now()
	a.mu.Unlock()
}

// current is the client of gh's token: the kept one while it was read less than recheck
// ago, else read again (a new token's client takes the kept one's place, with no viewer).
// A failure to read gh's token is returned: the user may have logged out.
func (a *account) current(ctx context.Context) (*github.Client, outbox.Viewer, error) {
	return a.within(ctx, a.recheck)
}

// fresh is current with gh's token read again now, whenever it was last read: what a
// write is sent with (#237 の 5), so that `gh auth logout` or `gh auth switch` within
// recheck still stops it. It costs one `gh auth token` (a process) per write.
func (a *account) fresh(ctx context.Context) (*github.Client, outbox.Viewer, error) {
	return a.within(ctx, 0)
}

// within is the client of gh's token: the kept one while it was read less than recheck
// ago, else read again.
func (a *account) within(ctx context.Context, recheck time.Duration) (*github.Client, outbox.Viewer, error) {
	a.mu.Lock()
	c, v, read := a.c, a.viewer, a.read
	a.mu.Unlock()
	if c != nil && time.Since(read) < recheck {
		return c, v, nil
	}
	c, v, err := a.latest(ctx)
	if err != nil {
		return nil, outbox.Viewer{}, err
	}
	if v.ID == "" {
		a.mu.Lock()
		if a.c != c {
			a.c, a.viewer = c, outbox.Viewer{}
		}
		a.read = time.Now()
		a.mu.Unlock()
	}
	return c, v, nil
}

// viewerOf is the account kept with c: zero when c is not the kept client or its account
// was not asked.
func (a *account) viewerOf(c *github.Client) outbox.Viewer {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.c != c {
		return outbox.Viewer{}
	}
	return a.viewer
}

// setViewer keeps v as c's account, when c is still the kept client.
func (a *account) setViewer(c *github.Client, v outbox.Viewer) {
	a.mu.Lock()
	if a.c == c {
		a.viewer = v
	}
	a.mu.Unlock()
}

// forget drops the kept pair after GitHub refused its token, so that the next call asks gh
// again.
func (a *account) forget(err error) {
	if errors.Is(err, github.ErrUnauthorized) {
		a.mu.Lock()
		a.c, a.viewer = nil, outbox.Viewer{}
		a.mu.Unlock()
	}
}

// accountChangedError is a write whose approval's account is not the account of the client
// it would be sent with (gh's token changed since): nothing is sent.
type accountChangedError struct{ was, now string }

func (e *accountChangedError) Error() string { return sayf(tAccountChanged, e.was, e.now) }
