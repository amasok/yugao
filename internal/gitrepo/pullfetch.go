package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Fetching another person's pull request (openspec/changes/archive/2026-12-06-review-others design-theirs.md
// 2 章): its code is not trusted, so it is never checked out and nothing of it runs. The
// fetch is the fast-forward's (ADR 0110): in a temporary bare repository outside the
// repository, borrowing the local objects, with no hook and no setting of the repository's
// (one the user confirmed in the TUI is given with -c). The objects reach the local
// repository through index-pack --strict, and only refs/yugao/pr/<n>/head, base and keep/*
// are written, by name. The work tree, the index, HEAD and the branches are not touched.

// prTempPrefix names the temporary folders of a pull request's fetch.
const prTempPrefix = "yugao-pr-"

// PRRefs is where the refs of fetched pull requests are: refs/yugao/pr/<number>/.
const PRRefs = "refs/yugao/pr/"

func prRef(number int, rest string) string { return PRRefs + strconv.Itoa(number) + "/" + rest }

// PRFetchRuns are the settings of git's configuration a pull request's fetch shows and
// compares (those of the fast-forward, read for the common directory).
func (r *Repo) PRFetchRuns(ctx context.Context) ([]outbox.PushRun, error) {
	return r.FastForwardRuns(ctx, outbox.FFWorktree{})
}

func checkPRFetch(req outbox.PRFetchRequest) error {
	if !review.ValidPRNumber(req.Number) || !validOID(req.HeadOID) || !validOID(req.BaseOID) || !validRef(req.BaseRef) {
		return fmt.Errorf("%w: the pull request to fetch", ErrInvalid)
	}
	if !validURL(req.URL) || len(req.Allowed) == 0 {
		return fmt.Errorf("%w: the URL to fetch from", ErrInvalid)
	}
	if _, _, ok := GitHubRepoOf(req.URL); !ok {
		return stop(outbox.FFNotTheRepository, redactURL(req.URL))
	}
	for _, p := range outbox.FFPins(req.Runs) {
		if !outbox.FFPinnable(p) {
			return fmt.Errorf("%w: a setting to pin", ErrInvalid)
		}
	}
	return nil
}

// FetchPR fetches pull request req.Number's head (refs/pull/<n>/head of the base
// repository) and its base branch, which must be req.HeadOID and req.BaseOID, and writes
// refs/yugao/pr/<n>/head and base to them. It stops with an *outbox.FFStop and writes no
// ref when anything is not as expected: GitHub's head or base moved (FFRemoteMoved), more
// than review.MaxPRCommits commits or a pack past review.MaxPRPack (FFTooMany), a setting
// of the repository's that would run a command (FFSettings) or that the connection needs
// and no one confirmed (FFNeedsConfirm), the settings changed after they were confirmed
// (FFRunsChanged), git would fetch from elsewhere (FFNotTheRepository).
func (r *Repo) FetchPR(ctx context.Context, req outbox.PRFetchRequest) error {
	if err := checkPRFetch(req); err != nil {
		return err
	}
	runs, err := r.PRFetchRuns(ctx)
	if err != nil {
		return err
	}
	if all, _ := outbox.FFStopped(runs); all != "" {
		return stop(outbox.FFSettings, all)
	}
	var pins []string
	if req.Confirmed {
		if outbox.PushRunsDigest(runs) != outbox.PushRunsDigest(req.Runs) {
			return stop(outbox.FFRunsChanged, "")
		}
		pins = outbox.FFPins(runs)
	} else if in := outbox.InRepoPins(runs); len(in) > 0 {
		k, _, _ := strings.Cut(in[0], "=")
		return stop(outbox.FFNeedsConfirm, k)
	}
	if err := r.checkStore(); err != nil {
		return stop(outbox.FFUnsafeWorktree, err.Error())
	}
	var pinArgs []string
	for _, p := range pins {
		pinArgs = append(pinArgs, "-c", p)
	}
	f, done, err := r.newTempRun(prTempPrefix)
	if err != nil {
		return err
	}
	defer done()
	if err := f.prepare(ctx, req.URL, req.Allowed, pinArgs); err != nil {
		return failed(err)
	}
	args := append(append([]string{}, pinArgs...), "fetch", "-q", "--no-tags", "--no-recurse-submodules",
		"--no-write-fetch-head", "--no-auto-maintenance", "--", testTarget(f.r.dir, req.URL),
		"+refs/pull/"+strconv.Itoa(req.Number)+"/head:refs/incoming/head", "+refs/heads/"+req.BaseRef+":refs/incoming/base")
	if _, err := f.git(ctx, ffFetchTimeout, f.tmp, "", false, nil, args...); err != nil {
		return failed(err)
	}
	for _, x := range []struct{ ref, want string }{{"refs/incoming/head", req.HeadOID}, {"refs/incoming/base", req.BaseOID}} {
		in, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-parse", "-q", "--verify", "--end-of-options", x.ref+"^{commit}")
		if err != nil || strings.TrimSpace(in) != x.want {
			return stop(outbox.FFRemoteMoved, "")
		}
	}
	n, err := f.git(ctx, ffLocalTimeout, f.tmp, "", true, nil, "rev-list", "--count", "--end-of-options", req.HeadOID, "^"+req.BaseOID)
	if err != nil {
		return failed(err)
	}
	if c, err := strconv.Atoi(strings.TrimSpace(n)); err != nil || c > review.MaxPRCommits {
		return stop(outbox.FFTooMany, strings.TrimSpace(n))
	}
	// Only the objects the local repository does not have (--local leaves out those
	// borrowed from it); the base's history is bounded by the pack's size.
	if err := f.movePack(ctx, req.HeadOID+"\n"+req.BaseOID+"\n", []string{"--local"}, review.MaxPRPack); err != nil {
		if errors.Is(err, errPackTooLarge) {
			return stop(outbox.FFTooMany, "pack")
		}
		return failed(err)
	}
	// The refs' values now are not trusted (a sandbox may have written them): they are
	// written over without checking the old ones.
	for _, x := range []struct{ ref, oid string }{{prRef(req.Number, "head"), req.HeadOID}, {prRef(req.Number, "base"), req.BaseOID}} {
		if err := f.updateRef(ctx, r.common, "-m", "yugao: pull request", "--", x.ref, x.oid); err != nil {
			return failed(err)
		}
	}
	return nil
}

// KeepPRRefs makes refs/yugao/pr/<number>/keep/ hold oids (the commits the threads and the
// reviews point at, design-theirs.md 2.1): a ref of an oid not among them is removed, one of
// an oid the repository does not have is not made.
func (r *Repo) KeepPRRefs(ctx context.Context, number int, oids []string) error {
	if !review.ValidPRNumber(number) {
		return fmt.Errorf("%w: a pull request number", ErrInvalid)
	}
	want := map[string]bool{}
	for _, o := range oids {
		if !validOID(o) {
			return fmt.Errorf("%w: an oid to keep", ErrInvalid)
		}
		want[o] = true
	}
	prefix := prRef(number, "keep/")
	have, err := r.refsUnder(ctx, prefix)
	if err != nil {
		return err
	}
	var del, add []string
	kept := map[string]bool{}
	for _, ref := range have {
		o := strings.TrimPrefix(ref, prefix)
		if !want[o] {
			del = append(del, ref)
			continue
		}
		// A ref of the right name pointing elsewhere (written from a sandbox) is made again.
		if got, err := r.revParse(ctx, ref); err == nil && got == o {
			kept[o] = true
		}
	}
	for o := range want {
		if !kept[o] {
			if ok, err := r.HasCommit(ctx, o); err == nil && ok {
				add = append(add, o)
			}
		}
	}
	if len(del) == 0 && len(add) == 0 {
		return nil
	}
	f, done, err := r.newTempRun(prTempPrefix)
	if err != nil {
		return err
	}
	defer done()
	for _, ref := range del {
		if err := f.updateRef(ctx, r.common, "-d", "--", ref); err != nil {
			return err
		}
	}
	for _, o := range add {
		if err := f.updateRef(ctx, r.common, "-m", "yugao: keep", "--", prefix+o, o); err != nil {
			return err
		}
	}
	return nil
}

// PRRefNumbers are the pull request numbers that have refs under refs/yugao/pr/, each
// once, in the order git lists them.
func (r *Repo) PRRefNumbers(ctx context.Context) ([]int, error) {
	refs, err := r.refsUnder(ctx, PRRefs)
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	var out []int
	for _, ref := range refs {
		n, _, ok := strings.Cut(strings.TrimPrefix(ref, PRRefs), "/")
		if !ok {
			continue
		}
		num, err := strconv.Atoi(n)
		if err != nil || !review.ValidPRNumber(num) || strconv.Itoa(num) != n || seen[num] {
			continue
		}
		seen[num] = true
		out = append(out, num)
	}
	return out, nil
}

// PRRefOIDs are the commits refs/yugao/pr/<number>/head and base point at. It is an error
// when either is missing or does not point at a commit the repository has.
func (r *Repo) PRRefOIDs(ctx context.Context, number int) (head, base string, err error) {
	if !review.ValidPRNumber(number) {
		return "", "", fmt.Errorf("%w: a pull request number", ErrInvalid)
	}
	if head, err = r.revParse(ctx, prRef(number, "head")); err != nil {
		return "", "", err
	}
	if base, err = r.revParse(ctx, prRef(number, "base")); err != nil {
		return "", "", err
	}
	return head, base, nil
}

// DropPRRefs removes every ref under refs/yugao/pr/<number>/ (the change was closed).
func (r *Repo) DropPRRefs(ctx context.Context, number int) error {
	if !review.ValidPRNumber(number) {
		return fmt.Errorf("%w: a pull request number", ErrInvalid)
	}
	refs, err := r.refsUnder(ctx, prRef(number, ""))
	if err != nil || len(refs) == 0 {
		return err
	}
	f, done, err := r.newTempRun(prTempPrefix)
	if err != nil {
		return err
	}
	defer done()
	for _, ref := range refs {
		if err := f.updateRef(ctx, r.common, "-d", "--", ref); err != nil {
			return err
		}
	}
	return nil
}

// refsUnder are the refs under prefix whose names are of a ref's form (one written from a
// sandbox with another form is left alone).
func (r *Repo) refsUnder(ctx context.Context, prefix string) ([]string, error) {
	out, err := r.git(ctx, "for-each-ref", "--format=%(refname)", "--end-of-options", prefix)
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, ref := range strings.Split(out, "\n") {
		if strings.HasPrefix(ref, prefix) && validRef(strings.TrimPrefix(ref, "refs/")) {
			refs = append(refs, ref)
		}
	}
	return refs, nil
}

// MergeBaseOf is the merge-base of commits a and b (both whole oids). When they have no
// common ancestor it is a *review.NoMergeBaseError; a git that failed, as on a commit that is
// not here, is its own error.
func (r *Repo) MergeBaseOf(ctx context.Context, a, b string) (string, error) {
	if !validOID(a) || !validOID(b) {
		return "", fmt.Errorf("%w: an oid", ErrInvalid)
	}
	out, err := r.git(ctx, "merge-base", "--end-of-options", a, b)
	var ge *Error
	if errors.As(err, &ge) && ge.Exit == 1 {
		return "", &review.NoMergeBaseError{Why: i18n.Errorf(tNoCommonAnc)}
	}
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(out)
	if !validOID(oid) {
		return "", i18n.Errorf(tMergeBaseOID)
	}
	return oid, nil
}
