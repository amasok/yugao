package gitrepo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// What making a pull request reads of the repository (design.md 3.7 and 7 章): the push
// URL, the remote-tracking base, how far the local base is from it, and the remote
// branch; and what the sender does (a push, the upstream), on the directory yugao started
// in.

// Dir is the directory yugao started in (git runs there for the remote: its worktree's
// configuration applies).
func (r *Repo) Dir() string { return r.dir }

// PushURL is remote's push URL when it is repository owner/name's on github.com (see the
// package function PushURL).
func (r *Repo) PushURL(ctx context.Context, remote, owner, name string) (string, error) {
	return PushURL(ctx, r.env, r.dir, remote, owner, name)
}

// TrackingOID is the commit refs/remotes/<remote>/<branch> points at, and whether there
// is such a ref. remote and branch must be of their form. In a bare repository without
// remote-tracking refs (LocalBase) it is refs/heads/<branch> instead, the base the review
// reads too (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 4.4): such a ref is never moved
// by a fetch (a push's SetUpstream may still leave one behind), so it is not read.
//
// A git that failed is its own error. The ref is looked up by its name, not in git's list:
// on a file system that ignores case the list may have it in the case of another branch's
// folder (CheckBase).
func (r *Repo) TrackingOID(ctx context.Context, remote, branch string) (string, bool, error) {
	if !validRef(remote) || !validRef(branch) {
		return "", false, fmt.Errorf("%w: the remote-tracking branch", ErrInvalid)
	}
	ref := "refs/remotes/" + remote + "/" + branch
	local, err := r.LocalBase(ctx, remote)
	if err != nil {
		return "", false, err
	}
	if local {
		ref = "refs/heads/" + branch
	}
	oid, err := r.revParse(ctx, ref)
	if noRef(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return oid, true, nil
}

// Ahead is how many commits refs/heads/<branch> has that oid has not (ahead) and oid has
// that it has not (behind). ok is false when there is no local branch of that name.
func (r *Repo) Ahead(ctx context.Context, branch, oid string) (ahead, behind int, ok bool, err error) {
	if !validRef(branch) || !review.ValidOID(oid) {
		return 0, 0, false, fmt.Errorf("%w: the branches to compare", ErrInvalid)
	}
	local, err := r.revParse(ctx, "refs/heads/"+branch)
	if noRef(err) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	out, err := r.git(ctx, "rev-list", "--left-right", "--count", "--end-of-options", local+"..."+oid)
	if err != nil {
		return 0, 0, false, err
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false, fmt.Errorf("git rev-list printed %q", clip(out))
	}
	if ahead, err = strconv.Atoi(f[0]); err != nil {
		return 0, 0, false, err
	}
	if behind, err = strconv.Atoi(f[1]); err != nil {
		return 0, 0, false, err
	}
	return ahead, behind, true, nil
}

// LsRemote is the commit branch points at on the remote at url (see the package function).
func (r *Repo) LsRemote(ctx context.Context, url, branch string) (string, bool, error) {
	return LsRemote(ctx, r.env, r.dir, url, branch)
}

// Push sends commit oid to branch at url, never forced (see the package function). Only
// the sender (internal/ghsync) calls it, for an approved operation (archtest).
func (r *Repo) Push(ctx context.Context, url, oid, branch string, pins ...string) error {
	return Push(ctx, r.env, r.dir, url, oid, branch, pins...)
}

// SetUpstream makes branch track remote's (see the package function).
func (r *Repo) SetUpstream(ctx context.Context, remote, branch, oid string, pins ...string) error {
	return SetUpstream(ctx, r.env, r.dir, remote, branch, oid, pins...)
}

// The tests of other packages push to a bare repository in a temporary folder while the
// repository's remote is a github.com URL (what PushURL accepts): RedirectForTests makes
// LsRemote and Push use the folder for that URL. Outside a test binary it panics, so a
// build of yugao never sends anywhere but where the URL says.
var (
	testMu      sync.Mutex
	testRemotes = map[string]string{}
	// testRepoRemotes are RedirectRepoForTests's: by the repository's folder (its real
	// path) and the URL.
	testRepoRemotes = map[[2]string]string{}
)

// RedirectRepoForTests is RedirectForTests for the repository in folder repo only, so that
// tests running at once, each with a repository of its own, may each send the same URL to
// a folder of their own. While one is set, a repository with none for the URL is sent to
// a folder that is not there, never to the URL.
func RedirectRepoForTests(tb testing.TB, repo, url, dir string) {
	if !testing.Testing() {
		panic("gitrepo: RedirectRepoForTests outside the tests")
	}
	tb.Helper()
	key := [2]string{realDir(repo), url}
	testMu.Lock()
	testRepoRemotes[key] = dir
	testMu.Unlock()
	tb.Cleanup(func() {
		testMu.Lock()
		delete(testRepoRemotes, key)
		testMu.Unlock()
	})
}

func realDir(d string) string {
	if a, err := filepath.Abs(d); err == nil {
		d = a
	}
	if r, err := filepath.EvalSymlinks(d); err == nil {
		return r
	}
	return filepath.Clean(d)
}

// RedirectForTests makes git use folder dir for remote URL url until the test ends.
func RedirectForTests(tb testing.TB, url, dir string) {
	if !testing.Testing() {
		panic("gitrepo: RedirectForTests outside the tests")
	}
	tb.Helper()
	testMu.Lock()
	testRemotes[url] = dir
	testMu.Unlock()
	tb.Cleanup(func() {
		testMu.Lock()
		delete(testRemotes, url)
		testMu.Unlock()
	})
}

// testTarget is where git goes for url from the repository in folder repo: the folder a
// test put for it, else url.
func testTarget(repo, url string) string {
	testMu.Lock()
	defer testMu.Unlock()
	if len(testRepoRemotes) > 0 {
		if repo != "" {
			if dir, ok := testRepoRemotes[[2]string{realDir(repo), url}]; ok {
				return dir
			}
		}
		if _, ok := testRemotes[url]; !ok {
			for k := range testRepoRemotes {
				if k[1] == url {
					// Another test's: never the URL itself.
					return filepath.Join(os.TempDir(), "yugao-no-redirect-for-this-repository")
				}
			}
		}
	}
	if dir, ok := testRemotes[url]; ok {
		return dir
	}
	return url
}

// redirecting says whether a test sends a URL of the repository in folder repo to a
// folder: a RedirectForTests (any repository's; the tests that use it run alone), or a
// RedirectRepoForTests for repo's real path (not another repository's, so that tests
// running at once do not widen each other's git).
func redirecting(repo string) bool {
	testMu.Lock()
	defer testMu.Unlock()
	if len(testRemotes) > 0 {
		return true
	}
	if len(testRepoRemotes) == 0 || repo == "" {
		return false
	}
	real := realDir(repo)
	for k := range testRepoRemotes {
		if k[0] == real {
			return true
		}
	}
	return false
}
