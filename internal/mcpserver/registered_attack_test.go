package mcpserver

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite"
)

func mcpGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	if dir != "" {
		c.Dir = dir
	}
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func mcpSetOrigin(t *testing.T, dir, url string) {
	t.Helper()
	if err := exec.Command("git", "-C", dir, "remote", "get-url", "origin").Run(); err == nil {
		mcpGit(t, dir, "remote", "set-url", "origin", url)
		return
	}
	mcpGit(t, dir, "remote", "add", "origin", url)
}

func mcpBareSetup(t *testing.T, form int) (*gitfixture.Bare, *fakegithub.Server, wire.Option) {
	t.Helper()
	b := gitfixture.NewBare(t, form)
	bareOrigin := filepath.Join(t.TempDir(), "origin.git")
	mcpGit(t, "", "init", "-q", "--bare", bareOrigin)
	mcpGit(t, b.Main.Dir, "push", "-q", bareOrigin, "main")

	other := filepath.Join(t.TempDir(), "other")
	mcpGit(t, "", "clone", "-q", "-b", "main", bareOrigin, other)
	mcpGit(t, other, "config", "user.email", "octocat@example.invalid")
	mcpGit(t, other, "config", "user.name", "octocat")
	mcpGit(t, other, "checkout", "-q", "-b", "fix")
	if err := os.WriteFile(filepath.Join(other, "pr.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mcpGit(t, other, "add", "pr.go")
	mcpGit(t, other, "commit", "-q", "-m", "PR commit")
	mcpGit(t, other, "push", "-q", bareOrigin, "HEAD:refs/pull/2/head")
	headOID := strings.TrimSpace(mcpGit(t, other, "rev-parse", "HEAD"))

	const repoURL = "https://github.com/octo/hello.git"
	mcpSetOrigin(t, b.Common, repoURL)
	gitrepo.RedirectRepoForTests(t, b.Common, repoURL, bareOrigin)
	gitrepo.RedirectRepoForTests(t, b.Feature.Dir, repoURL, bareOrigin)

	fake := fakegithub.New(t)
	pulls := fake.ServePulls("octo", "hello")
	pulls.Add(fakegithub.PR{
		Number: 2, Head: "fix", Base: "main", Title: "Bare PR",
		AuthorID: "U_octo", AuthorLogin: "octo", Cross: true,
	})
	pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = headOID, b.Main.OID("main"), "octocat/hello"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
	})
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
		Number: 11, Title: "Bare Review", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})

	// Mint approval key via wire.Open (TUI).
	sTUI, err := wire.Open(context.Background(), b.Feature.Dir, clientOpt)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := sTUI.Sync.StartTheirs(context.Background(), "user:tui", "", 2, nil); err != nil {
		t.Fatalf("TUI StartTheirs = %v", err)
	}
	if err := sTUI.Review.Close(context.Background(), "user:tui", "pr:2"); err != nil {
		t.Fatalf("TUI Close = %v", err)
	}
	sTUI.Close()
	return b, fake, clientOpt
}

func connectWireMCP(t *testing.T, dir string, opt wire.Option) *mcp.ClientSession {
	t.Helper()
	s, err := wire.OpenMCP(context.Background(), dir, opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	srv := &Server{Agent: s.Agent(), Status: s.Status, Approval: s.Approval, Version: "test"}
	return connect(t, srv, "claude-code")
}

// TestAttackMCPRegisteredBoundaryEndToEnd exercises get_status {reviews} and
// start_review {pr} through mcpserver tools across unregistered clones, bare worktrees,
// and duplicate-common-dir entries.
func TestAttackMCPRegisteredBoundaryEndToEnd(t *testing.T) {
	t.Run("unregistered clone with matching owner/name is refused for both tools", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Setenv("XDG_STATE_HOME", t.TempDir())

		b, fake, clientOpt := mcpBareSetup(t, gitfixture.FormDotBare)
		reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
			t.Fatal(err)
		}

		// Create an unregistered clone claiming octo/hello in both remote and store repo_meta.
		unreg := gitfixture.New(t)
		unreg.Write("a.go", "1\n")
		unreg.Commit("init")
		mcpSetOrigin(t, unreg.Dir, "https://github.com/octo/hello.git")
		sTUI, err := wire.Open(context.Background(), unreg.Dir, clientOpt)
		if err != nil {
			t.Fatal(err)
		}
		sTUI.Close()
		db, err := sql.Open("sqlite", "file:"+store.Path(filepath.Join(unreg.Dir, ".git"))+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT OR REPLACE INTO repo_meta (id, owner, name, updated_at) VALUES (1, 'octo', 'hello', '2026-12-01T00:00:00Z')`); err != nil {
			db.Close()
			t.Fatal(err)
		}
		db.Close()

		cs := connectWireMCP(t, unreg.Dir, clientOpt)
		before := len(fake.Queries())

		var st readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st)
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
			t.Fatalf("unregistered get_status reviews = %+v, want unavailable", st.Reviews)
		}
		if res := call(t, cs, "start_review", map[string]any{"pr": 2}, nil); !res.IsError {
			t.Fatalf("unregistered start_review {pr} succeeded: %s", text(res))
		}
		if len(fake.Queries()) != before {
			t.Errorf("GitHub queried %d times for unregistered clone", len(fake.Queries())-before)
		}
	})

	t.Run("bare worktree passes when bare registered and fails when unregistered or duplicated", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Setenv("XDG_STATE_HOME", t.TempDir())

		b, fake, clientOpt := mcpBareSetup(t, gitfixture.FormNameGit)

		// Unregistered bare worktree refuses both.
		cs := connectWireMCP(t, b.Feature.Dir, clientOpt)
		before := len(fake.Queries())
		var st0 readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st0)
		if st0.Reviews == nil || st0.Reviews.State != readmodel.ReviewsUnavailable {
			t.Fatalf("unregistered bare reviews = %+v", st0.Reviews)
		}
		if res := call(t, cs, "start_review", map[string]any{"pr": 2}, nil); !res.IsError {
			t.Fatalf("unregistered bare start_review {pr} succeeded: %s", text(res))
		}
		if len(fake.Queries()) != before {
			t.Errorf("GitHub queried on unregistered bare")
		}

		// Register bare root: both get_status {reviews} and start_review {pr} work!
		reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
			t.Fatal(err)
		}
		var st1 readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st1)
		if st1.Reviews == nil || st1.Reviews.State != readmodel.ReviewsOK || len(st1.Reviews.PRs) != 1 || st1.Reviews.PRs[0].Number != 11 {
			t.Fatalf("registered bare reviews = %+v", st1.Reviews)
		}
		var started readmodel.ChangeResult
		mustCall(t, cs, "start_review", map[string]any{"pr": 2}, &started)
		if started.Change.ID == "" {
			t.Fatalf("start_review {pr} empty change: %+v", started)
		}

		// Duplicate common dir via parent symlink while server runs: both refuse!
		linkParent := filepath.Join(t.TempDir(), "link-parent")
		if err := os.Symlink(filepath.Dir(b.Dir), linkParent); err != nil {
			t.Fatal(err)
		}
		dupPath := filepath.Join(linkParent, filepath.Base(b.Dir))
		tomlBody := fmt.Sprintf("version = 1\n[[repo]]\ngithub = \"octo/hello\"\npath = %q\n[[repo]]\ngithub = \"octo/hello\"\npath = %q\n", b.Dir, dupPath)
		if err := os.WriteFile(filepath.Join(xdg.ConfigDir(env.OS()), workspace.ReposFile), []byte(tomlBody), 0o600); err != nil {
			t.Fatal(err)
		}
		// Close pr:2 first so StartTheirs isn't stopped by duplicate existing change.
		qBefore := len(fake.Queries())
		var st2 readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st2)
		if st2.Reviews == nil || st2.Reviews.State != readmodel.ReviewsUnavailable {
			t.Fatalf("duplicated common dir reviews = %+v", st2.Reviews)
		}
		if res := call(t, cs, "start_review", map[string]any{"pr": 3}, nil); !res.IsError {
			t.Fatalf("duplicated common dir start_review {pr} succeeded: %s", text(res))
		}
		if len(fake.Queries()) != qBefore {
			t.Errorf("GitHub queried when common dir duplicated")
		}
	})

	t.Run("get_status description does not leak CLI command names", func(t *testing.T) {
		f := newFixture(t, "claude-code", "1\n")
		res, err := f.cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range res.Tools {
			if tool.Name == "get_status" {
				if !strings.Contains(tool.Description, "登録と取ってくるのは利用者が行います") {
					t.Errorf("missing user registration note: %q", tool.Description)
				}
				if strings.Contains(tool.Description, "yugao repos") {
					t.Errorf("get_status description leaked CLI command: %q", tool.Description)
				}
			}
		}
	})
}

func TestGetStatusReviewsRegisteredBareWorktree(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	b := gitfixture.NewBare(t, gitfixture.FormDotBare)
	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
		Number: 11, Title: "Bare PR", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})

	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}

	s, err := wire.OpenMCP(context.Background(), b.Feature.Dir, clientOpt)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	var st readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"reviews": true}, &st)
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || len(st.Reviews.PRs) != 1 || st.Reviews.PRs[0].Number != 11 {
		t.Fatalf("get_status reviews = %+v", st.Reviews)
	}
}
