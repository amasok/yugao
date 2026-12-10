package wire

import (
	"context"
	"path/filepath"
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

// folderReviews is the reader of the reviews of the folder f's registered repositories.
func folderReviews(o options, f *workspace.Folder) app.StatusReviewsReader {
	return app.NewGatedOthers(folders{f}, othersReader{importerOf(o)}, folderGate{o: o, f: f}, app.SystemClock{})
}

// folderGate is the gap's file of a folder's status: it may be inside none of the
// registered repositories (their work trees and .git), read at every use. The folder
// itself may hold it (a folder of ~ holds ~/.local/state).
type folderGate struct {
	o options
	f *workspace.Folder
}

func (g folderGate) Update(ctx context.Context, fn func(r *app.OthersRecord) bool) error {
	reg, err := g.f.Load()
	if err != nil {
		return err
	}
	var inside []string
	for _, r := range reg.Repos {
		dir := g.f.RepoDir(r.Name)
		inside = append(inside, dir, filepath.Join(dir, ".git"))
	}
	return othersGateOf(g.o, inside...).Update(ctx, fn)
}

// repoReviews is the reader of the reviews of the repository whose common directory is
// common, run in the work tree top: the owner/name the user registered for it only.
func repoReviews(o options, common, top string) app.StatusReviewsReader {
	reg := registeredOne{reg: registeredRepo{common: common, top: top}, name: repoName(common)}
	return app.NewGatedOthers(reg, othersReader{importerOf(o)}, othersGateOf(o, top, common), app.SystemClock{})
}

// agentReviews is the reader of the MCP server's reviews: sync's AgentOthers, which reads
// the registered owner/name only and counts the agents' readings.
func agentReviews(sync *app.Sync, common string) app.StatusReviewsReader {
	name := repoName(common)
	return app.ReviewsReaderFunc(func(ctx context.Context) (readmodel.Others, error) { return sync.AgentOthers(ctx, name) })
}

// repoName is the name of the repository whose common directory is common, as the
// status's rows name it.
func repoName(common string) string {
	return termsafe.Visible(filepath.Base(filepath.Dir(common)))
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
