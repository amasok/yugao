package wire

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/repopath"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/workspace"
)

// maxPackedRefs bounds the packed-refs read to tell whether a branch is still there.
const maxPackedRefs = 8 << 20

// mergedRows are the merged changes ms of the repository whose git folder is common, for the
// dashboard (#258, openspec/changes/pr-followup design-merge.md 5.3): with which of what
// their cleanups left is there no more, by looking at the names only (no git, nothing
// written). The names are the store's, not verified: they decide only whether a row is
// shown, and are not shown themselves.
func mergedRows(repo string, common repopath.Common, ms []review.CrossMerged) []readmodel.MergedRow {
	var out []readmodel.MergedRow
	var packed *packedRefs
	for _, m := range ms {
		gone := map[review.CleanupStep]bool{}
		for _, r := range m.Steps {
			if r.State == review.CleanupDone {
				continue
			}
			switch r.Step {
			case review.CleanupWorktree:
				gone[r.Step] = pathGone(m.Named.Worktree)
			case review.CleanupFix:
				gone[r.Step] = pathGone(m.Named.FixWorktree)
			case review.CleanupBranch:
				if packed == nil {
					packed = &packedRefs{common: common.String()}
				}
				gone[r.Step] = packed.gone(m.Named.Branch)
			}
		}
		out = append(out, readmodel.MergedRowOf(repo, m, gone))
	}
	return out
}

// pathGone reports whether nothing is at path. One not known, or that cannot be looked at,
// is not gone; nor is one on another computer (Windows), which is not asked.
func pathGone(path string) bool {
	if path == "" || !outbox.CleanupPathOK(path) || strings.HasPrefix(filepath.VolumeName(path), `\\`) {
		return false
	}
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

// packedRefs tells whether a branch is in the repository's files, its packed-refs read once.
type packedRefs struct {
	common string
	read   bool
	refs   []byte
	bad    bool // not known: every branch is taken as there
}

func (p *packedRefs) gone(branch string) bool {
	if !workspace.ValidBranch(branch) {
		return false
	}
	if _, err := os.Lstat(filepath.Join(p.common, "refs", "heads", filepath.FromSlash(branch))); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	if !p.read {
		p.read = true
		// With reftable, the branches are in no file read here.
		if _, err := os.Lstat(filepath.Join(p.common, "reftable")); !errors.Is(err, os.ErrNotExist) {
			p.bad = true
		} else if p.refs, _, err = safefile.Read(filepath.Join(p.common, "packed-refs"), safefile.Policy{Max: maxPackedRefs}); err != nil && !errors.Is(err, os.ErrNotExist) {
			p.bad = true
		}
	}
	return !p.bad && !bytes.Contains(append([]byte("\n"), p.refs...), []byte(" refs/heads/"+branch+"\n"))
}
