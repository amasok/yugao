package wire

import (
	"context"
	"path/filepath"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/workspace"
)

// The cleanup after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3 章), for
// the TUI and `yugao web`: Services.Cleanup is there only when WithCleanup was given, and
// never on the agents' services (OpenMCP) nor the dashboard's preview (OpenPeek).

// CleanupSetup is what the TUI or `yugao web` gives the cleanup.
type CleanupSetup struct {
	// Stay: the program does not leave the work tree it was opened in, which is then kept
	// as one in use (`yugao web`; the TUI moves, Elsewhere).
	Stay bool
	// Steps are the steps chosen at first ([merge] cleanup; nil: all).
	Steps []string
	// OpenAt reports whether a yugao TUI may have the work tree of the real path open.
	OpenAt func(ctx context.Context, path string) bool
}

// WithCleanup makes Open give the cleanup after a merge (Services.Cleanup).
func WithCleanup(c CleanupSetup) Option {
	return func(o *options) { o.cleanup = &c }
}

// newCleanup is s's cleanup of the repository repo opened in the work tree top, its merges
// known through s.Publish, whose browser's screens offer it. github reads a branch there.
func newCleanup(o options, s *Services, repo *gitrepo.Repo, sa storeAdapter, key app.Signer, reg registeredRepo, github app.BranchReader) (*app.Cleanup, error) {
	proofs := &app.MergeProofs{}
	s.Publish.WithMergeProofs(proofs)
	c, err := app.NewCleanup(sa, repo, app.SystemClock{}, key, s.Sync, proofs, app.CleanupOptions{
		Places: reg.worktreeDirs,
		OpenAt: o.cleanup.OpenAt,
		Watch:  watchLogOf(o, []approvalkey.Inside{{Top: reg.top.String(), Common: reg.common.String()}}),
		Here:   reg.top.String(),
		// The TUI goes to Elsewhere, or back to the dashboard.
		CanMove: !o.cleanup.Stay && elsewhere(repo.CommonDir()) != "",
		Steps:   o.cleanup.Steps,
		Home:    o.home,
		GitHub:  github,
	})
	if err != nil {
		return nil, err
	}
	s.Publish.WithCleanup(c)
	return c, nil
}

// worktreeDirs are the real folders r's registration keeps the repository's worktrees in
// (design-merge.md 3.2): its own places, or [planned] worktrees for the normal form with
// none written. A repository not registered has none.
func (r registeredRepo) worktreeDirs(ctx context.Context) ([]string, error) {
	es, e, ok := r.registration(ctx)
	if !ok {
		return nil, nil
	}
	places := e.Worktrees
	if f, err := workspace.FindRepo(e.Path); err != nil {
		return nil, err
	} else if len(places) == 0 && !f.Form.Bare() {
		if es.Planned == "" {
			return nil, nil
		}
		places = workspace.Places{es.Planned}
	}
	return r.reg.PlaceDirs(e.Path, places)
}

// Elsewhere is the folder the TUI goes to when the work tree it has open is to be removed
// (design-merge.md 3.8): the main work tree, or the folder of a bare repository (whose
// dashboard opens). "": not known, and the work tree is kept.
func (s *Services) Elsewhere() string { return elsewhere(s.common) }

// Top is the real path of the work tree s was opened in.
func (s *Services) Top() string { return s.top.String() }

func elsewhere(common repopath.Common) string {
	if p, err := bareFolder(common); err == nil {
		return p
	}
	g := common.String()
	p := filepath.Dir(g)
	f, err := workspace.FindRepo(p)
	if err != nil || f.Form.Bare() || !sameDir(f.Common.String(), g) {
		return ""
	}
	return p
}
