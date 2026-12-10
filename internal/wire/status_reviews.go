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
	"github.com/amasok/yugao/internal/readmodel"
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

// stateDirOf is the state folder of o (the tests' own, or yugao's).
func stateDirOf(o options) string {
	if o.stateDir != "" {
		return o.stateDir
	}
	return xdg.StateDir()
}

// importerOf is the GitHub reader of o.
func importerOf(o options) *ghsync.Importer {
	var iopts []ghsync.ImporterOption
	if o.client != nil {
		iopts = append(iopts, ghsync.ImportWith(o.client))
	}
	return ghsync.NewImporter(iopts...)
}

// othersGateOf is the gap's file of o, which may not be inside any of inside.
func othersGateOf(o options, inside ...string) othersGate {
	return othersGate{approvalkey.NewOthersGate(filepath.Join(stateDirOf(o), approvalkey.OthersReadFile), inside...)}
}

func agentLimitErr(err error) error {
	var lim *approvalkey.ErrAgentSyncLimit
	if errors.As(err, &lim) {
		return &app.AgentLimitError{Message: lim.Error(), RetryAfter: lim.RetryAfter}
	}
	return err
}

func statusAgentSyncs(o options, insideFn func() ([]string, error)) (*approvalkey.AgentSyncs, error) {
	inside, err := insideFn()
	if err != nil {
		return nil, err
	}
	return approvalkey.NewAgentSyncs(filepath.Join(stateDirOf(o), approvalkey.AgentSyncFile), inside...), nil
}

// importerWithQueryCount returns a ghsync.Importer that counts each GraphQL query toward
// the hourly agent read limit in agent-sync.json.
func importerWithQueryCount(o options, insideFn func() ([]string, error)) *ghsync.Importer {
	var iopts []ghsync.ImporterOption
	if o.client != nil {
		iopts = append(iopts, ghsync.ImportWith(o.client))
	}
	iopts = append(iopts, ghsync.ImportWithBeforeQuery(func(context.Context) error {
		a, err := statusAgentSyncs(o, insideFn)
		if err != nil {
			return err
		}
		return agentLimitErr(a.Take())
	}))
	return ghsync.NewImporter(iopts...)
}

func registryInside(cache *regCache) ([]string, error) {
	es, err := cache.load()
	if err != nil {
		return nil, err
	}
	var inside []string
	for _, e := range es.Repos {
		if e.Path == "" {
			continue
		}
		inside = append(inside, e.Path)
		if f, ferr := workspace.FindRepo(e.Path); ferr == nil && f.Common != "" && f.Common != e.Path {
			inside = append(inside, f.Common)
		}
	}
	return inside, nil
}

// registryReviews is the reader of the reviews of the global registration's repositories.
func registryReviews(o options, reg *workspace.Registry, cache *regCache) app.StatusReviewsReader {
	insideFn := func() ([]string, error) { return registryInside(cache) }
	return app.NewGatedOthers(
		registryAdapter{reg: reg, cache: cache},
		othersReader{importerWithQueryCount(o, insideFn)},
		registryGate{o: o, cache: cache},
		app.SystemClock{},
	).WithAgentCheck(func(time.Time) error {
		a, err := statusAgentSyncs(o, insideFn)
		if err != nil {
			return err
		}
		return agentLimitErr(a.Check())
	})
}

// registryGate is the gap's file of a global status: it may be inside none of the
// registered repositories (their work trees and common directories), read at every use.
type registryGate struct {
	o     options
	cache *regCache
}

func (g registryGate) Update(ctx context.Context, fn func(r *app.OthersRecord) bool) error {
	inside, err := registryInside(g.cache)
	if err != nil {
		return err
	}
	return othersGateOf(g.o, inside...).Update(ctx, fn)
}

// repoReviews is the reader of the reviews of the repository whose common directory is
// common, run in the work tree top: the owner/name the user registered for it only.
func repoReviews(o options, common, top string) app.StatusReviewsReader {
	reg := registeredOne{reg: registeredRepo{common: common, top: top}, name: repoName(common)}
	insideFn := func() ([]string, error) { return []string{top, common}, nil }
	return app.NewGatedOthers(
		reg,
		othersReader{importerWithQueryCount(o, insideFn)},
		othersGateOf(o, top, common),
		app.SystemClock{},
	).WithAgentCheck(func(time.Time) error {
		a, err := statusAgentSyncs(o, insideFn)
		if err != nil {
			return err
		}
		return agentLimitErr(a.Check())
	})
}

// agentReviews is the reader of the MCP server's reviews: sync's AgentOthers, which reads
// the registered owner/name only and counts the agents' readings.
func agentReviews(sync *app.Sync, common string) app.StatusReviewsReader {
	name := repoName(common)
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

// othersGate makes approvalkey.OthersGate an app.OthersGate.
type othersGate struct{ g *approvalkey.OthersGate }

func (a othersGate) Update(_ context.Context, fn func(r *app.OthersRecord) bool) error {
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
