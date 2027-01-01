package gitrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Bringing the local branch to GitHub's head after "Update branch", with no one asked
// (openspec/changes/archive/2026-12-26-send-all design-follow.md 3 章): the fast-forward of fastforward.go,
// only when every commit new on GitHub's side of the branch is a merge of the base that git
// makes again to the same content, and the work tree has nothing of the user's under way.

// checkHeadFollow checks the values of req before any git runs.
func checkHeadFollow(req outbox.HeadFollowRequest) error {
	if !remoteRE.MatchString(req.Remote) || !validRef(req.Remote) || !validRef(req.Branch) || !validRef(req.Base) ||
		req.Branch == req.Base || !validOID(req.LocalOID) || !validOID(req.HeadOID) || !validOID(req.BaseOID) || !changeIDRE.MatchString(req.ChangeID) {
		return fmt.Errorf("%w: the branch to follow", ErrInvalid)
	}
	if !validURL(req.URL) || len(req.Allowed) == 0 {
		return fmt.Errorf("%w: the URL to fetch from", ErrInvalid)
	}
	if _, _, ok := GitHubRepoOf(req.URL); !ok {
		return stop(outbox.FFNotTheRepository, redactURL(req.URL))
	}
	return nil
}

// FollowPRHead moves the local branch req.Branch, at req.LocalOID, to GitHub's head
// req.HeadOID, with the remote-tracking refs of the base and the head, and says how many
// commits it took in. It stops with an *outbox.FFStop, the branch and the files as they
// were (but for FFHalfMoved), when anything F would show or stop at is there, when the work
// tree has a change or a new file, when the new commits are not all merges of req.BaseOID's
// history alone (FFNotOnlyBase), or when that cannot be told (FFCannotTell).
//
// again is asked once more, after the fetch and right before anything is moved, whether to
// go on (the caller's own conditions); its error is returned as it is.
func (r *Repo) FollowPRHead(ctx context.Context, req outbox.HeadFollowRequest, again func(context.Context) error) (int, error) {
	if err := checkHeadFollow(req); err != nil {
		return 0, err
	}
	if req.LocalOID == req.HeadOID {
		return 0, nil
	}
	if local, err := r.LocalBase(ctx, req.Remote); err != nil {
		return 0, err
	} else if local {
		return 0, stop(outbox.FFCannotTell, "the repository keeps no remote-tracking branches")
	}
	if _, err := os.Lstat(filepath.Join(r.common, "shallow")); !errors.Is(err, os.ErrNotExist) {
		return 0, stop(outbox.FFCannotTell, "shallow")
	}
	wt, err := r.BranchWorktree(ctx, req.Branch)
	if err != nil {
		return 0, err
	}
	runs, err := r.FastForwardRuns(ctx, wt)
	if err != nil {
		return 0, err
	}
	if err := nothingToShow(runs); err != nil {
		return 0, err
	}
	if err := r.checkStore(); err != nil {
		return 0, stop(outbox.FFUnsafeWorktree, err.Error())
	}
	if _, _, err := r.trackingRef(ctx, req.Remote, req.Base); err != nil {
		return 0, err
	}
	same := func() error {
		now, err := r.BranchWorktree(ctx, req.Branch)
		if err != nil {
			return err
		}
		if now != wt {
			return stop(outbox.FFRunsChanged, "the work tree changed")
		}
		again, err := r.FastForwardRuns(ctx, wt)
		if err != nil {
			return err
		}
		if outbox.PushRunsDigest(again) != outbox.PushRunsDigest(runs) {
			return stop(outbox.FFRunsChanged, "")
		}
		if oid, err := r.BranchOID(ctx, req.Branch); err != nil || oid != req.LocalOID {
			return stop(outbox.FFLocalMoved, "")
		}
		return nil
	}
	if err := same(); err != nil {
		return 0, err
	}

	f, done, err := r.newFFRun()
	if err != nil {
		return 0, err
	}
	defer done()
	f.strict = true
	if wt.CheckedOut { // before the network is used
		if _, _, err := f.worktreeState(ctx, wt, runs); err != nil {
			return 0, failed(err)
		}
	}
	if err := f.fetchHeadAndBase(ctx, req); err != nil {
		return 0, failed(err)
	}
	n, err := f.onlyBaseMerges(ctx, req.LocalOID, req.HeadOID, req.BaseOID)
	if err != nil {
		var fs *outbox.FFStop
		if errors.As(err, &fs) || ctx.Err() != nil {
			return 0, failed(err)
		}
		return 0, stop(outbox.FFCannotTell, err.Error())
	}
	if n > outbox.MaxFFCommits {
		return 0, stop(outbox.FFTooMany, strconv.Itoa(n))
	}
	if err := f.movePack(ctx, req.HeadOID+"\n"+req.BaseOID+"\n", []string{"--local"}, maxFFPack); err != nil {
		if errors.Is(err, errPackTooLarge) {
			return 0, stop(outbox.FFTooMany, "pack")
		}
		return 0, failed(err)
	}
	ref := IncomingRefs + req.ChangeID
	if err := f.updateRef(ctx, r.common, "-m", "yugao: fast-forward", "--", ref, req.HeadOID, ""); err != nil {
		return 0, failed(err)
	}
	defer f.updateRef(context.WithoutCancel(ctx), r.common, "-d", "--", ref, req.HeadOID)

	if err := same(); err != nil {
		return 0, err
	}
	if again != nil {
		if err := again(ctx); err != nil {
			return 0, err
		}
	}
	// The base first: were the branch moved and this not, the diff would show the base's
	// commits as the change's own.
	if err := f.forwardTracking(ctx, req.Remote, req.Base, req.BaseOID, true); err != nil {
		return 0, failed(err)
	}
	if !wt.CheckedOut {
		// Checked out since: its files would be left behind.
		if now, err := r.BranchWorktree(ctx, req.Branch); err != nil {
			return 0, err
		} else if now != wt {
			return 0, stop(outbox.FFRunsChanged, "the work tree changed")
		}
		if err := f.updateRef(ctx, r.common, "-m", "yugao: fast-forward", "--", "refs/heads/"+req.Branch, req.HeadOID, req.LocalOID); err != nil {
			return 0, failed(err)
		}
	} else if err := f.moveWorktree(ctx, wt, outbox.FFRequest{
		ChangeID: req.ChangeID, Branch: req.Branch, LocalOID: req.LocalOID, RemoteOID: req.HeadOID, Runs: runs,
	}, nil); err != nil {
		return 0, failed(err)
	}
	// Moved: seen to its end though the caller stopped waiting meanwhile.
	ctx = context.WithoutCancel(ctx)
	// Only what says how far GitHub is known to be: the next fetch or push brings it.
	_ = f.forwardTracking(ctx, req.Remote, req.Branch, req.HeadOID, false)
	if oid, err := r.BranchOID(ctx, req.Branch); err != nil || oid != req.HeadOID {
		return 0, stop(outbox.FFFailed, "the branch did not move to the commit")
	}
	return n, nil
}

// nothingToShow: runs has nothing F would stop at, and nothing set in the repository that
// bears on the connection, used or not (what the user would be shown).
func nothingToShow(runs []outbox.PushRun) error {
	all, worktree := outbox.FFStopped(runs)
	if k := firstOf(all, worktree); k != "" {
		return stop(outbox.FFSettings, k)
	}
	for _, x := range runs {
		if x.InRepo && x.Kind == outbox.RunConfig && !strings.HasPrefix(strings.ToLower(x.Name), "core.sparsecheckout") {
			return stop(outbox.FFNeedsConfirm, x.Name)
		}
	}
	return nil
}

// lfsPlace is the first setting of the repository's own that says where a git-lfs of the
// user's asks for its files (repoKeys); "" when none.
func (s *settings) lfsPlace() string {
	for _, x := range s.list {
		if k := strings.ToLower(x.key); x.inRepo && (k == "remote.lfsdefault" || strings.HasPrefix(k, "remote.") && strings.HasSuffix(k, ".lfsurl")) {
			return x.key
		}
	}
	return ""
}

// trackingRef is the remote-tracking ref of branch and the commit it is at ("" when there
// is none), its file being a plain one of the user's and the ref naming no other (as
// origin/HEAD does): what may be written.
func (r *Repo) trackingRef(ctx context.Context, remote, branch string) (ref, old string, err error) {
	ref = "refs/remotes/" + remote + "/" + branch
	if err := r.plainRefPath(ref); err != nil {
		return "", "", stop(outbox.FFUnsafeWorktree, err.Error())
	}
	if _, err := r.git(ctx, "symbolic-ref", "-q", ref); err == nil {
		return "", "", stop(outbox.FFUnsafeWorktree, "the remote-tracking branch names another ref")
	}
	if old, err = r.revParse(ctx, ref); err != nil {
		old = "" // none (update-ref with "" refuses one that is there)
	}
	return ref, old, nil
}

// forwardTracking moves the remote-tracking ref of branch forward to oid, a commit the
// repository has, compared with what it was; one that has oid already stays. One that is
// not there is made only when missing says so.
func (f *ffRun) forwardTracking(ctx context.Context, remote, branch, oid string, missing bool) error {
	ref, old, err := f.r.trackingRef(ctx, remote, branch)
	if err != nil {
		return err
	}
	if old == "" && !missing {
		return nil
	}
	if old != "" {
		if has, err := f.ancestor(ctx, oid, old); err != nil || has {
			return err
		}
		if on, err := f.ancestor(ctx, old, oid); err != nil {
			return err
		} else if !on {
			return stop(outbox.FFCannotTell, "the remote-tracking branch is not behind GitHub's")
		}
	}
	return f.updateRef(ctx, f.r.common, "--no-deref", "-m", "yugao: follow", "--", ref, oid, old)
}

// fetchHeadAndBase fetches GitHub's head and base branches into the temporary repository
// (refs/incoming/head and /base), which must be req's commits. The gits on that repository
// have no settings and no attributes but git's own from then on.
func (f *ffRun) fetchHeadAndBase(ctx context.Context, req outbox.HeadFollowRequest) error {
	if err := f.prepare(ctx, req.URL, req.Allowed, nil); err != nil {
		return err
	}
	if _, err := f.git(ctx, ffFetchTimeout, f.tmp, "", false, nil, "fetch", "-q", "--no-tags", "--no-recurse-submodules",
		"--no-write-fetch-head", "--no-auto-maintenance", "--", testTarget(f.r.dir, req.URL),
		"+refs/heads/"+req.Branch+":refs/incoming/head", "+refs/heads/"+req.Base+":refs/incoming/base"); err != nil {
		return err
	}
	for ref, want := range map[string]string{"refs/incoming/head": req.HeadOID, "refs/incoming/base": req.BaseOID} {
		in, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-parse", "-q", "--verify", "--end-of-options", ref+"^{commit}")
		if err != nil || strings.TrimSpace(in) != want {
			return stop(outbox.FFRemoteMoved, "")
		}
	}
	empty := filepath.Join(f.root, "nothing")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		return err
	}
	f.setVars(f.tmp, append(onlyUsersConfig(empty), noSystemAttributes...))
	f.noAttrs = empty
	return nil
}

// onlyBaseMerges is how many commits head has that local has not, when going from head by
// the first parents reaches local, in at most MaxFollowMerges steps, by merges of two
// parents only, the second in the history of base, whose tree is what git makes of the two
// (design-follow.md 3.2): who wrote them and what they say is not looked at. Otherwise
// FFDiverged (local is not in head) or FFNotOnlyBase; any other error is of not being able
// to tell.
func (f *ffRun) onlyBaseMerges(ctx context.Context, local, head, base string) (int, error) {
	if on, err := f.ancestor(ctx, local, head); err != nil {
		return 0, err
	} else if !on {
		return 0, stop(outbox.FFDiverged, "")
	}
	at := head
	for step := 0; at != local; step++ {
		if step == outbox.MaxFollowMerges {
			return 0, stop(outbox.FFNotOnlyBase, "")
		}
		tree, parents, err := f.commit(ctx, at)
		if err != nil {
			return 0, err
		}
		if len(parents) != 2 {
			return 0, stop(outbox.FFNotOnlyBase, at)
		}
		if in, err := f.ancestor(ctx, parents[1], base); err != nil {
			return 0, err
		} else if !in {
			return 0, stop(outbox.FFNotOnlyBase, at)
		}
		out, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "-c", "core.attributesFile="+f.noAttrs,
			"merge-tree", "--write-tree", "--no-messages", parents[0], parents[1])
		var ge *gitErr
		if errors.As(err, &ge) && ge.exit == 1 { // the two conflict: someone settled it
			return 0, stop(outbox.FFNotOnlyBase, at)
		} else if err != nil {
			return 0, err
		}
		if made := strings.TrimSpace(out); !validOID(made) {
			return 0, errors.New("git merge-tree said something else than a tree")
		} else if made != tree {
			return 0, stop(outbox.FFNotOnlyBase, at)
		}
		at = parents[0]
	}
	out, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-list", "--count", "--end-of-options", head, "^"+local)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// commit is the tree and the parents commit oid itself says it has.
func (f *ffRun) commit(ctx context.Context, oid string) (tree string, parents []string, err error) {
	out, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "cat-file", "commit", oid)
	if err != nil {
		return "", nil, err
	}
	header, _, _ := strings.Cut(out, "\n\n")
	for _, l := range strings.Split(header, "\n") {
		k, v, _ := strings.Cut(l, " ")
		switch {
		case k == "tree" && tree == "":
			tree = v
		case k == "parent":
			parents = append(parents, v)
		default:
			// tree and parent come first: what is after them is not looked at.
			if !validOID(tree) || slices.ContainsFunc(parents, func(p string) bool { return !validOID(p) }) {
				return "", nil, errors.New("a commit with no tree or parents that can be read")
			}
			return tree, parents, nil
		}
	}
	return "", nil, errors.New("a commit with no author")
}

// untouched: work tree w, whose git directory made here is dir (tree), has nothing of the
// user's that a move with no one asked could be in the way of: no change, no new file (an
// ignored one aside: checkAdded looks at those in the way), and nothing git was told not to
// look at. FFDirty with the number of files, else FFCannotTell.
func (f *ffRun) untouched(ctx context.Context, dir, w string) error {
	st, err := f.git(ctx, ffLocalTimeout, dir, w, true, nil, "-c", "core.checkStat=default", "-c", "core.trustctime=true",
		"status", "--porcelain=v2", "-z", "--untracked-files=normal", "--ignore-submodules=dirty", "--no-renames")
	if err != nil {
		return err
	}
	if n := strings.Count(st, "\x00"); n > 0 {
		return &outbox.FFStop{Reason: outbox.FFDirty, Files: n}
	}
	return f.allLookedAt(ctx, dir, w)
}

// allLookedAt: git status looks at every file of the index that is there: none is marked
// assume-unchanged, none marked skip-worktree is in the work tree, and no submodule is
// checked out (what is changed in one could only be told by running git there, with its own
// settings).
func (f *ffRun) allLookedAt(ctx context.Context, dir, w string) error {
	ctx, cancel := context.WithTimeout(ctx, ffLocalTimeout)
	defer cancel()
	c, err := f.cmd(ctx, dir, w, true, "ls-files", "-s", "-v", "-z")
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	found := ""
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 1<<20)
	sc.Split(func(b []byte, eof bool) (int, []byte, error) {
		if i := bytes.IndexByte(b, 0); i >= 0 {
			return i + 1, b[:i], nil
		}
		if eof && len(b) > 0 {
			return 0, nil, errors.New("git ls-files ended within a name")
		}
		return 0, nil, nil
	})
	for found == "" && sc.Scan() {
		// "<tag> <mode> <oid> <stage>\t<path>"
		head, p, ok := strings.Cut(sc.Text(), "\t")
		if !ok || len(head) < 2 {
			found = "?"
			break
		}
		there := func(name string) bool {
			_, err := os.Lstat(filepath.Join(w, filepath.FromSlash(name)))
			return !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)
		}
		tag := head[0]
		switch {
		case tag >= 'a' && tag <= 'z', tag == 'S' && there(p), strings.HasPrefix(head[1:], " 160000 ") && there(p+"/.git"):
			found = p
		}
	}
	if found != "" {
		cancel()
		_ = c.Wait()
		return stop(outbox.FFCannotTell, found)
	}
	return errors.Join(sc.Err(), c.Wait())
}
