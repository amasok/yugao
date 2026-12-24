package wire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

func setBareOrigin(t *testing.T, repoDir, originURL string) {
	t.Helper()
	if err := exec.Command("git", "-C", repoDir, "remote", "get-url", "origin").Run(); err == nil {
		gitRun(t, repoDir, "remote", "set-url", "origin", originURL)
		return
	}
	gitRun(t, repoDir, "remote", "add", "origin", originURL)
}

func pushPRHead(t *testing.T, originDir string, number int, branch string) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	gitRun(t, "", "clone", "-q", "-b", "main", originDir, other)
	gitRun(t, other, "config", "user.email", "octocat@example.invalid")
	gitRun(t, other, "config", "user.name", "octocat")
	gitRun(t, other, "checkout", "-q", "-b", branch)
	if err := os.WriteFile(filepath.Join(other, "pr.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, other, "add", "pr.go")
	gitRun(t, other, "commit", "-q", "-m", "PR commit")
	gitRun(t, other, "push", "-q", originDir, fmt.Sprintf("HEAD:refs/pull/%d/head", number))
	return strings.TrimSpace(gitRun(t, other, "rev-parse", "HEAD"))
}

// The TUI and the MCP server in a worktree of a registered bare repository: the form P/.git
// through every layer. The other forms' parts are below: the registration's match of their
// worktrees (workspace TestRegisteredBareMatchesItsWorktrees), the fetch of a pull request
// from their worktrees (gitrepo TestFetchPRBareForms), the store and own tree of their
// worktrees (TestOpenBareWorktrees), and the MCP server's get_status and start_review in
// them (mcpserver TestAttackMCPRegisteredBoundaryEndToEnd,
// TestGetStatusReviewsRegisteredBareWorktree). ghq not run with no ghq on PATH, and the
// unregistered clone refused, do not depend on the form: P/.git alone checks them.
func TestMCPRegisteredBareWorktreesAndMatching(t *testing.T) {
	t.Parallel()
	forms := []struct {
		name string
		form int
	}{
		{"P/.git", gitfixture.FormDotGit},
	}

	for _, tc := range forms {
		t.Run(tc.name, func(t *testing.T) {
			setVar(t, "XDG_CONFIG_HOME", t.TempDir())
			setVar(t, "XDG_STATE_HOME", t.TempDir())

			b := gitfixture.NewBare(t, tc.form)
			bareOrigin := filepath.Join(t.TempDir(), "origin.git")
			gitRun(t, "", "init", "-q", "--bare", bareOrigin)
			gitRun(t, b.Main.Dir, "push", "-q", bareOrigin, "main")
			headOID := pushPRHead(t, bareOrigin, 2, "fix")
			const repoURL = "https://github.com/octo/hello.git"
			setBareOrigin(t, b.Common, repoURL)
			gitrepo.RedirectRepoForTests(t, b.Common, repoURL, bareOrigin)
			gitrepo.RedirectRepoForTests(t, b.Feature.Dir, repoURL, bareOrigin)

			fake := fakegithub.New(t)
			pulls := fake.ServePulls("octo", "hello")
			pulls.Add(fakegithub.PR{
				Number: 2, Head: "fix", Base: "main", Title: "Fix bare",
				AuthorID: "U_octo", AuthorLogin: "octo", Cross: true,
			})
			pulls.EditReview(2, func(r *fakegithub.ReviewData) {
				r.HeadOID, r.BaseOID, r.HeadRepo = headOID, b.Main.OID("main"), "octocat/hello"
				r.AuthorAssociation = "CONTRIBUTOR"
				r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
			})
			fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
				Number: 7, Title: "Review bare", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
			})
			clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
				return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
			})

			sTUI, err := Open(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := sTUI.Sync.StartTheirs(ctx, user, "", 2, nil); err != nil {
				t.Fatalf("TUI StartTheirs = %v", err)
			}
			if err := sTUI.Review.Close(ctx, user, "pr:2"); err != nil {
				t.Fatalf("TUI Close = %v", err)
			}
			sTUI.Close()

			reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
			if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
				t.Fatal(err)
			}

			state := filepath.Join(t.TempDir(), "state")
			m, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = state })
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()

			st, err := m.Status.ReadWith(ctx, askReviews)
			if err != nil {
				t.Fatal(err)
			}
			if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || len(st.Reviews.PRs) != 1 || st.Reviews.PRs[0].Number != 7 {
				t.Fatalf("reviews = %+v", st.Reviews)
			}
			if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); err != nil {
				t.Fatalf("StartTheirs = %v", err)
			}

			// GUI-like environment: PATH without ghq (with poison marker) and empty GHQ_ROOT.
			marker := filepath.Join(t.TempDir(), "ghq-called")
			setVar(t, "PATH", gitOnlyPATH(t, marker))
			setVar(t, "GHQ_ROOT", "")
			stateNoGHQ := filepath.Join(t.TempDir(), "state-no-ghq")
			m2, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = stateNoGHQ })
			if err != nil {
				t.Fatal(err)
			}
			defer m2.Close()

			st2, err := m2.Status.ReadWith(ctx, askReviews)
			if err != nil {
				t.Fatal(err)
			}
			if st2.Reviews == nil || st2.Reviews.State != readmodel.ReviewsOK || len(st2.Reviews.PRs) != 1 || st2.Reviews.PRs[0].Number != 7 {
				t.Fatalf("no-ghq reviews = %+v", st2.Reviews)
			}
			if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("ghq was executed: %v", err)
			}

			// An unregistered clone with the same owner/name is refused for both.
			unreg := gitfixture.New(t)
			unreg.Write("a.go", "1\n")
			unreg.Commit("init")
			setBareOrigin(t, unreg.Dir, repoURL)
			gitrepo.RedirectRepoForTests(t, unreg.Dir, repoURL, bareOrigin)
			sUnregTUI, err := Open(ctx, unreg.Dir, WithEnv(tenv(t)), clientOpt)
			if err != nil {
				t.Fatal(err)
			}
			sUnregTUI.Close()

			mUnreg, err := OpenMCP(ctx, unreg.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "s") })
			if err != nil {
				t.Fatal(err)
			}
			defer mUnreg.Close()
			stUnreg, err := mUnreg.Status.ReadWith(ctx, askReviews)
			if err != nil {
				t.Fatal(err)
			}
			if stUnreg.Reviews == nil || stUnreg.Reviews.State != readmodel.ReviewsUnavailable {
				t.Errorf("unregistered clone reviews = %+v, want unavailable", stUnreg.Reviews)
			}
			if _, _, err := mUnreg.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
				t.Errorf("unregistered clone StartTheirs = %v, want %v", err, app.ErrTheirsUnregistered)
			}
		})
	}

	t.Run("two entries sharing one common directory are refused", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		setVar(t, "XDG_STATE_HOME", t.TempDir())

		b := gitfixture.NewBare(t, gitfixture.FormDotGit)
		fake := fakegithub.New(t)
		fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
			Number: 7, Title: "Ask", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})
		sTUI, err := Open(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt)
		if err != nil {
			t.Fatal(err)
		}
		sTUI.Close()

		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Main.Dir}, false); err != nil {
			t.Fatal(err)
		}
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Feature.Dir}, false); err != nil {
			t.Fatal(err)
		}

		m, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "s") })
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()

		st, err := m.Status.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
			t.Errorf("duplicate common dir reviews = %+v, want unavailable", st.Reviews)
		}
		if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
			t.Errorf("duplicate common dir StartTheirs = %v, want %v", err, app.ErrTheirsUnregistered)
		}
	})
}

func TestMCPRegisteredFoldersTOMLFallback(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	setVar(t, "XDG_STATE_HOME", t.TempDir())

	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("init")
	fo, err := workspace.New(xdg.ConfigDir(tenv(t)), filepath.Dir(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: filepath.Base(r.Dir), GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}

	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
		Number: 5, Title: "Fallback", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})

	sTUI, err := Open(ctx, r.Dir, WithEnv(tenv(t)), clientOpt)
	if err != nil {
		t.Fatal(err)
	}
	sTUI.Close()

	m, err := OpenMCP(ctx, r.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "s") })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()

	st, err := m.Status.ReadWith(ctx, askReviews)
	if err != nil {
		t.Fatal(err)
	}
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || len(st.Reviews.PRs) != 1 || st.Reviews.PRs[0].Number != 5 {
		t.Fatalf("reviews = %+v", st.Reviews)
	}
	// Read-only fallback must not write repos.toml.
	if _, err := os.Lstat(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("repos.toml was created during read-only fallback: %v", err)
	}
}

func TestStatusGlobalReviewsLimitAndQueryCounting(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	state := filepath.Join(t.TempDir(), "state")
	setVar(t, "XDG_STATE_HOME", state)

	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	for i := 1; i <= 102; i++ {
		if err := reg.Add(workspace.Entry{GitHub: fmt.Sprintf("octo/repo-%03d", i)}, false); err != nil {
			t.Fatal(err)
		}
	}

	fake := fakegithub.New(t)
	others := fake.ServeOthers("me")
	others.Repo("octo", "repo-001", fakegithub.OtherPR{
		Number: 9, Title: "First", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})

	launch := t.TempDir()
	s, err := OpenStatus(ctx, launch, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state })
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadWith(ctx, askReviews)
	if err != nil {
		t.Fatal(err)
	}
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK || st.Reviews.MoreRepos != 2 {
		t.Fatalf("reviews = %+v, want ok with more_repos=2", st.Reviews)
	}
	queries := len(fake.Queries())
	if queries == 0 || queries >= approvalkey.AgentSyncsPerHour {
		t.Fatalf("unexpected query count = %d", queries)
	}

	// Verify each GraphQL query was counted individually in agent-sync.json.
	syncs := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo())
	remaining := 0
	for range approvalkey.AgentSyncsPerHour + 1 {
		if err := syncs.Take(); err != nil {
			var lim *approvalkey.ErrAgentSyncLimit
			if !errors.As(err, &lim) {
				t.Fatalf("Take err = %v", err)
			}
			break
		}
		remaining++
	}
	if remaining != approvalkey.AgentSyncsPerHour-queries {
		t.Errorf("remaining quota = %d, want %d (queries = %d)", remaining, approvalkey.AgentSyncsPerHour-queries, queries)
	}

	// Once at the 30/hour limit, a fresh status --reviews waits without asking GitHub.
	_ = os.Remove(filepath.Join(state, approvalkey.OthersReadFile))
	s2, err := OpenStatus(ctx, launch, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state })
	if err != nil {
		t.Fatal(err)
	}
	st2, err := s2.ReadWith(ctx, askReviews)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Reviews == nil || st2.Reviews.State != readmodel.ReviewsWait {
		t.Errorf("at limit reviews = %+v, want wait", st2.Reviews)
	}
	if len(fake.Queries()) != queries {
		t.Errorf("GitHub was asked when at hourly limit: %d -> %d", queries, len(fake.Queries()))
	}
}

func TestStatusGlobalRepoFilterAndBareDisplay(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	setVar(t, "XDG_STATE_HOME", t.TempDir())

	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	cloneA := gitfixture.New(t)
	cloneA.Write("a.go", "1\n")
	cloneA.Commit("init")
	cloneB := gitfixture.New(t)
	cloneB.Write("b.go", "1\n")
	cloneB.Commit("init")

	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	for _, e := range []workspace.Entry{
		{GitHub: "octo/bare-repo", Path: b.Dir},
		{GitHub: "octo/missing-repo"},
		{GitHub: "octo/dup", Path: cloneA.Dir},
		{GitHub: "octo/dup", Path: cloneB.Dir},
	} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}

	outside := t.TempDir()
	s, err := OpenStatus(ctx, outside, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode != readmodel.StatusFolder || len(st.Repos) != 4 {
		t.Fatalf("status = %+v", st)
	}
	if !st.Repos[0].Bare || st.Repos[0].Worktrees != 2 {
		t.Errorf("bare repo = %+v, want bare=true worktrees=2", st.Repos[0])
	}
	if st.Repos[1].Status != readmodel.CrossMissing || st.Repos[1].Key != "octo/missing-repo" {
		t.Errorf("missing repo = %+v", st.Repos[1])
	}

	// Filter by explicit key (path for cloneA, owner/name for missing).
	stKey, err := s.ReadWith(ctx, app.StatusAsk{Repo: cloneA.Dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(stKey.Repos) != 1 || stKey.Repos[0].Key != cloneA.Dir {
		t.Errorf("by key = %+v", stKey.Repos)
	}
	stMissing, err := s.ReadWith(ctx, app.StatusAsk{Repo: "octo/missing-repo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(stMissing.Repos) != 1 || stMissing.Repos[0].Key != "octo/missing-repo" {
		t.Errorf("by github key = %+v", stMissing.Repos)
	}

	// Ambiguous name returns ErrStatusRepoAmbiguous.
	if _, err := s.ReadWith(ctx, app.StatusAsk{Repo: "dup"}); !errors.Is(err, app.ErrStatusRepoAmbiguous) {
		t.Errorf("ambiguous --repo err = %v, want %v", err, app.ErrStatusRepoAmbiguous)
	}

	// Unambiguous name still works.
	stBare, err := s.ReadWith(ctx, app.StatusAsk{Repo: "bare-repo"})
	if err != nil {
		t.Fatal(err)
	}
	if len(stBare.Repos) != 1 || !strings.HasSuffix(stBare.Repos[0].Name, "bare-repo") {
		t.Errorf("by unambiguous name = %+v", stBare.Repos)
	}
}
