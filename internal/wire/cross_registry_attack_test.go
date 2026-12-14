package wire

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on wire/cross.go (openspec/changes/archive/2026-12-14-ghq-anywhere/design.md 1.1–1.3, 2.2):
// - never executes ghq on the cross-repo path (even with a hostile ghq at the front of PATH)
// - disappeared/swapped paths remain unreadable and never re-search ghq
// - duplicate common dirs are refused everywhere
// - folders.toml read-only migration boundaries (symlink, corrupt, >1000 entries, untouched)

func TestAttackCrossNeverRunsGHQ(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ghqRoot := filepath.Join(base, "ghq")
	repoDir := filepath.Join(ghqRoot, "github.com", "octo", "hello")
	mkRepo(t, repoDir)
	gitfixture.At(t, repoDir).Git("worktree", "add", "-q", "-b", "feat/plan", filepath.Join(".worktrees", "plan"), "main")
	bare := gitfixture.NewBare(t, gitfixture.FormDotGit)

	// Hostile ghq at the front of PATH that writes a marker and fails violently.
	marker := filepath.Join(base, "ghq-invoked")
	setVar(t, "PATH", gitOnlyPATH(t, marker))
	setVar(t, "GHQ_ROOT", ghqRoot)

	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "hello", fakegithub.OtherPR{Number: 12, Author: "alice", Title: "Hi", Users: []string{"me"}})

	launch := filepath.Join(base, "launch")
	if err := os.MkdirAll(launch, 0o755); err != nil {
		t.Fatal(err)
	}
	cs, err := OpenCross(ctx, launch, WithEnv(tenv(t)), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))

	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{
		{Key: repoDir, Name: "hello", GitHub: "octo/hello", Path: repoDir},
		{Key: bare.Dir, Name: "infra", GitHub: "octo/infra", Path: bare.Dir},
		{Key: "octo/missing", Name: "missing", GitHub: "octo/missing", Form: app.FormMissing},
	}); err != nil {
		t.Fatal(err)
	}
	if err := cs.Cross.SetWorktrees(ctx, user, ".worktrees"); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Cross.Registration(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _, err := cs.Cross.Rows(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("Rows = %d, %v", len(rows), err)
	}
	_ = cs.Cross.Peek(ctx, repoDir)
	if _, err := cs.Cross.Candidates(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Cross.Others(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Cross.SyncOwn(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.Cross.Planned(ctx); err != nil {
		t.Fatal(err)
	}
	_ = cs.Cross.CheckPlanned(ctx, repoDir, filepath.Join(".worktrees", "plan"), "feat/plan")
	if _, _, err := cs.Repo(repoDir); err != nil {
		t.Fatal(err)
	}
	_ = cs.Stamp(repoDir)
	_ = cs.EnterError("octo/missing", false, errors.New("boom"))
	if err := cs.Cross.Unregister(ctx, user, "octo/missing"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ghq was invoked during cross-repo operations: %v", err)
	}
}

func TestAttackCrossDisappearedPathNotMissingAndNoGHQ(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ghqRoot := filepath.Join(base, "ghq")
	ghqClone := filepath.Join(ghqRoot, "github.com", "octo", "hello")
	mkRepo(t, ghqClone)

	regPath := filepath.Join(base, "work", "hello")
	mkRepo(t, regPath)

	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/hello", Path: regPath}, false); err != nil {
		t.Fatal(err)
	}
	// Replace registered path with a symlink (then delete it) while a clone exists in GHQ_ROOT.
	other := filepath.Join(base, "other")
	mkRepo(t, other)
	if err := os.RemoveAll(regPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, regPath); err != nil {
		t.Fatal(err)
	}

	marker := filepath.Join(base, "ghq-called")
	setVar(t, "PATH", gitOnlyPATH(t, marker))
	setVar(t, "GHQ_ROOT", ghqRoot)

	cs, err := OpenCross(ctx, base, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"symlinked", "removed"} {
		if step == "removed" {
			_ = os.Remove(regPath)
		}
		rows, _, err := cs.Cross.Rows(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%s: Rows = %+v, %v", step, rows, err)
		}
		if rows[0].Status != readmodel.CrossUnreadable {
			t.Errorf("%s: Status = %q, want CrossUnreadable (never CrossMissing)", step, rows[0].Status)
		}
		if _, _, err := cs.Repo(regPath); err == nil {
			t.Errorf("%s: Repo succeeded on swapped/missing path", step)
		}
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("ghq was invoked: %v", err)
	}
}

func TestAttackCrossDuplicateCommonDirRefused(t *testing.T) {
	t.Parallel()
	setVar(t, "XDG_CONFIG_HOME", t.TempDir())
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Create a FormDotBare directory whose .git gitfile points to ./sub.git (which itself is
	// a valid FormNameGit bare repository). Both paths share Common == proj/sub.git.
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

	// Bypass Registry.Add's duplicate guard by writing repos.toml directly.
	tomlBody := fmt.Sprintf("version = 1\n[planned]\nworktrees = \".worktrees\"\n[[repo]]\ngithub = \"octo/bare\"\npath = %q\n[[repo]]\ngithub = \"octo/bare\"\npath = %q\n", proj, subGit)
	if err := os.MkdirAll(xdg.ConfigDir(tenv(t)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte(tomlBody), 0o600); err != nil {
		t.Fatal(err)
	}

	fake := fakegithub.New(t)
	fake.ServeOthers("me")
	cs, err := OpenCross(ctx, base, WithEnv(tenv(t)), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}))

	if err != nil {
		t.Fatal(err)
	}
	rows, reg, err := cs.Cross.Rows(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatalf("Rows = %+v, %v", rows, err)
	}
	for i, r := range rows {
		if !reg.Repos[i].Duplicate {
			t.Errorf("repo[%d] Duplicate=false", i)
		}
		if r.Status != readmodel.CrossUnreadable || !strings.Contains(r.Reason.String(), "同じリポジトリ") {
			t.Errorf("row[%d] = %+v", i, r)
		}
		if _, _, err := cs.Repo(r.Key); err == nil {
			t.Errorf("Repo(%s) succeeded on duplicate entry", r.Key)
		}
		if s := cs.Stamp(r.Key); s != "" {
			t.Errorf("Stamp(%s) = %q, want empty", r.Key, s)
		}
	}
	from := len(fake.Queries())
	if _, err := cs.Cross.Others(ctx); err != nil {
		t.Fatal(err)
	}
	if len(fake.Queries()) != from {
		t.Errorf("Others queried GitHub for duplicate entries: %v", fake.Queries()[from:])
	}
	if _, err := cs.Cross.Planned(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestAttackCrossFoldersTOMLReadOnlyBoundaries(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	launch := filepath.Join(base, "launch")
	if err := os.MkdirAll(launch, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("symlink folders.toml", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		cfgDir := xdg.ConfigDir(tenv(t))
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatal(err)
		}
		victim := filepath.Join(base, "victim.toml")
		victimBody := fmt.Sprintf("version = 1\n[[folder]]\npath = %q\n[[folder.repo]]\nname = \"api\"\ngithub = \"acme/api\"\n", filepath.Join(base, "org"))
		if err := os.WriteFile(victim, []byte(victimBody), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, filepath.Join(cfgDir, workspace.FoldersFile)); err != nil {
			t.Fatal(err)
		}
		cs, err := OpenCross(ctx, launch, WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		rows, reg, err := cs.Cross.Rows(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !reg.FromFolders || len(rows) != 0 || reg.Unmovable.Unusable == "" {
			t.Fatalf("got rows=%d reg=%+v", len(rows), reg)
		}
		if _, err := os.Lstat(filepath.Join(cfgDir, workspace.ReposFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("repos.toml was created: %v", err)
		}
		if got, _ := os.ReadFile(victim); string(got) != victimBody {
			t.Errorf("symlink target changed")
		}
	})

	t.Run("corrupted and oversized folders.toml", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			data []byte
			mode os.FileMode
		}{
			{"invalid toml", []byte("[[folder]\npath = \x1b[31m"), 0o600},
			{"oversized", bytes.Repeat([]byte("#x\n"), (workspace.MaxFile/3)+100), 0o600},
			{"wide mode", []byte("version = 1\n"), 0o666},
		} {
			t.Run(tc.name, func(t *testing.T) {
				setVar(t, "XDG_CONFIG_HOME", t.TempDir())
				cfgDir := xdg.ConfigDir(tenv(t))
				if err := os.MkdirAll(cfgDir, 0o700); err != nil {
					t.Fatal(err)
				}
				fp := filepath.Join(cfgDir, workspace.FoldersFile)
				if err := os.WriteFile(fp, tc.data, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(fp, tc.mode); err != nil {
					t.Fatal(err)
				}
				beforeSum := sha256.Sum256(tc.data)
				cs, err := OpenCross(ctx, launch, WithEnv(tenv(t)))
				if err != nil {
					t.Fatal(err)
				}
				rows, reg, err := cs.Cross.Rows(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if !reg.FromFolders || len(rows) != 0 || reg.Unmovable.Unusable == "" {
					t.Fatalf("got rows=%d reg=%+v", len(rows), reg)
				}
				if _, err := os.Lstat(filepath.Join(cfgDir, workspace.ReposFile)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("repos.toml created: %v", err)
				}
				after, err := os.ReadFile(fp)
				if err != nil {
					t.Fatal(err)
				}
				if sha256.Sum256(after) != beforeSum {
					t.Errorf("folders.toml changed")
				}
			})
		}
	})

	t.Run("over 1000 entries and unmovable counts", func(t *testing.T) {
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		cfgDir := xdg.ConfigDir(tenv(t))
		if err := os.MkdirAll(cfgDir, 0o700); err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		b.WriteString("version = 1\n")
		for i := range 11 {
			fmt.Fprintf(&b, "[[folder]]\npath = %q\n", filepath.Join(base, fmt.Sprintf("f%02d", i)))
			for j := range 100 {
				fmt.Fprintf(&b, "[[folder.repo]]\nname = \"r%03d\"\n", j)
			}
		}
		// One folder with a .git-suffixed GitHub (Bad=1) and one with an unclean path (Bad=1).
		fmt.Fprintf(&b, "[[folder]]\npath = %q\n[[folder.repo]]\nname = \"badgh\"\ngithub = \"acme/x.git\"\n", filepath.Join(base, "extra"))
		fmt.Fprintf(&b, "[[folder]]\npath = %q\n[[folder.repo]]\nname = \"r000\"\n", filepath.Join(base, "f00")+"/.")
		fp := filepath.Join(cfgDir, workspace.FoldersFile)
		if err := os.WriteFile(fp, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		before, _ := os.ReadFile(fp)

		cs, err := OpenCross(ctx, launch, WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		reg, err := cs.Cross.Registration(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !reg.FromFolders || len(reg.Repos) != workspace.MaxRegistry || reg.Unmovable.Over != 100 || reg.Unmovable.Bad == 0 {
			t.Fatalf("repos=%d reg=%+v", len(reg.Repos), reg)
		}
		// Spot-check Peek on first and last loaded entries without triggering 1000x Load().
		for _, r := range []app.RegisteredRepo{reg.Repos[0], reg.Repos[len(reg.Repos)-1]} {
			row := cs.Cross.Peek(ctx, r.RepoKey())
			if row.Status != readmodel.CrossUnreadable {
				t.Errorf("Peek(%s) status = %q, want CrossUnreadable", r.RepoKey(), row.Status)
			}
		}
		if _, err := os.Lstat(filepath.Join(cfgDir, workspace.ReposFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("repos.toml created by read: %v", err)
		}
		// Write without leave refuses via *workspace.UnmovableError and leaves folders.toml untouched.
		var ue *workspace.UnmovableError
		if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{GitHub: "acme/new"}}); !errors.As(err, &ue) {
			t.Errorf("Register = %v, want *workspace.UnmovableError", err)
		}
		if _, err := os.Lstat(filepath.Join(cfgDir, workspace.ReposFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("repos.toml created on refused write: %v", err)
		}
		after, _ := os.ReadFile(fp)
		if !bytes.Equal(before, after) {
			t.Errorf("folders.toml modified")
		}
	})
}
