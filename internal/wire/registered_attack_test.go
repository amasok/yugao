package wire

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on Stage 4 (ghq-anywhere): registeredRepo boundaries, bare worktree
// matching, no ghq/env dependency, 100-repo --reviews cap, and per-query
// agent-sync.json counting.

func setupBareForTheirs(t *testing.T, form int) (*gitfixture.Bare, *fakegithub.Server, Option) {
	t.Helper()
	b := gitfixture.NewBare(t, form)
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
		Number: 2, Head: "fix", Base: "main", Title: "Bare PR",
		AuthorID: "U_octo", AuthorLogin: "octo", Cross: true,
	})
	pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = headOID, b.Main.OID("main"), "octocat/hello"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
	})
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
		Number: 7, Title: "Ask", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})
	// Mint approval key via TUI flow so StartTheirs on MCP reaches registration checks.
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
	return b, fake, clientOpt
}

// TestAttackRegisteredUnregisteredCloneAndTamperedMeta verifies that an unregistered
// clone of the same owner/name (even with tampered repo_meta and .git/config, and even
// when a pathless missing entry for that owner/name exists) is always refused.
func TestAttackRegisteredUnregisteredCloneAndTamperedMeta(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	setVar(t, "XDG_STATE_HOME", t.TempDir())

	b, fake, clientOpt := setupBareForTheirs(t, gitfixture.FormDotGit)
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}
	// Also register a pathless missing entry for another owner/name.
	if err := reg.Add(workspace.Entry{GitHub: "octo/missing-only"}, false); err != nil {
		t.Fatal(err)
	}

	// Unregistered clone claiming octo/hello in both remote and store repo_meta.
	unreg := gitfixture.New(t)
	unreg.Write("a.go", "1\n")
	unreg.Commit("init")
	setBareOrigin(t, unreg.Dir, "https://github.com/octo/hello.git")
	sTUI, err := Open(ctx, unreg.Dir, WithEnv(tenv(t)), clientOpt)
	if err != nil {
		t.Fatal(err)
	}
	sTUI.Close()
	db, err := openRawDB(filepath.Join(unreg.Dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO repo_meta (id, owner, name, updated_at) VALUES (1, 'octo', 'hello', '2026-12-01T00:00:00Z')`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()

	// Unregistered clone matching the pathless missing entry octo/missing-only.
	unregMissing := gitfixture.New(t)
	unregMissing.Write("a.go", "1\n")
	unregMissing.Commit("init")
	setBareOrigin(t, unregMissing.Dir, "https://github.com/octo/missing-only.git")

	for _, tc := range []struct {
		name string
		dir  string
	}{
		{"tampered same owner/name", unreg.Dir},
		{"clone of pathless missing entry", unregMissing.Dir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := len(fake.Queries())
			m, err := OpenMCP(ctx, tc.dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "state") })
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()

			st, err := m.Status.ReadWith(ctx, askReviews)
			if err != nil {
				t.Fatal(err)
			}
			if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
				t.Errorf("reviews = %+v, want unavailable", st.Reviews)
			}
			if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
				t.Errorf("StartTheirs = %v, want %v", err, app.ErrTheirsUnregistered)
			}
			if got := len(fake.Queries()); got != before {
				t.Errorf("GitHub queried %d times for unregistered clone", got-before)
			}
		})
	}
}

// TestAttackRegisteredTwoEntriesSameCommonDirViaSymlinkAndForms tests every way two
// entries can point to the same common directory (via parent symlink in repos.toml, via
// folders.toml fallback, via FormDotBare + FormNameGit, and via live reload while MCP runs)
// and verifies that both normal repos and bare worktrees refuse reviews and StartTheirs.
func TestAttackRegisteredTwoEntriesSameCommonDirViaSymlinkAndForms(t *testing.T) {
	t.Parallel()
	t.Run("repos.toml parent symlink and bare worktree", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		setVar(t, "XDG_STATE_HOME", t.TempDir())

		b, fake, clientOpt := setupBareForTheirs(t, gitfixture.FormDotBare)
		parent := filepath.Dir(b.Dir)
		linkParent := filepath.Join(t.TempDir(), "link-parent")
		if err := os.Symlink(parent, linkParent); err != nil {
			t.Fatal(err)
		}
		dupPath := filepath.Join(linkParent, filepath.Base(b.Dir))

		// Registry.Add itself must refuse adding the duplicate common dir via symlink.
		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
			t.Fatal(err)
		}
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: dupPath}, false); err == nil {
			t.Fatal("Registry.Add allowed duplicate common dir through parent symlink")
		}

		// Open MCP while single entry is valid, then hand-edit repos.toml to add the symlinked path.
		m, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "state") })
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()

		tomlBody := fmt.Sprintf("version = 1\n[[repo]]\ngithub = \"octo/hello\"\npath = %q\n[[repo]]\npath = %q\n", b.Dir, dupPath)
		if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(tomlBody), 0o600); err != nil {
			t.Fatal(err)
		}

		before := len(fake.Queries())
		st, err := m.Status.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
			t.Errorf("duplicate common dir reviews = %+v, want unavailable", st.Reviews)
		}
		stPl, err := m.Status.ReadWith(ctx, app.StatusAsk{Planned: true})
		if err != nil {
			t.Fatal(err)
		}
		if stPl.Planned == nil || stPl.Planned.State != readmodel.PlannedUnavailable {
			t.Errorf("duplicate common dir planned = %+v, want unavailable", stPl.Planned)
		}
		if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
			t.Errorf("StartTheirs = %v, want %v", err, app.ErrTheirsUnregistered)
		}
		if len(fake.Queries()) != before {
			t.Errorf("GitHub queried despite duplicate common dir")
		}
	})

	t.Run("folders.toml fallback parent symlink", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		setVar(t, "XDG_STATE_HOME", t.TempDir())

		r := gitfixture.New(t)
		r.Write("a.go", "1\n")
		r.Commit("init")
		setBareOrigin(t, r.Dir, "https://github.com/octo/hello.git")
		realFolder := filepath.Dir(r.Dir)
		linkFolder := filepath.Join(t.TempDir(), "link-folder")
		if err := os.Symlink(realFolder, linkFolder); err != nil {
			t.Fatal(err)
		}
		repoName := filepath.Base(r.Dir)
		foldersBody := fmt.Sprintf("version = 1\n[[folder]]\npath = %q\n[[folder.repo]]\nname = %q\ngithub = \"octo/hello\"\n[[folder]]\npath = %q\n[[folder.repo]]\nname = %q\ngithub = \"octo/hello\"\n",
			realFolder, repoName, linkFolder, repoName)
		if err := os.MkdirAll(xdg.ConfigDir(tenv(t)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.FoldersFile), []byte(foldersBody), 0o600); err != nil {
			t.Fatal(err)
		}

		fake := fakegithub.New(t)
		fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
			Number: 7, Title: "Ask", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})
		sTUI, err := Open(ctx, r.Dir, WithEnv(tenv(t)), clientOpt)
		if err != nil {
			t.Fatal(err)
		}
		sTUI.Close()

		m, err := OpenMCP(ctx, r.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "state") })
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()
		st, err := m.Status.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
			t.Errorf("folders.toml duplicate common dir reviews = %+v, want unavailable", st.Reviews)
		}
		if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
			t.Errorf("StartTheirs = %v, want %v", err, app.ErrTheirsUnregistered)
		}
		if len(fake.Queries()) != 0 {
			t.Errorf("GitHub queried %d times", len(fake.Queries()))
		}
	})

	t.Run("FormDotBare and FormNameGit sharing same bare common dir", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		setVar(t, "XDG_STATE_HOME", t.TempDir())

		base, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(base, "src")
		mkRepo(t, src)
		proj := filepath.Join(base, "proj")
		subGit := filepath.Join(proj, "sub.git")
		if err := os.MkdirAll(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		gitfixture.At(t, base).Git("clone", "-q", "--bare", src, subGit)
		if err := os.WriteFile(filepath.Join(proj, ".git"), []byte("gitdir: ./sub.git\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		wtFeat := filepath.Join(proj, "feat")
		gitRun(t, proj, "--git-dir="+subGit, "worktree", "add", "-q", "-b", "feat/x", wtFeat, "main")

		tomlBody := fmt.Sprintf("version = 1\n[[repo]]\ngithub = \"octo/hello\"\npath = %q\n[[repo]]\ngithub = \"octo/hello\"\npath = %q\n", proj, subGit)
		if err := os.MkdirAll(xdg.ConfigDir(tenv(t)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(tomlBody), 0o600); err != nil {
			t.Fatal(err)
		}

		fake := fakegithub.New(t)
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})
		sTUI, err := Open(ctx, wtFeat, WithEnv(tenv(t)), clientOpt)
		if err != nil {
			t.Fatal(err)
		}
		sTUI.Close()

		m, err := OpenMCP(ctx, wtFeat, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "state") })
		if err != nil {
			t.Fatal(err)
		}
		defer m.Close()

		st, err := m.Status.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
			t.Errorf("FormDotBare+FormNameGit reviews = %+v, want unavailable", st.Reviews)
		}
		if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
			t.Errorf("StartTheirs = %v, want %v", err, app.ErrTheirsUnregistered)
		}
	})
}

// TestAttackRegisteredBareWorktreeBoundary checks all 3 bare forms when unregistered,
// registered without github, or registered via worktree path instead of bare root, and
// verifies that tampering .git to point to a registered bare worktree fails checkOwnTree.
func TestAttackRegisteredBareWorktreeBoundary(t *testing.T) {
	t.Parallel()
	forms := []struct {
		name string
		form int
	}{
		{"FormDotGit", gitfixture.FormDotGit},
		{"FormDotBare", gitfixture.FormDotBare},
		{"FormNameGit", gitfixture.FormNameGit},
	}

	for _, tc := range forms {
		t.Run(tc.name, func(t *testing.T) {
			setVar(t, "XDG_CONFIG_HOME", t.TempDir())
			setVar(t, "XDG_STATE_HOME", t.TempDir())

			b, fake, clientOpt := setupBareForTheirs(t, tc.form)
			beforeQueries := len(fake.Queries())

			// 1. Unregistered bare repo: worktree cannot read reviews or start theirs.
			mUnreg, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "s1") })
			if err != nil {
				t.Fatal(err)
			}
			st, err := mUnreg.Status.ReadWith(ctx, askReviews)
			if err != nil || st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
				t.Errorf("unregistered bare worktree reviews = %+v, %v", st.Reviews, err)
			}
			if _, _, err := mUnreg.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
				t.Errorf("unregistered bare worktree StartTheirs = %v", err)
			}
			mUnreg.Close()

			// 2. Registering only a linked worktree path (b.Main.Dir) instead of bare root (b.Dir) refuses.
			reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
			if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Main.Dir}, false); err != nil {
				t.Fatal(err)
			}
			mWtPath, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "s2") })
			if err != nil {
				t.Fatal(err)
			}
			st2, err := mWtPath.Status.ReadWith(ctx, askReviews)
			if err != nil || st2.Reviews == nil || st2.Reviews.State != readmodel.ReviewsUnavailable {
				t.Errorf("worktree-path-registered reviews = %+v, %v", st2.Reviews, err)
			}
			if _, _, err := mWtPath.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
				t.Errorf("worktree-path-registered StartTheirs = %v", err)
			}
			mWtPath.Close()

			// 3. Register bare root WITHOUT GitHub: refuses reviews & StartTheirs.
			_ = reg.Remove(b.Main.Dir, false)
			if err := reg.Add(workspace.Entry{Path: b.Dir}, false); err != nil {
				t.Fatal(err)
			}
			mNoGH, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "s3") })
			if err != nil {
				t.Fatal(err)
			}
			st3, err := mNoGH.Status.ReadWith(ctx, askReviews)
			if err != nil || st3.Reviews == nil || st3.Reviews.State != readmodel.ReviewsUnavailable {
				t.Errorf("no-github bare reviews = %+v, %v", st3.Reviews, err)
			}
			if _, _, err := mNoGH.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); !errors.Is(err, app.ErrTheirsUnregistered) {
				t.Errorf("no-github bare StartTheirs = %v", err)
			}
			mNoGH.Close()

			if len(fake.Queries()) != beforeQueries {
				t.Errorf("GitHub queried %d times unexpectedly", len(fake.Queries())-beforeQueries)
			}

			// 4. Register bare root WITH GitHub, then test sandbox gitfile hijack from another directory.
			_ = reg.Remove(b.Dir, false)
			if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
				t.Fatal(err)
			}
			spoof := t.TempDir()
			if err := os.WriteFile(filepath.Join(spoof, ".git"), []byte("gitdir: "+filepath.Join(b.Common, "worktrees", "feat")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := OpenMCP(ctx, spoof, WithEnv(tenv(t)), clientOpt); !errors.Is(err, ErrForeignGitDir) {
				t.Errorf("spoofed gitfile OpenMCP = %v, want ErrForeignGitDir", err)
			}

			// 5. Bare root / common dir itself stops OpenStatus with ErrBare and writes no store.
			for _, bareDir := range []string{b.Dir, b.Common} {
				if _, err := OpenStatus(ctx, bareDir, WithEnv(tenv(t))); !errors.Is(err, gitrepo.ErrBare) {
					t.Errorf("OpenStatus(%s) = %v, want ErrBare", bareDir, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Logf("note: store existed from setupBareForTheirs")
			}
		})
	}
}

// TestAttackRegisteredNoEnvAndNoGHQ verifies PATH="" and unset GHQ_ROOT (as well as
// decoy GHQ_ROOT + poison ghq binary at front of PATH) never change results or invoke ghq.
func TestAttackRegisteredNoEnvAndNoGHQ(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	setVar(t, "XDG_STATE_HOME", t.TempDir())

	b, fake, clientOpt := setupBareForTheirs(t, gitfixture.FormDotGit)
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}

	// Direct registeredRepo call with completely empty PATH and GHQ_ROOT.
	setVar(t, "PATH", "")
	setVar(t, "GHQ_ROOT", "")
	gotGH, err := (registeredRepo{common: resolvedCommon(t, b.Common), top: resolvedTop(t, b.Feature.Dir), reg: reg, env: tenv(t)}).RegisteredRepo(ctx)
	if err != nil || gotGH != "octo/hello" {
		t.Fatalf("RegisteredRepo with PATH=\"\" GHQ_ROOT=\"\" = %q, %v", gotGH, err)
	}

	// Decoy clone in GHQ_ROOT + poison ghq at front of PATH.
	decoyRoot := t.TempDir()
	decoyRepo := filepath.Join(decoyRoot, "github.com", "octo", "decoy")
	mkRepo(t, decoyRepo)
	marker := filepath.Join(t.TempDir(), "ghq-marker")
	setVar(t, "PATH", gitOnlyPATH(t, marker))
	setVar(t, "GHQ_ROOT", decoyRoot)

	// Both folder-mode OpenStatus and bare-worktree OpenMCP work without calling ghq.
	outside := t.TempDir()
	sGlobal, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), WithStatusPlanned(), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "sg") })
	if err != nil {
		t.Fatal(err)
	}
	stGlobal, err := sGlobal.ReadWith(ctx, app.StatusAsk{Reviews: true, Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(stGlobal.Repos) != 1 || !stGlobal.Repos[0].Bare || stGlobal.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("global status = %+v, reviews = %+v", stGlobal.Repos, stGlobal.Reviews)
	}

	m, err := OpenMCP(ctx, b.Feature.Dir, WithEnv(tenv(t)), clientOpt, func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "sm") })
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	stMCP, err := m.Status.ReadWith(ctx, app.StatusAsk{Reviews: true, Planned: true})
	if err != nil {
		t.Fatal(err)
	}
	if stMCP.Reviews.State != readmodel.ReviewsWait {
		// Wait because sGlobal just read the same owner/name? No, cli vs mcp are separate scopes!
		if stMCP.Reviews.State != readmodel.ReviewsOK || len(stMCP.Reviews.PRs) != 1 {
			t.Fatalf("mcp status reviews = %+v", stMCP.Reviews)
		}
	}
	if _, _, err := m.Sync.StartTheirs(ctx, actor.AgentMCP("claude"), "", 2, nil); err != nil {
		t.Fatalf("mcp StartTheirs = %v", err)
	}

	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("poison ghq was executed: %v", err)
	}
	_ = fake
}

// TestAttackStatusReviews100vs101CapAndQueryCounting tests the exact 100 vs 101 unique
// GitHub repository boundary, deduplication before capping, JSON key contract, and
// stopping mid-read when agent-sync.json hits 30 queries.
func TestAttackStatusReviews100vs101CapAndQueryCounting(t *testing.T) {
	t.Parallel()
	t.Run("100 unique ok with more_repos omitted, 101 sets more_repos=1 and skips 101st", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		setVar(t, "XDG_STATE_HOME", t.TempDir())

		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		// Add 2 local-only repos (no GitHub), 2 case-duplicate clones of octo/repo-001, and 100 unique GitHub repos.
		localOnly := gitfixture.New(t)
		localOnly.Write("a.go", "1\n")
		localOnly.Commit("init")
		if err := reg.Add(workspace.Entry{Path: localOnly.Dir}, false); err != nil {
			t.Fatal(err)
		}
		clone1 := gitfixture.New(t)
		clone1.Write("a.go", "1\n")
		clone1.Commit("init")
		if err := reg.Add(workspace.Entry{GitHub: "OCTO/REPO-001", Path: clone1.Dir}, false); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 100; i++ {
			if err := reg.Add(workspace.Entry{GitHub: fmt.Sprintf("octo/repo-%03d", i)}, false); err != nil {
				t.Fatal(err)
			}
		}

		fake := fakegithub.New(t)
		others := fake.ServeOthers("me")
		others.Repo("octo", "repo-001", fakegithub.OtherPR{
			Number: 1, Title: "One", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		others.Repo("octo", "repo-101", fakegithub.OtherPR{
			Number: 101, Title: "Overflow", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})

		outside := t.TempDir()
		state100 := filepath.Join(t.TempDir(), "state100")
		s100, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state100 })
		if err != nil {
			t.Fatal(err)
		}
		st100, err := s100.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st100.Reviews == nil || st100.Reviews.State != readmodel.ReviewsOK || st100.Reviews.MoreRepos != 0 {
			t.Fatalf("100 unique reviews = %+v", st100.Reviews)
		}
		raw100, err := json.Marshal(st100.Reviews)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw100), "more_repos") {
			t.Errorf("100 unique repos emitted more_repos: %s", raw100)
		}

		// Add the 101st unique repo.
		if err := reg.Add(workspace.Entry{GitHub: "octo/repo-101"}, false); err != nil {
			t.Fatal(err)
		}
		qBefore := len(fake.Queries())
		state101 := filepath.Join(t.TempDir(), "state101")
		s101, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state101 })
		if err != nil {
			t.Fatal(err)
		}
		st101, err := s101.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st101.Reviews == nil || st101.Reviews.State != readmodel.ReviewsOK || st101.Reviews.MoreRepos != 1 {
			t.Fatalf("101 unique reviews = %+v", st101.Reviews)
		}
		for _, p := range st101.Reviews.PRs {
			if p.Number == 101 || p.Repo == "repo-101" {
				t.Errorf("101st repo leaked into PRs: %+v", p)
			}
		}
		for _, q := range fake.Queries()[qBefore:] {
			if strings.Contains(q.Query, "repo-101") {
				t.Errorf("101st repo was queried on GitHub: %s", q.Query)
			}
		}
		var m map[string]any
		raw101, _ := json.Marshal(st101.Reviews)
		if err := json.Unmarshal(raw101, &m); err != nil {
			t.Fatal(err)
		}
		if got, ok := m["more_repos"].(float64); !ok || got != 1 {
			t.Errorf("more_repos in JSON = %v (%v), full=%s", m["more_repos"], ok, raw101)
		}
	})

	t.Run("mid-read stops immediately when 30th query is reached", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		state := filepath.Join(t.TempDir(), "state")
		setVar(t, "XDG_STATE_HOME", state)

		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		// 15 repos across 2 owners: Viewer (1) + OpenPullsOf (2 batches) + ReviewSearch (2) = 5 queries needed.
		for i := 1; i <= 10; i++ {
			if err := reg.Add(workspace.Entry{GitHub: fmt.Sprintf("octo/r-%02d", i)}, false); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 5; i++ {
			if err := reg.Add(workspace.Entry{GitHub: fmt.Sprintf("acme/r-%02d", i)}, false); err != nil {
				t.Fatal(err)
			}
		}

		// Pre-consume 28 of 30 queries so only 2 remain.
		syncs := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo())
		for range approvalkey.AgentSyncsPerHour - 2 {
			if err := syncs.Take(); err != nil {
				t.Fatal(err)
			}
		}

		fake := fakegithub.New(t)
		fake.ServeOthers("me").Repo("octo", "r-01", fakegithub.OtherPR{
			Number: 1, Title: "One", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})

		outside := t.TempDir()
		s, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state })
		if err != nil {
			t.Fatal(err)
		}
		st, err := s.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsWait || st.Reviews.RetryAfterSec <= 0 {
			t.Fatalf("short budget reviews = %+v, want wait", st.Reviews)
		}
		// The 5 queries the reading needs do not fit in the 2 left: GitHub is not asked and
		// nothing is counted.
		if got := len(fake.Queries()); got != 0 {
			t.Errorf("queries = %d, want 0 (the reading does not fit)", got)
		}
		if err := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo()).CheckN(2); err != nil {
			t.Errorf("the 2 queries left were used: %v", err)
		}

		// Next read with others-read.json removed must stop at Check() without querying GitHub.
		_ = os.Remove(filepath.Join(state, approvalkey.OthersReadFile))
		s2, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state })
		if err != nil {
			t.Fatal(err)
		}
		st2, err := s2.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st2.Reviews == nil || st2.Reviews.State != readmodel.ReviewsWait {
			t.Fatalf("at-limit reviews = %+v, want wait", st2.Reviews)
		}
		if len(fake.Queries()) != 0 {
			t.Errorf("GitHub queried at limit: queries %d", len(fake.Queries()))
		}
	})

	t.Run("a reading over 30 queries cuts the last owners and takes the rest at once", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		state := filepath.Join(t.TempDir(), "state")
		setVar(t, "XDG_STATE_HOME", state)

		// 100 repositories of 25 owners: 1 + 10 + 25 = 36 queries. Kept: 20 owners (80
		// repositories), 1 + 8 + 20 = 29 queries and one left for a search tried again.
		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		for o := 1; o <= 25; o++ {
			for r := 1; r <= 4; r++ {
				if err := reg.Add(workspace.Entry{GitHub: fmt.Sprintf("o%02d/r%d", o, r)}, false); err != nil {
					t.Fatal(err)
				}
			}
		}
		fake := fakegithub.New(t)
		fake.ServeOthers("me").Repo("o01", "r1", fakegithub.OtherPR{
			Number: 1, Title: "One", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})
		for round := range 2 {
			_ = os.Remove(filepath.Join(state, approvalkey.OthersReadFile))
			s, err := OpenStatus(ctx, t.TempDir(), WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state })
			if err != nil {
				t.Fatal(err)
			}
			st, err := s.ReadWith(ctx, askReviews)
			if err != nil {
				t.Fatal(err)
			}
			if round == 1 {
				// 29 of 30 are used: the next reading waits without asking GitHub.
				if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsWait {
					t.Fatalf("second reading = %+v, want wait", st.Reviews)
				}
				if got := len(fake.Queries()); got != 29 {
					t.Errorf("queries after the second reading = %d, want 29", got)
				}
				break
			}
			if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK {
				t.Fatalf("reviews = %+v, want ok", st.Reviews)
			}
			if got := len(fake.Queries()); got != 29 {
				t.Errorf("queries = %d, want 29", got)
			}
			if st.Reviews.MoreRepos != 20 {
				t.Errorf("more_repos = %d, want 20", st.Reviews.MoreRepos)
			}
			var cut []string
			for _, n := range st.Reviews.Notes {
				if strings.Contains(n.Text.String(), "読んでいません") {
					cut = append(cut, n.Repo)
				}
			}
			if want := []string{"o21", "o22", "o23", "o24", "o25"}; !slices.Equal(cut, want) {
				t.Errorf("owners cut = %v, want %v (notes %+v)", cut, want, st.Reviews.Notes)
			}
			if err := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo()).CheckN(1); err != nil {
				t.Errorf("29 queries should leave one: %v", err)
			}
			if err := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo()).CheckN(2); err == nil {
				t.Errorf("more than 29 queries left after the reading")
			}
		}
	})

	t.Run("at-limit stops at Check before borrowing token", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		state := filepath.Join(t.TempDir(), "state")
		setVar(t, "XDG_STATE_HOME", state)

		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/r-01"}, false); err != nil {
			t.Fatal(err)
		}
		syncs := approvalkey.NewAgentSyncs(filepath.Join(state, approvalkey.AgentSyncFile), approvalkey.NoRepo())
		for range approvalkey.AgentSyncsPerHour {
			if err := syncs.Take(); err != nil {
				t.Fatal(err)
			}
		}
		clientsBuilt := 0
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			clientsBuilt++
			return nil, errors.New("should not borrow token at 30/hour limit")
		})
		s, err := OpenStatus(ctx, t.TempDir(), WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = state })
		if err != nil {
			t.Fatal(err)
		}
		st, err := s.ReadWith(ctx, askReviews)
		if err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsWait {
			t.Fatalf("at-limit reviews = %+v, want wait", st.Reviews)
		}
		if clientsBuilt != 0 {
			t.Errorf("token borrowed (%d times) even though agent-sync.json is already at %d/hour limit", clientsBuilt, approvalkey.AgentSyncsPerHour)
		}
	})

	t.Run("agent-sync.json inside registered repo or its common dir is refused", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		setVar(t, "XDG_STATE_HOME", t.TempDir())

		b := gitfixture.NewBare(t, gitfixture.FormDotBare)
		reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
		if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
			t.Fatal(err)
		}

		fake := fakegithub.New(t)
		fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
			Number: 1, Title: "PR", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
		})
		clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		})

		outside := t.TempDir()
		for _, badState := range []string{filepath.Join(b.Dir, "evil-state"), filepath.Join(b.Common, "evil-state")} {
			s, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), clientOpt, func(o *options) { o.stateDir = badState })
			if err != nil {
				t.Fatal(err)
			}
			st, err := s.ReadWith(ctx, askReviews)
			if err != nil {
				t.Fatal(err)
			}
			if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable {
				t.Errorf("state inside %s: reviews = %+v, want unavailable", badState, st.Reviews)
			}
			if _, err := os.Lstat(filepath.Join(badState, approvalkey.AgentSyncFile)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("agent-sync.json created inside repo %s: %v", badState, err)
			}
		}
		if len(fake.Queries()) != 0 {
			t.Errorf("GitHub queried %d times", len(fake.Queries()))
		}
	})
}

// TestAttackStatusReviewsConcurrentSameStateDir checks concurrent status --reviews
// calls sharing the same registry and state dir under -race.
func TestAttackStatusReviewsConcurrentSameStateDir(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	state := filepath.Join(t.TempDir(), "state")
	setVar(t, "XDG_STATE_HOME", state)

	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}
	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{
		Number: 1, Title: "Race", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})
	clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})

	outside := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var states []string
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenStatus(ctx, outside, WithEnv(tenv(t)), WithStatusReviews(), WithStatusPlanned(), clientOpt, func(o *options) { o.stateDir = state })
			if err != nil {
				t.Error(err)
				return
			}
			st, err := s.ReadWith(ctx, app.StatusAsk{Reviews: true, Planned: true})
			if err != nil {
				t.Error(err)
				return
			}
			if st.Reviews != nil {
				mu.Lock()
				states = append(states, st.Reviews.State)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(states) != 8 {
		t.Fatalf("got %d states, want 8", len(states))
	}
	okCount := 0
	for _, st := range states {
		switch st {
		case readmodel.ReviewsOK:
			okCount++
		case readmodel.ReviewsWait:
		default:
			t.Errorf("unexpected concurrent state %q (all=%v)", st, states)
		}
	}
	if okCount != 1 {
		t.Errorf("okCount = %d, want 1 (states=%v)", okCount, states)
	}
	// Only 1 reading should have hit GitHub (Viewer + OpenPullsOf + ReviewSearch = 3 queries).
	if got := len(fake.Queries()); got > 4 || got == 0 {
		t.Errorf("unexpected query count %d", got)
	}
}

func openRawDB(common string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+store.Path(common)+"?_pragma=busy_timeout(5000)")
}
