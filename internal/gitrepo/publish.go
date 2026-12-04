package gitrepo

import (
	"context"
	"fmt"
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
	return PushURL(ctx, r.dir, remote, owner, name)
}

// TrackingOID is the commit refs/remotes/<remote>/<branch> points at, and whether there
// is such a ref. remote and branch must be of their form.
func (r *Repo) TrackingOID(ctx context.Context, remote, branch string) (string, bool, error) {
	if !validRef(remote) || !validRef(branch) {
		return "", false, fmt.Errorf("%w: the remote-tracking branch", ErrInvalid)
	}
	oid, err := r.revParse(ctx, "refs/remotes/"+remote+"/"+branch)
	if err != nil {
		return "", false, nil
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
	if err != nil {
		return 0, 0, false, nil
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
	return LsRemote(ctx, r.dir, url, branch)
}

// Push sends commit oid to branch at url, never forced (see the package function). Only
// the sender (internal/ghsync) calls it, for an approved operation (archtest).
func (r *Repo) Push(ctx context.Context, url, oid, branch string, pins ...string) error {
	return Push(ctx, r.dir, url, oid, branch, pins...)
}

// SetUpstream makes branch track remote's (see the package function).
func (r *Repo) SetUpstream(ctx context.Context, remote, branch, oid string, pins ...string) error {
	return SetUpstream(ctx, r.dir, remote, branch, oid, pins...)
}

// The tests of other packages push to a bare repository in a temporary folder while the
// repository's remote is a github.com URL (what PushURL accepts): RedirectForTests makes
// LsRemote and Push use the folder for that URL. Outside a test binary it panics, so a
// build of yugao never sends anywhere but where the URL says.
var (
	testMu      sync.Mutex
	testRemotes = map[string]string{}
)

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

// testTarget is where git goes for url: the folder a test put for it, else url.
func testTarget(url string) string {
	testMu.Lock()
	defer testMu.Unlock()
	if dir, ok := testRemotes[url]; ok {
		return dir
	}
	return url
}

func redirecting() bool {
	testMu.Lock()
	defer testMu.Unlock()
	return len(testRemotes) > 0
}
