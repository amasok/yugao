package wire

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/ghsync"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md 2・3・9 章): a GitHub
// client that only reads (ghsync.Importer, `gh auth token` borrowed only when it reads),
// the gap's file in the state folder (approvalkey.OthersGate) and the registration's
// owner/name only — never the store's repo_meta nor .git/config, which a sandbox can
// write. No store and no approval key.

// WithStatusReviews makes OpenStatus give its status the reader of the reviews
// (app.Status.ReadWithReviews). Without it, no GitHub client and no gap's file are made.
func WithStatusReviews() Option {
	return func(o *options) { o.reviews = true }
}

// stateDirOf is the state folder of o (the tests' own, or yugao's), or config.ErrNoHome
// when it is not known (no absolute home folder, #232).
func stateDirOf(o options) (string, error) {
	if o.stateDir != "" {
		return o.stateDir, nil
	}
	d := xdg.StateDir(o.env)
	if d == "" {
		return "", config.ErrNoHome
	}
	return d, nil
}

// importerOf is the GitHub reader of o.
func importerOf(o options) *ghsync.Importer {
	return ghsync.NewImporter(ghsync.ImportWith(o.newClient()))
}

// othersGateOf is the gap's file of o, which may not be inside any of the repositories
// in. With no state folder known, every use of it fails (config.ErrNoHome).
func othersGateOf(o options, in []approvalkey.Inside) othersGate {
	state, err := stateDirOf(o)
	if err != nil {
		return othersGate{err: err}
	}
	return othersGate{g: approvalkey.NewOthersGate(filepath.Join(state, approvalkey.OthersReadFile), in)}
}

func agentLimitErr(err error) error {
	var lim *approvalkey.ErrAgentSyncLimit
	if errors.As(err, &lim) {
		return &app.AgentLimitError{Message: lim.Error(), RetryAfter: lim.RetryAfter}
	}
	return err
}

func statusAgentSyncs(o options, insideFn func() ([]approvalkey.Inside, error)) (*approvalkey.AgentSyncs, error) {
	inside, err := insideFn()
	if err != nil {
		return nil, err
	}
	state, err := stateDirOf(o)
	if err != nil {
		return nil, err
	}
	return approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), inside), nil
}

// countedReviews is the CLI's reader of the reviews of repos through gate, its GraphQL
// queries counted in agent-sync.json (ghq-anywhere design.md 7 章, one query is one of the
// agents' readings): the queries the reading needs are taken at once before GitHub is
// asked (app.QueryBudget); a query beyond them (a search tried again without the
// organization teams) is taken alone.
func countedReviews(o options, repos app.StatusRepos, gate app.OthersGate, insideFn func() ([]approvalkey.Inside, error)) *app.GatedOthers {
	var mu sync.Mutex
	free := 0 // the queries taken and not yet sent
	syncs := func() (*approvalkey.AgentSyncs, error) { return statusAgentSyncs(o, insideFn) }
	iopts := []ghsync.ImporterOption{ghsync.ImportWith(o.newClient())}
	iopts = append(iopts, ghsync.ImportWithBeforeQuery(func(context.Context) error {
		mu.Lock()
		if free > 0 {
			free--
			mu.Unlock()
			return nil
		}
		mu.Unlock()
		a, err := syncs()
		if err != nil {
			return err
		}
		return agentLimitErr(a.Take())
	}))
	return app.NewGatedOthers(repos, othersReader{ghsync.NewImporter(iopts...)}, gate, app.SystemClock{}).
		WithQueryBudget(app.QueryBudget{
			Max: approvalkey.AgentSyncsPerHour,
			Check: func(n int) error {
				a, err := syncs()
				if err != nil {
					return err
				}
				return agentLimitErr(a.CheckN(n))
			},
			Take: func(n int) error {
				a, err := syncs()
				if err != nil {
					return err
				}
				if err := a.TakeN(n); err != nil {
					return agentLimitErr(err)
				}
				mu.Lock()
				free = n
				mu.Unlock()
				return nil
			},
		})
}

// registryInside is the registered repositories (their folders and, when found, their
// common directories): an empty list, not nil, when none is registered.
func registryInside(book workspace.Book) ([]approvalkey.Inside, error) {
	es, err := book.Load()
	if err != nil {
		return nil, err
	}
	inside := approvalkey.NoRepo()
	for _, e := range es.Repos {
		if e.Path == "" {
			continue
		}
		// A repository whose common directory is not found is kept out by its folder.
		in := approvalkey.Inside{Top: e.Path, Common: e.Path}
		if f, ferr := workspace.FindRepo(e.Path); ferr == nil && !f.Common.IsZero() {
			in.Common = f.Common.String()
		}
		inside = append(inside, in)
	}
	return inside, nil
}

// registryReviews is the reader of the reviews of the global registration's repositories.
func registryReviews(o options, book workspace.Book) *app.GatedOthers {
	insideFn := func() ([]approvalkey.Inside, error) { return registryInside(book) }
	return countedReviews(o, registryAdapter{book: book}, registryGate{o: o, book: book}, insideFn)
}

// registryGate is the gap's file of a global status: it may be inside none of the
// registered repositories (their work trees and common directories), read at every use.
type registryGate struct {
	o    options
	book workspace.Book
}

func (g registryGate) Update(ctx context.Context, fn func(r *app.OthersRecord) bool) error {
	inside, err := registryInside(g.book)
	if err != nil {
		return err
	}
	return othersGateOf(g.o, inside).Update(ctx, fn)
}

// repoReviews is the reader of the reviews of the repository whose common directory is
// common, run in the work tree top: the owner/name the user registered for it only.
func repoReviews(o options, common repopath.Common, top repopath.Top) (*app.GatedOthers, error) {
	registry, err := o.registry()
	if err != nil {
		return nil, err
	}
	reg := registeredOne{reg: registeredRepo{common: common, top: top, reg: registry, env: o.env}, name: repoName(common.String())}
	inside := []approvalkey.Inside{{Top: top.String(), Common: common.String()}}
	insideFn := func() ([]approvalkey.Inside, error) { return inside, nil }
	return countedReviews(o, reg, othersGateOf(o, inside), insideFn), nil
}

// agentReviews is the reader of the MCP server's reviews: sync's AgentOthers, which reads
// the registered owner/name only and counts the agents' readings.
func agentReviews(sync *app.Sync, common repopath.Common) app.StatusReviewsReader {
	name := repoName(common.String())
	return app.ReviewsReaderFunc(func(ctx context.Context) (readmodel.Others, error) { return sync.AgentOthers(ctx, name) })
}

// repoName is the name of the repository whose common directory is common, as the
// status's rows name it (supporting normal, .git, .bare, and name.git).
func repoName(common string) string {
	base := filepath.Base(common)
	if strings.HasPrefix(base, ".") {
		return termsafe.Visible(filepath.Base(filepath.Dir(common)))
	}
	if strings.EqualFold(filepath.Ext(base), ".git") && len(base) > len(".git") {
		base = base[:len(base)-len(".git")]
	}
	return termsafe.Visible(base)
}

// registeredOne is the registration of one repository, as the user registered it in the
// cross-repo view: none when it is not (or has no owner/name).
type registeredOne struct {
	reg  registeredRepo
	name string
}

func (r registeredOne) Load(ctx context.Context) (app.Registration, error) {
	gh, err := r.reg.RegisteredRepo(ctx)
	if err != nil || gh == "" {
		return app.Registration{}, err
	}
	return app.Registration{Repos: []app.RegisteredRepo{{Name: r.name, GitHub: gh}}}, nil
}

// othersGate makes approvalkey.OthersGate an app.OthersGate. err, when set, is why there
// is no gap's file (its folder not known): every Update fails with it.
type othersGate struct {
	g   *approvalkey.OthersGate
	err error
}

func (a othersGate) Update(_ context.Context, fn func(r *app.OthersRecord) bool) error {
	if a.err != nil {
		return a.err
	}
	return a.g.Update(func(r *approvalkey.OthersRecord) bool {
		rec := app.OthersRecord{Reads: r.Reads, OrgRefused: r.OrgRefused, Until: r.Until, Backoff: time.Duration(r.BackoffSec) * time.Second,
			Rate: review.GitHubRate{Limit: r.Rate.Limit, Remaining: r.Rate.Remaining, ResetAt: r.Rate.ResetAt,
				Known: r.Rate.Limit > 0}}
		if !fn(&rec) {
			return false
		}
		r.Reads, r.OrgRefused, r.Until, r.BackoffSec = rec.Reads, rec.OrgRefused, rec.Until.UTC(), int(rec.Backoff/time.Second)
		if rec.Rate.Known {
			r.Rate = approvalkey.OthersRate{Remaining: rec.Rate.Remaining, Limit: rec.Rate.Limit, ResetAt: rec.Rate.ResetAt.UTC()}
		}
		return true
	})
}

var (
	_ app.OthersGate  = othersGate{}
	_ app.StatusRepos = registeredOne{}
)
