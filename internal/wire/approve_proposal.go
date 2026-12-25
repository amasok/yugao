package wire

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/workspace"
)

// The user's setting [review] approve_proposal (#303, openspec/changes/archive/2026-12-23-approve-proposal
// design.md 1 章), read from config.toml every time a screen with an agent's proposal of
// APPROVE is made or approved: a running TUI follows the file, and turning it off stops it
// at once. It is taken only from a file no sandbox can have written: internal/config
// refuses one others can write, and here one whose way passes a registered repository or
// the one yugao runs in.

// approveProposal reads the setting for the repository r: whether it is on, and why it is
// not used ("" when it is on, or just not set). home is the user's home folder ("": none).
func approveProposal(r registeredRepo, home string) func() (on bool, refused string) {
	return func() (bool, string) {
		no := func(t i18n.Text) (bool, string) { return false, t.In(i18n.Default()) }
		cfg, err := config.Load(r.env)
		switch {
		case cfg.ApproveProposalRefused != "":
			return false, cfg.ApproveProposalRefused
		case err != nil:
			// Whether it is set is not known: who did not set it is not told of it.
			return false, ""
		case !cfg.Review.ApproveProposal:
			return false, ""
		}
		if bad := settingsOutside(cfg.ReadChain, r.reg, func() ([]string, bool) { return hereDirs(r) }, home); bad != nil {
			return no(bad.why)
		}
		return true, ""
	}
}

// outsideRefusal is why settingsOutside refuses: why, and the registered repository it is
// for, as shown ("": none of them, or not known).
type outsideRefusal struct {
	why   i18n.Text
	entry string
}

// settingsOutside checks that the way config.toml was reached (chain, config.Load's
// ReadChain) passes no place a sandbox may write: none of a repository registered in reg,
// its worktrees and the linked ones git records, nor of the repository yugao runs in (here
// gives its places, hereDirs; nil: yugao runs in none). nil when it passes none. Whatever
// cannot be checked refuses: no way, a registration not read whole, a place not known.
// home is the user's home folder ("": none).
func settingsOutside(chain []string, reg *workspace.Registry, here func() ([]string, bool), home string) *outsideRefusal {
	switch {
	case len(chain) == 0:
		// Nothing to look at would be nothing refused.
		return &outsideRefusal{why: tApproveNoWay}
	case reg == nil:
		return &outsideRefusal{why: tApproveNoRegistry}
	}
	es, ok := wholeEntries(reg)
	if !ok {
		return &outsideRefusal{why: tApproveNoRegistry}
	}
	var dirs []string
	if here != nil {
		d, ok := here()
		if !ok {
			return &outsideRefusal{why: tApproveNoPlaces}
		}
		dirs = d
	}
	linked, bad, ok := registeredWorktrees(es)
	if !ok {
		return &outsideRefusal{why: tApproveNoPlaces, entry: bad}
	}
	switch inside, bad, ok := chainInRepos(chain, es, append(dirs, linked...), home); {
	case !ok:
		return &outsideRefusal{why: tApproveNoPlaces, entry: bad}
	case inside:
		return &outsideRefusal{why: tApproveInRepo}
	}
	return nil
}

// wholeEntries is the registration; ok is false when it cannot be read whole: an entry left
// out is a repository whose places are not known (one of the same path as another is that
// one's).
func wholeEntries(reg *workspace.Registry) (es workspace.Entries, ok bool) {
	es, err := reg.Load()
	u := es.Unmovable
	return es, err == nil && es.Refused == "" && es.Skipped == 0 && u.Unusable == "" && u.Over+u.Bad == 0
}

// entryShown is the registered entry e as a refusal names it: its owner/name, else its
// folder's name, made safe to show.
func entryShown(e workspace.Entry) string {
	if e.GitHub != "" {
		return termsafe.Visible(e.GitHub)
	}
	return termsafe.Visible(filepath.Base(e.Path))
}

// maxGitdirFile is the largest <common>/worktrees/*/gitdir read (a path and a line break).
const maxGitdirFile = 8 << 10

// hereDirs are the places of the repository r that a sandbox working in it may write: the
// work tree yugao runs in, the common directory, the main work tree beside a .git, and the
// linked worktrees git records (r may not be registered, so its places are not known from
// there). ok is false when a record cannot be read. A sandbox can take a record away from
// .git, but not the first three.
func hereDirs(r registeredRepo) (dirs []string, ok bool) {
	common := r.common.String()
	if r.common.IsZero() || r.top.String() == "" {
		return nil, false
	}
	dirs = []string{r.top.String(), common}
	if filepath.Base(common) == ".git" {
		dirs = append(dirs, filepath.Dir(common))
	}
	linked, ok := recordedWorktrees(common)
	return append(dirs, linked...), ok
}

// registeredWorktrees are the linked worktrees git records in the registered repositories
// es, wherever they are (chainInRepos looks only at the places registered). ok is false
// when a repository there cannot be looked at: a sandbox can make its .git one that is
// refused (writable by others), and bad names it (entryShown).
func registeredWorktrees(es workspace.Entries) (dirs []string, bad string, ok bool) {
	for _, e := range es.Repos {
		if e.Path == "" {
			continue
		}
		f, err := workspace.FindRepo(e.Path)
		if errors.Is(err, workspace.ErrMissing) {
			continue // not here (a disk not mounted, a folder removed)
		}
		if err != nil {
			return nil, entryShown(e), false
		}
		linked, ok := recordedWorktrees(f.Common.String())
		if !ok {
			return nil, entryShown(e), false
		}
		dirs = append(dirs, linked...)
	}
	return dirs, "", true
}

// recordedWorktrees are the linked worktrees git records in the common directory common.
// ok is false when a record cannot be read.
func recordedWorktrees(common string) (dirs []string, ok bool) {
	records := filepath.Join(common, "worktrees")
	es, err := os.ReadDir(records)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	for _, e := range es {
		if e.Type()&fs.ModeSymlink != 0 {
			return nil, false // git makes none: where it leads is not looked at
		}
		if !e.IsDir() {
			continue // no record of git's (a .DS_Store)
		}
		bad := errors.New("wire: a worktree's gitdir cannot be read")
		b, _, err := safefile.Read(filepath.Join(records, e.Name(), "gitdir"), safefile.Policy{Max: maxGitdirFile, NoNUL: true,
			Errors: safefile.Errors{Link: bad, NotRegular: bad, Swapped: bad, TooLarge: bad, NUL: bad}})
		if errors.Is(err, fs.ErrNotExist) {
			continue // git does not take it for a worktree either
		}
		p := strings.TrimRight(string(b), "\r\n")
		if err != nil || p == "" {
			return nil, false
		}
		if !filepath.IsAbs(p) { // worktree.useRelativePaths
			p = filepath.Join(records, e.Name(), p)
		}
		dirs = append(dirs, filepath.Dir(p))
	}
	return dirs, true
}
