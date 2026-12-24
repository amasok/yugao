//go:build unix

package wire

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/chromeinstall"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
)

// gitHubVar runs TestChromeGitHub: it is the file the result is written to, "ok" or "unknown"
// (GitHub's page could not be opened). scripts/chrome_github.sh sets it.
const gitHubVar = "YUGAO_CHROME_GITHUB"

// The pull request GitHub's page is opened of, merged and so not to change: its lines are in
// github_live.mjs. Its commits are in main's history.
const (
	livePR   = 322
	liveBase = "0c4a3d5cc0efb6a0893c07cd4fe187781004b60e"
	liveHead = "391f3e656d7d2b3507ef06596ce3445aed989d43"
	liveURL  = "https://github.com/amasok/yugao.git"
)

// unknownExit is github_live.mjs's exit code for a page that could not be opened.
const unknownExit = 75

// The extension on GitHub's own page (openspec/changes/archive/2026-12-24-chrome-ask
// design-page.md 5.2), every day (.github/workflows/chrome-github.yml): what `yugao chrome
// install` puts in place, in Chrome for Testing without a sign in, with the real host on a
// store and a repository of the test's own that have the pull request. The commits come from
// the repository the test is in; GitHub is only read, by the browser.
func TestChromeGitHub(t *testing.T) {
	t.Parallel()
	result := os.Getenv(gitHubVar)
	if result == "" {
		t.Skip(gitHubVar + " is not set")
	}

	bare := filepath.Join(t.TempDir(), "remote.git")
	gitRun(t, "", "init", "-q", "--bare", bare)
	here, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// Needs the whole history (fetch-depth: 0).
	gitRun(t, bare, "fetch", "-q", "--no-tags", here, liveBase+":refs/heads/main", liveHead+":refs/pull/322/head")

	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", liveURL)
	gitrepo.RedirectRepoForTests(t, r.Dir, liveURL, bare)
	f := &pubFixture{repo: r, bare: bare, fake: fakegithub.New(t), stateDir: filepath.Join(t.TempDir(), "yugao")}
	f.pulls = f.fake.ServePulls("amasok", "yugao")
	f.pulls.Branches(func(string) bool { return true })
	f.pulls.Commits(func(oid string) bool { return oid == liveBase || oid == liveHead })
	f.pulls.Add(fakegithub.PR{Number: livePR, Head: "fix", Base: "main", Title: "322", AuthorID: "U_octocat", AuthorLogin: "octocat"})
	f.pulls.EditReview(livePR, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = liveHead, liveBase, "amasok/yugao"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 4, 74, 1
	})
	newStore(t, r.Dir)
	f.s = f.open(t)
	c, _, err := f.s.Sync.StartTheirs(ctx, user, "", livePR, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.HeadOID != liveHead {
		t.Fatalf("the change's head = %s", c.HeadOID)
	}
	registerMCP(t, workspace.Entry{GitHub: "amasok/yugao", Path: r.Dir})

	bin := filepath.Join(t.TempDir(), "yugao")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/yugao").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	version, err := exec.Command(bin, "version").Output()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := chromeinstall.NewPlan(chromeinstall.Options{Env: tenv(t), GOOS: runtime.GOOS, Executable: bin, Origin: chromehost.Origin,
		Version: strings.TrimPrefix(strings.TrimSpace(string(version)), "yugao version "),
		Inside:  func(string) bool { return false }, Temporary: func(string) bool { return false }})
	if err != nil {
		t.Fatal(err)
	}
	if home := tget(t, "HOME"); !strings.HasPrefix(plan.JSON, home+"/") {
		t.Fatalf("the JSON goes to %s", plan.JSON)
	}
	if err := plan.Install(); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("node", "../chromeinstall/testdata/browser/github_live.mjs", plan.Extension, plan.Host)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(8*time.Minute, func() { cmd.Process.Kill() })
	defer stop.Stop()
	said := "ok"
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != unknownExit {
			t.Fatalf("GitHub's page is not read as it was: %v", err)
		}
		said = "unknown"
	}
	if err := os.WriteFile(result, []byte(said+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
