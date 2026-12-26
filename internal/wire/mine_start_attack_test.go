package wire

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
)

// Attack tests for starting from the viewer's own pull request in wire
// (openspec/changes/archive/2026-12-10-cross-organize design-read.md 6 & 8): CheckStart failure before
// store creation (including non-default bases), symlink/version tampering, remote vs
// repo_meta spoofing, malicious GitHub responses, and boundary link states.

func mineAttackClient(fake *fakegithub.Server) Option {
	return WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})
}

func assertNoYugaoDir(t *testing.T, repoDir string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(repoDir, ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s/.git/yugao exists unexpectedly: %v", repoDir, err)
	}
}

func mineAttackExecSQL(t *testing.T, dbPath, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// When a repository has no store yet (create), every CheckStart / git failure — including
// explicit non-default bases that are absent, ahead of head, unrelated, or invalid — must
// refuse without creating .git/yugao.
func TestAttackOpenMineFailureNeverCreatesYugaoDir(t *testing.T) {
	t.Parallel()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	webDir := filepath.Join(folder, "web")
	mkRepo(t, webDir)
	wg := gitfixture.At(t, webDir)
	wg.Git("remote", "add", "origin", "https://github.com/octo/web.git")
	// Branch feat/on-main has commits over main, so CheckStart(head, "") would pass,
	// whereas develop is ahead of main/feat/on-main so CheckStart(head, "develop") fails.
	wg.Feature("feat/on-main", "f.go", "package f\n")
	wg.Git("checkout", "-q", "main")
	wg.Git("checkout", "-q", "-b", "develop", "feat/on-main")
	wg.Write("dev.go", "package dev\n")
	wg.Commit("develop ahead of feat/on-main")
	wg.Git("checkout", "-q", "main")

	// Orphan branch with no common ancestor with feat/on-main.
	wg.Git("checkout", "-q", "--orphan", "orphan-base")
	wg.Write("orphan.txt", "orphan\n")
	wg.Commit("orphan")
	wg.Git("checkout", "-q", "main")

	// Second storeless repo with no remote (local main + feat/x only; missing develop base).
	noremDir := filepath.Join(folder, "noremote")
	mkRepo(t, noremDir)
	gitfixture.At(t, noremDir).Feature("feat/x", "x.go", "package x\n")

	// Third directory whose .git is a symlink to another repo's .git.
	symDir := filepath.Join(folder, "symrepo")
	if err := os.MkdirAll(symDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(webDir, ".git"), filepath.Join(symDir, ".git")); err != nil {
		t.Fatal(err)
	}

	fo := registration(t, folder)
	if err := fo.Add([]workspace.Repo{
		{Name: "web", GitHub: "octo/web"},
		{Name: "noremote", GitHub: "octo/noremote"},
	}); err != nil {
		t.Fatal(err)
	}
	fake := fakegithub.New(t)
	cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), mineAttackClient(fake))
	if err != nil {
		t.Fatal(err)
	}

	// Sanity: feat/on-main IS valid against default branch main (no store created yet here).
	webRepo, err := gitrepo.Open(ctx, tenv(t), webDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.CheckStart(ctx, webRepo, "feat/on-main", "", false); err != nil {
		t.Fatalf("sanity CheckStart against default branch failed: %v", err)
	}
	assertNoYugaoDir(t, webDir)

	cases := []struct {
		name  string
		repo  string
		head  string
		base  string
		check string
	}{
		{"missing non-default base", webDir, "feat/on-main", "missing-base", ""},
		{"non-default base ahead of head", webDir, "feat/on-main", "develop", ""},
		{"unrelated orphan non-default base", webDir, "feat/on-main", "orphan-base", ""},
		{"head equals main", webDir, "main", "main", ""},
		{"head equals non-default base", webDir, "develop", "develop", ""},
		{"case-mismatched local head", webDir, "Feat/On-Main", "main", "手元に"},
		{"invalid head dash", webDir, "-bad", "main", ""},
		{"invalid head refs prefix", webDir, "refs/heads/feat/on-main", "main", ""},
		{"invalid head newline", webDir, "feat/on-main\n", "main", ""},
		{"invalid base dash", webDir, "feat/on-main", "-develop", ""},
		{"invalid base dotdot", webDir, "feat/on-main", "a..b", ""},
		{"empty head", webDir, "", "main", ""},
		{"no remote and missing base", noremDir, "feat/x", "develop", ""},
		{"traversal repo name", "../web", "feat/on-main", "main", ""},
		{"unregistered repo", "symrepo", "feat/on-main", "main", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := cs.OpenMine(ctx, tc.repo, 41, tc.head, tc.base, mineAttackClient(fake))
			if err == nil {
				s.Close()
				t.Fatalf("OpenMine unexpectedly succeeded for %+v", tc)
			}
			if tc.check != "" {
				if msg := cs.MineError(tc.repo, err); !strings.Contains(msg, tc.check) {
					t.Errorf("MineError = %q, want %q", msg, tc.check)
				}
			}
			assertNoYugaoDir(t, webDir)
			assertNoYugaoDir(t, noremDir)
		})
	}
	if got := len(fake.Queries()); got != 0 {
		t.Errorf("GitHub queried %d times on OpenMine failures", got)
	}
}

// After confirmation saw no data, putting a symlink at .git/yugao or a newer/older store
// there must fail with ErrNotNew without opening, migrating, or touching the link target.
func TestAttackOpenMineSymlinkAndVersionTamperingAfterConfirm(t *testing.T) {
	t.Parallel()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	webDir := filepath.Join(folder, "web")
	mkRepo(t, webDir)
	wg := gitfixture.At(t, webDir)
	wg.Git("remote", "add", "origin", "https://github.com/octo/web.git")
	wg.Feature("feat/x", "x.go", "package x\n")

	fo := registration(t, folder)
	if err := fo.Add([]workspace.Repo{{Name: "web", GitHub: "octo/web"}}); err != nil {
		t.Fatal(err)
	}
	fake := fakegithub.New(t)
	cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), mineAttackClient(fake))
	if err != nil {
		t.Fatal(err)
	}

	target := t.TempDir()
	marker := filepath.Join(target, "marker")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	yugaoLink := filepath.Join(webDir, ".git", "yugao")
	if err := os.Symlink(target, yugaoLink); err != nil {
		t.Fatal(err)
	}
	s, err := cs.OpenMine(ctx, webDir, 10, "feat/x", "main", mineAttackClient(fake))
	if err == nil {
		s.Close()
		t.Fatal("OpenMine succeeded through symlinked .git/yugao")
	}
	ents, err := os.ReadDir(target)
	if err != nil || len(ents) != 1 || ents[0].Name() != "marker" {
		t.Errorf("symlink target modified: %v, %v", ents, err)
	}
	if err := os.Remove(yugaoLink); err != nil {
		t.Fatal(err)
	}

	// Newer store put in place after confirmation: ErrNotNew, user_version untouched.
	newRepo := filepath.Join(folder, "newer")
	mkRepo(t, newRepo)
	gitfixture.At(t, newRepo).Git("remote", "add", "origin", "https://github.com/octo/web.git")
	gitfixture.At(t, newRepo).Feature("feat/x", "x.go", "package x\n")
	src, err := Open(ctx, newRepo, WithEnv(tenv(t)), WithCreateNew())
	if err != nil {
		t.Fatal(err)
	}
	src.Close()
	newDB := filepath.Join(newRepo, ".git", "yugao", "yugao.db")
	mineAttackExecSQL(t, newDB, "PRAGMA user_version = "+strconv.Itoa(StoreVersion()+1))
	if err := fo.Add([]workspace.Repo{{Name: "newer", GitHub: "octo/web"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.OpenMine(ctx, newRepo, 10, "feat/x", "main", mineAttackClient(fake)); !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("OpenMine on newer store = %v, want ErrNotNew", err)
	}
	if v := userVersion(t, newDB); v != StoreVersion()+1 {
		t.Errorf("user_version changed to %d", v)
	}
	if got := len(fake.Queries()); got != 0 {
		t.Errorf("GitHub queried %d times", got)
	}
}

// A remote URL in .git/config that is not the registered repository's (another GitHub
// repository, or not GitHub), in a repository with no store yet: StartMine refuses, asks
// GitHub nothing and starts nothing. How StartMine weighs repo_meta, git's remote and
// Expect is tested in internal/app (#134); here gitrepo reads the URL.
func TestAttackStartMineIdentityAndRemoteTampering(t *testing.T) {
	t.Parallel()
	t.Run("storeless OpenMine with swapped or non-github remote refuses at StartMine", func(t *testing.T) {
		for _, remoteURL := range []string{
			"https://github.com/attacker/evil.git",
			"https://example.com/octo/web.git",
		} {
			folder, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			webDir := filepath.Join(folder, "web")
			mkRepo(t, webDir)
			wg := gitfixture.At(t, webDir)
			wg.Git("remote", "add", "origin", remoteURL)
			wg.Feature("feat/y", "b.go", "b\n")

			fo := registration(t, folder)
			if err := fo.Add([]workspace.Repo{{Name: "web", GitHub: "octo/web"}}); err != nil {
				t.Fatal(err)
			}
			fake := fakegithub.New(t)
			fake.ServePulls("octo", "web").Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Mine"})
			cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), mineAttackClient(fake))
			if err != nil {
				t.Fatal(err)
			}
			s, err := cs.OpenMine(ctx, webDir, 2, "feat/y", "main", mineAttackClient(fake))
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = s.Sync.StartMine(ctx, user, app.StartMineInput{
				Number: 2, Head: "feat/y", Base: "main", Expect: "octo/web",
			})
			if err == nil {
				s.Close()
				t.Fatalf("StartMine succeeded for remote %q", remoteURL)
			}
			if items, qerr := s.Query.Board(ctx, user); qerr != nil || len(items) != 0 {
				t.Errorf("unexpected changes created: %+v, %v", items, qerr)
			}
			s.Close()
			if got := len(fake.Queries()); got != 0 {
				t.Errorf("GitHub queried %d times for %q", got, remoteURL)
			}
		}
	})
}

// Malicious or mismatched GitHub responses for FindPullRequests (fork PR, deleted/other
// author, merged/closed, changed head/base, head==base, null repo, bad id/url) never
// start a change and never write to GitHub.
func TestAttackStartMineFakeGitHubResponsesRefused(t *testing.T) {
	t.Parallel()
	t.Run("fork PR", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "From fork", Cross: true})
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{
			Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello",
		})
		var ms *app.MineStartError
		if !errors.As(err, &ms) || ms.Reason != app.MineNotOpen {
			t.Fatalf("fork PR err = %v, want MineNotOpen", err)
		}
		if items, _ := f.s.Query.Board(ctx, user); len(items) != 1 {
			t.Errorf("board len = %d, want 1", len(items))
		}
		noMutation(t, f.fake)
	})

	t.Run("merged PR", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Merged", State: "MERGED"})
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{
			Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello",
		})
		var ms *app.MineStartError
		if !errors.As(err, &ms) || ms.Reason != app.MineNotOpen {
			t.Fatalf("merged PR err = %v, want MineNotOpen", err)
		}
		noMutation(t, f.fake)
	})

	t.Run("base changed on GitHub", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "develop", Title: "Retargeted"})
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{
			Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello",
		})
		var ms *app.MineStartError
		if !errors.As(err, &ms) || ms.Reason != app.MineNotOpen {
			t.Fatalf("retargeted PR err = %v, want MineNotOpen", err)
		}
		noMutation(t, f.fake)
	})

	for _, tc := range []struct {
		name   string
		answer string
	}{
		{"null author (ghost)", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"PR_2","number":2,"url":"https://github.com/octo/hello/pull/2","state":"OPEN","title":"x","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"main","headRefName":"feat/y","isCrossRepository":false,"author":null}]}}}`},
		{"mismatched head in response", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"PR_2","number":2,"url":"https://github.com/octo/hello/pull/2","state":"OPEN","title":"x","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"main","headRefName":"other","isCrossRepository":false,"author":{"id":"U_me","login":"me"}}]}}}`},
		{"mismatched base in response", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"PR_2","number":2,"url":"https://github.com/octo/hello/pull/2","state":"OPEN","title":"x","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"develop","headRefName":"feat/y","isCrossRepository":false,"author":{"id":"U_me","login":"me"}}]}}}`},
		{"null repository", `{"viewer":{"id":"U_me","login":"me"},"repository":null}`},
		{"bad PR node id", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"bad id","number":2,"url":"https://github.com/octo/hello/pull/2","state":"OPEN","title":"x","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"main","headRefName":"feat/y","isCrossRepository":false,"author":{"id":"U_me","login":"me"}}]}}}`},
		{"evil url host", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"PR_2","number":2,"url":"https://evil.example/octo/hello/pull/2","state":"OPEN","title":"x","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"main","headRefName":"feat/y","isCrossRepository":false,"author":{"id":"U_me","login":"me"}}]}}}`},
		{"head equals base", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"PR_2","number":2,"url":"https://github.com/octo/hello/pull/2","state":"OPEN","title":"x","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"feat/y","headRefName":"feat/y","isCrossRepository":false,"author":{"id":"U_me","login":"me"}}]}}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.repo.Feature("feat/y", "b.go", "b\n")
			f.fake.Answer("FindPullRequests", tc.answer)
			_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{
				Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello",
			})
			if err == nil {
				t.Fatal("StartMine unexpectedly succeeded")
			}
			if items, _ := f.s.Query.Board(ctx, user); len(items) != 1 {
				t.Errorf("board len = %d, want 1", len(items))
			}
			noMutation(t, f.fake)
		})
	}
}

// Malicious titles and oversized titles returned by GitHub are sanitized before storage;
// MineError sanitizes malicious Head, Repo, and repo name in both languages.
func TestAttackMineUntrustedStringsInDBAndErrors(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	f := newPubFixture(t)
	f.repo.Feature("feat/y", "b.go", "b\n")
	f.repo.Feature("feat/long", "c.go", "c\n")

	nastyTitle := "Fix \x1b]52;c;aGk=\x07\x1b[31m\x00\x7f\u202e\u200b\U000e0041parser"
	pr2 := f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: nastyTitle})
	f.pulls.EditReview(pr2.Number, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/y") })

	longTitle := strings.Repeat("あ", 300)
	pr3 := f.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/long", Base: "main", Title: longTitle})
	f.pulls.EditReview(pr3.Number, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/long") })

	c2, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"})
	if err != nil {
		t.Fatal(err)
	}
	ov2, err := f.s.Query.Overview(ctx, user, string(c2.ID))
	if err != nil {
		t.Fatal(err)
	}
	if !termsafe.Safe(string(ov2.Title)) || strings.ContainsAny(string(ov2.Title), "\x1b\x00\x07\u202e\u200b\U000e0041") {
		t.Errorf("unsafe stored title: %q", ov2.Title)
	}

	c3, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 3, Head: "feat/long", Base: "main", Expect: "octo/hello"})
	if err != nil {
		t.Fatal(err)
	}
	ov3, err := f.s.Query.Overview(ctx, user, string(c3.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(ov3.Title)) > review.MaxTitleRunes || !termsafe.Safe(string(ov3.Title)) {
		t.Errorf("oversized title leaked: runes=%d title=%q", len([]rune(ov3.Title)), ov3.Title)
	}

	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	nasty := "repo\x1b]52;c;aGk=\x07\x1b[31m\u202e\u200b\U000e0041"
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, lang)
		for _, err := range []error{
			&app.MineStartError{Reason: app.MineNoBranch, Number: 2, Head: nasty},
			&app.MineStartError{Reason: app.MineOtherRepo, Number: 2, Repo: nasty},
			store.ErrNotNew,
			errors.New(nasty + strings.Repeat("x", 300)),
		} {
			msg := cs.MineError(nasty, err)
			if !termsafe.Safe(msg) || strings.ContainsAny(msg, "\x1b\x07\u202e\u200b\U000e0041") {
				t.Errorf("%s MineError unsafe: %q", lang, msg)
			}
		}
	}
}
