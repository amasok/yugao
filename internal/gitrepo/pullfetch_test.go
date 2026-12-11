package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// prFixture is a local repository work (main checked out) and GitHub's repository gh (a
// bare one ffURL leads to) whose main is one commit ahead, with pull request 7's head at
// head (two commits on main adding pr.txt) in refs/pull/7/head.
type prFixture struct {
	root, work, gh string
	base, head     string
	repo           *Repo
}

func newPR(t *testing.T) *prFixture {
	t.Helper()
	isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// A temporary folder of the test's own: assertNoTemp then sees only what this test's
	// FetchPR left, not the yugao-pr- folders of the other test binaries go test ./... runs
	// at the same time in the shared $TMPDIR (internal/wire fetches pull requests too).
	tmp := filepath.Join(root, "tmp")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	f := &prFixture{root: root, work: filepath.Join(root, "work"), gh: filepath.Join(root, "gh.git")}
	gitIn(t, root, "init", "-q", f.work)
	gitIn(t, root, "init", "-q", "--bare", f.gh)
	writeFile(t, filepath.Join(f.work, "a.txt"), "a\n")
	gitIn(t, f.work, "add", "a.txt")
	commit(t, f.work, "first")
	gitIn(t, f.work, "push", "-q", f.gh, "main")
	other := filepath.Join(root, "other")
	gitIn(t, root, "clone", "-q", f.gh, other)
	writeFile(t, filepath.Join(other, "b.txt"), "b\n")
	gitIn(t, other, "add", "b.txt")
	f.base = commit(t, other, "base moved")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, other, "switch", "-q", "-c", "fix")
	writeFile(t, filepath.Join(other, "pr.txt"), "pr\n")
	gitIn(t, other, "add", "pr.txt")
	commit(t, other, "one")
	f.head = commit(t, other, "two")
	gitIn(t, other, "push", "-q", "origin", "fix:refs/pull/7/head")
	RedirectForTests(t, ffURL, f.gh)
	f.repo, err = Open(context.Background(), osEnv, f.work)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *prFixture) req() outbox.PRFetchRequest {
	return outbox.PRFetchRequest{Number: 7, URL: ffURL, Allowed: ffAllowed, HeadOID: f.head, BaseOID: f.base, BaseRef: "main"}
}

// state is what fetching must not change: HEAD, the branches, the index and the work tree.
func (f *prFixture) state(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{gitIn(t, f.work, "symbolic-ref", "HEAD"), gitIn(t, f.work, "rev-parse", "HEAD"),
		gitIn(t, f.work, "for-each-ref", "refs/heads/", "refs/tags/", "refs/remotes/"), gitIn(t, f.work, "ls-files", "-s"),
		gitIn(t, f.work, "status", "--porcelain", "--ignored")}, "\n")
}

func TestFetchPRWritesOnlyItsRefs(t *testing.T) {
	f := newPR(t)
	before := f.state(t)
	if err := f.repo.FetchPR(context.Background(), f.req()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", "refs/yugao/pr/7/head"); got != f.head {
		t.Errorf("head ref = %s", got)
	}
	if got := gitIn(t, f.work, "rev-parse", "refs/yugao/pr/7/base"); got != f.base {
		t.Errorf("base ref = %s", got)
	}
	if after := f.state(t); after != before {
		t.Errorf("the repository changed:\n%s\n---\n%s", before, after)
	}
	if _, err := os.Stat(filepath.Join(f.work, "pr.txt")); err == nil {
		t.Error("the pull request's file was written to the work tree")
	}
	mb, err := f.repo.MergeBaseOf(context.Background(), f.base, f.head)
	if err != nil || mb != f.base {
		t.Errorf("merge-base = %s, %v", mb, err)
	}
	// A second fetch writes the refs over whatever they were.
	gitIn(t, f.work, "update-ref", "refs/yugao/pr/7/head", gitIn(t, f.work, "rev-parse", "HEAD"))
	if err := f.repo.FetchPR(context.Background(), f.req()); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "rev-parse", "refs/yugao/pr/7/head"); got != f.head {
		t.Errorf("head ref = %s", got)
	}
}

// The repository's hooks and settings (written from a sandbox) do not run, and none of the
// repository's settings reaches the fetch.
func TestAttackFetchPRRunsNothingOfTheRepository(t *testing.T) {
	f := newPR(t)
	marker := filepath.Join(f.root, "ran")
	touch := "touch " + marker + " #"
	gitIn(t, f.work, "config", "core.fsmonitor", touch)
	gitIn(t, f.work, "config", "remote.origin.url", ffURL)
	gitIn(t, f.work, "config", "remote.origin.uploadpack", touch)
	gitIn(t, f.work, "config", "credential.helper", "!"+touch)
	gitIn(t, f.work, "config", "core.alternateRefsCommand", touch)
	gitIn(t, f.work, "config", "core.gitProxy", touch)
	gitIn(t, f.work, "config", "url.ssh://evil/x.insteadOf", "https://github.com/")
	gitIn(t, f.work, "config", "filter.x.smudge", touch)
	gitIn(t, f.work, "config", "filter.x.process", touch)
	writeFile(t, filepath.Join(f.work, ".gitattributes"), "* filter=x diff=x\n")
	gitIn(t, f.work, "config", "diff.x.textconv", touch)
	for _, h := range []string{"post-checkout", "reference-transaction", "pre-auto-gc", "post-index-change", "fsmonitor-watchman"} {
		hook(t, filepath.Join(f.work, ".git"), h, "touch "+marker)
	}
	if err := f.repo.FetchPR(context.Background(), f.req()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command of the repository ran")
	}
	if got := gitIn(t, f.work, "rev-parse", "refs/yugao/pr/7/head"); got != f.head {
		t.Errorf("head ref = %s", got)
	}
}

// A setting the connection needs, set in the repository, is not used without the user's
// confirmation; with it, it is, as confirmed.
func TestFetchPRNeedsConfirmationForTheRepositorysSettings(t *testing.T) {
	f := newPR(t)
	marker := filepath.Join(f.root, "ran")
	gitIn(t, f.work, "config", "core.sshCommand", "touch "+marker+" #")
	err := f.repo.FetchPR(context.Background(), f.req())
	var s *outbox.FFStop
	if !errors.As(err, &s) || s.Reason != outbox.FFNeedsConfirm || s.Detail != "core.sshcommand" {
		t.Fatalf("err = %v", err)
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
	runs, err := f.repo.PRFetchRuns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	req := f.req()
	req.Confirmed, req.Runs = true, runs
	// The settings changed after the confirmation.
	gitIn(t, f.work, "config", "core.sshCommand", "other")
	if err := f.repo.FetchPR(context.Background(), req); !errors.As(err, &s) || s.Reason != outbox.FFRunsChanged {
		t.Fatalf("changed settings: %v", err)
	}
	gitIn(t, f.work, "config", "core.sshCommand", "touch "+marker+" #")
	if err := f.repo.FetchPR(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	// hook.* in the repository stops it, confirmed or not.
	gitIn(t, f.work, "config", "hook.x.command", "touch "+marker)
	if err := f.repo.FetchPR(context.Background(), f.req()); !errors.As(err, &s) || s.Reason != outbox.FFSettings {
		t.Fatalf("hook.*: %v", err)
	}
}

// GitHub's head or base moved after the reading: no ref is written.
func TestFetchPRRefusesAMovedHead(t *testing.T) {
	f := newPR(t)
	for _, r := range []outbox.PRFetchRequest{
		func() outbox.PRFetchRequest { r := f.req(); r.HeadOID = f.base; return r }(),
		func() outbox.PRFetchRequest { r := f.req(); r.BaseOID = f.head; return r }(),
	} {
		err := f.repo.FetchPR(context.Background(), r)
		var s *outbox.FFStop
		if !errors.As(err, &s) || s.Reason != outbox.FFRemoteMoved {
			t.Errorf("err = %v", err)
		}
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
}

// A pull request of more than review.MaxPRCommits commits is refused.
func TestFetchPRRefusesTooManyCommits(t *testing.T) {
	f := newPR(t)
	var b strings.Builder
	fmt.Fprintf(&b, "reset refs/heads/big\nfrom %s\n", f.base)
	for i := range 1001 {
		fmt.Fprintf(&b, "commit refs/heads/big\ncommitter t <t@example.com> %d +0000\ndata 1\n%d\n", 1700000000+i, i%10)
	}
	c := exec.Command("git", "-C", f.gh, "fast-import", "--quiet")
	c.Stdin = strings.NewReader(b.String())
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("fast-import: %v\n%s", err, out)
	}
	big := gitIn(t, f.gh, "rev-parse", "refs/heads/big")
	gitIn(t, f.gh, "update-ref", "refs/pull/7/head", big)
	r := f.req()
	r.HeadOID = big
	err := f.repo.FetchPR(context.Background(), r)
	var s *outbox.FFStop
	if !errors.As(err, &s) || s.Reason != outbox.FFTooMany {
		t.Fatalf("err = %v", err)
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
}

// Values of no form are refused before git runs.
func TestFetchPRRefusesValuesOfNoForm(t *testing.T) {
	f := newPR(t)
	for name, edit := range map[string]func(*outbox.PRFetchRequest){
		"number 0":        func(r *outbox.PRFetchRequest) { r.Number = 0 },
		"base option":     func(r *outbox.PRFetchRequest) { r.BaseRef = "--upload-pack=x" },
		"base refspec":    func(r *outbox.PRFetchRequest) { r.BaseRef = "main:refs/heads/main" },
		"base dotdot":     func(r *outbox.PRFetchRequest) { r.BaseRef = "a/../b" },
		"base control":    func(r *outbox.PRFetchRequest) { r.BaseRef = "ma\x1bin" },
		"head not an oid": func(r *outbox.PRFetchRequest) { r.HeadOID = "HEAD" },
		"url ext":         func(r *outbox.PRFetchRequest) { r.URL = "ext::sh -c touch% /tmp/x" },
	} {
		r := f.req()
		edit(&r)
		if err := f.repo.FetchPR(context.Background(), r); err == nil {
			t.Errorf("%s: fetched", name)
		}
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
}

// keep/ holds the oids asked for (one of an oid the repository lacks is not made); Drop
// removes everything of the pull request.
func TestKeepAndDropPRRefs(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	if err := f.repo.FetchPR(ctx, f.req()); err != nil {
		t.Fatal(err)
	}
	first := gitIn(t, f.work, "rev-parse", "HEAD")
	missing := strings.Repeat("e", 40)
	if err := f.repo.KeepPRRefs(ctx, 7, []string{first, f.head, missing}); err != nil {
		t.Fatal(err)
	}
	got := gitIn(t, f.work, "for-each-ref", "--format=%(refname)", PRRefs+"7/keep/")
	if got != PRRefs+"7/keep/"+first+"\n"+PRRefs+"7/keep/"+f.head && got != PRRefs+"7/keep/"+f.head+"\n"+PRRefs+"7/keep/"+first {
		t.Errorf("keep = %q", got)
	}
	// One pointing elsewhere is made again; one no longer wanted goes.
	gitIn(t, f.work, "update-ref", PRRefs+"7/keep/"+f.head, first)
	if err := f.repo.KeepPRRefs(ctx, 7, []string{f.head}); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, f.work, "for-each-ref", "--format=%(refname) %(objectname)", PRRefs+"7/keep/"); got != PRRefs+"7/keep/"+f.head+" "+f.head {
		t.Errorf("keep = %q", got)
	}
	if err := f.repo.DropPRRefs(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if out := gitIn(t, f.work, "for-each-ref", PRRefs); out != "" {
		t.Errorf("refs = %s", out)
	}
}

// PRRefNumbers lists each pull request with refs once, and not names that are not one.
func TestPRRefNumbers(t *testing.T) {
	f := newPR(t)
	ctx := context.Background()
	if err := f.repo.FetchPR(ctx, f.req()); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"12/head", "12/keep/" + f.head, "007/head", "x/head", "0/head", "loose"} {
		gitIn(t, f.work, "update-ref", PRRefs+ref, f.head)
	}
	got, err := f.repo.PRRefNumbers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(got) != "[12 7]" {
		t.Errorf("numbers = %v, want [12 7]", got)
	}
}
