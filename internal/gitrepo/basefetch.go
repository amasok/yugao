package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Fetching the base GitHub changed a pull request to, with no one asked
// (openspec/changes/send-all design-follow.md 2 章): as FetchPR does (pullfetch.go), and the
// one ref written is the remote-tracking one of the base, forward only, compared with what
// it was. No branch of the user's, nor the work tree, moves.

// checkBaseFetch checks the values of req before any git runs.
func checkBaseFetch(req outbox.BaseFetchRequest) error {
	if !remoteRE.MatchString(req.Remote) || !validRef(req.Remote) || !validRef(req.Branch) || !validOID(req.OID) {
		return fmt.Errorf("%w: the base to fetch", ErrInvalid)
	}
	if !validURL(req.URL) || len(req.Allowed) == 0 {
		return fmt.Errorf("%w: the URL to fetch from", ErrInvalid)
	}
	if _, _, ok := GitHubRepoOf(req.URL); !ok {
		return stop(outbox.FFNotTheRepository, redactURL(req.URL))
	}
	return nil
}

// plainRefPath: the ref's file, when it has one, is a plain file, in folders of the
// user's own (none a link out of the repository). A packed ref has no file.
func (r *Repo) plainRefPath(ref string) error {
	parts := strings.Split(ref, "/")
	p := r.common
	for i, x := range parts {
		p = filepath.Join(p, x)
		fi, err := os.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || i == len(parts)-1 && !fi.Mode().IsRegular() || i < len(parts)-1 && !plainDir(p) {
			return errors.New("the remote-tracking branch is not in a plain folder of the user's")
		}
	}
	return nil
}

// FetchBase fetches branch req.Branch, whose head on GitHub must be req.OID, and moves
// refs/remotes/<remote>/<branch> forward to it (makes it when there is none). It stops with
// an *outbox.FFStop and writes no ref when a setting of the repository's would run a
// command (FFSettings) or is needed for the connection (FFNeedsConfirm), git would fetch
// from elsewhere (FFNotTheRepository), GitHub's branch moved (FFRemoteMoved), the pack is
// past review.MaxPRPack (FFTooMany), or the ref is not behind GitHub's (FFDiverged). A ref
// that has req.OID already is left as it is.
//
// The repository must keep remote-tracking refs (not LocalBase, where the user's own
// branch would be the one to move).
func (r *Repo) FetchBase(ctx context.Context, req outbox.BaseFetchRequest) error {
	if err := checkBaseFetch(req); err != nil {
		return err
	}
	if r.LocalBase(ctx, req.Remote) {
		return fmt.Errorf("%w: the repository keeps no remote-tracking branches", ErrInvalid)
	}
	ref := "refs/remotes/" + req.Remote + "/" + req.Branch
	runs, err := r.PRFetchRuns(ctx)
	if err != nil {
		return err
	}
	if all, _ := outbox.FFStopped(runs); all != "" {
		return stop(outbox.FFSettings, all)
	}
	if in := outbox.InRepoPins(runs); len(in) > 0 {
		k, _, _ := strings.Cut(in[0], "=")
		return stop(outbox.FFNeedsConfirm, k)
	}
	if err := r.checkStore(); err != nil {
		return stop(outbox.FFUnsafeWorktree, err.Error())
	}
	if err := r.plainRefPath(ref); err != nil {
		return stop(outbox.FFUnsafeWorktree, err.Error())
	}
	// A ref that names another (as origin/HEAD does) is not written through.
	if _, err := r.git(ctx, "symbolic-ref", "-q", ref); err == nil {
		return stop(outbox.FFUnsafeWorktree, "the remote-tracking branch names another ref")
	}
	old, err := r.revParse(ctx, ref)
	if err != nil {
		old = "" // none (update-ref below refuses one that is there)
	}
	f, done, err := r.newTempRun(prTempPrefix)
	if err != nil {
		return err
	}
	defer done()
	if err := f.prepare(ctx, req.URL, req.Allowed, nil); err != nil {
		return failed(err)
	}
	if _, err := f.git(ctx, ffFetchTimeout, f.tmp, "", false, nil, "fetch", "-q", "--no-tags", "--no-recurse-submodules",
		"--no-write-fetch-head", "--no-auto-maintenance", "--", testTarget(f.r.dir, req.URL),
		"+refs/heads/"+req.Branch+":refs/incoming/base"); err != nil {
		return failed(err)
	}
	in, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-parse", "-q", "--verify", "--end-of-options", "refs/incoming/base^{commit}")
	if err != nil || strings.TrimSpace(in) != req.OID {
		return stop(outbox.FFRemoteMoved, "")
	}
	if old != "" {
		if has, err := f.ancestor(ctx, req.OID, old); err != nil {
			return failed(err)
		} else if has {
			return nil
		}
		if on, err := f.ancestor(ctx, old, req.OID); err != nil {
			return failed(err)
		} else if !on {
			return stop(outbox.FFDiverged, "")
		}
	}
	if err := f.movePack(ctx, req.OID+"\n", []string{"--local"}, review.MaxPRPack); err != nil {
		if errors.Is(err, errPackTooLarge) {
			return stop(outbox.FFTooMany, "pack")
		}
		return failed(err)
	}
	// The old value compared ("": the ref must not be there): one fetched meanwhile stays.
	if err := f.updateRef(ctx, r.common, "--no-deref", "-m", "yugao: base", "--", ref, req.OID, old); err != nil {
		return failed(err)
	}
	return nil
}

// ancestor reports whether commit a is b or in its history, asked in the temporary
// repository, from the commits themselves (not from a commit-graph file borrowed with the
// local objects).
func (f *ffRun) ancestor(ctx context.Context, a, b string) (bool, error) {
	_, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "-c", "core.commitGraph=false", "merge-base", "--is-ancestor", "--end-of-options", a, b)
	var ge *gitErr
	if errors.As(err, &ge) && ge.exit == 1 {
		return false, nil
	}
	return err == nil, err
}
