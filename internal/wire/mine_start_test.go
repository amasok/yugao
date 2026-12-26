package wire

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
)

// Starting from the viewer's own pull request (openspec/changes/archive/2026-12-10-cross-organize
// design-read.md 8 章, tasks.md 7.4) through wire: OpenMine creating a store only when git
// allows starting, FindOpenPRs (not the newest 50) through ghsync, and a remote swapped
// in a repository with no store yet. Nothing is written to GitHub. StartMine's own rules
// (the refusals after the confirmation, a store changed meanwhile) are tested in
// internal/app (#134).

func TestOpenMineCreatesStoreWithPRBase(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	folder := filepath.Dir(f.repo.Dir)
	webDir := filepath.Join(folder, "web")
	mkRepo(t, webDir)
	wg := gitfixture.At(t, webDir)
	wg.Git("remote", "add", "origin", "https://github.com/octo/web.git")
	wg.Git("checkout", "-q", "-b", "develop", "main")
	wg.Git("checkout", "-q", "main")
	wg.Write("main.txt", "main\n")
	wg.Commit("main ahead")
	wg.Git("checkout", "-q", "-b", "no-commits", "develop")
	wg.Git("checkout", "-q", "-b", "fix-sync", "develop")
	wg.Write("fix.go", "package fix\n")
	wg.Commit("fix sync")

	fake := fakegithub.New(t)
	pulls := fake.ServePulls("octo", "web")
	pulls.Add(fakegithub.PR{Number: 41, Head: "fix-sync", Base: "develop", Title: "Fix sync retry"})
	pulls.EditReview(41, func(d *fakegithub.ReviewData) {
		d.HeadOID = wg.OID("fix-sync")
		d.BaseOID = wg.OID("develop")
	})

	fo := registration(t, folder)
	if err := fo.Add([]workspace.Repo{{Name: "web", GitHub: "octo/web"}}); err != nil {
		t.Fatal(err)
	}
	clientOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	})
	cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), clientOpt)
	if err != nil {
		t.Fatal(err)
	}

	// Refused before store creation when the branch has no commits over the PR's base.
	_, err = cs.OpenMine(ctx, webDir, 41, "no-commits", "develop", clientOpt)
	if !errors.Is(err, review.ErrNoCommits) {
		t.Fatalf("no-commits err = %v", err)
	}
	if msg := cs.MineError(webDir, err); !strings.Contains(msg, "web で始められません") {
		t.Errorf("MineError = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(webDir, ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("web/.git/yugao was made on ErrNoCommits: %v", err)
	}

	// Refused before store creation when the local head branch does not exist.
	_, err = cs.OpenMine(ctx, webDir, 41, "absent", "develop", clientOpt)
	var me *app.MineStartError
	if !errors.As(err, &me) || me.Reason != app.MineNoBranch {
		t.Fatalf("absent err = %v", err)
	}
	if msg := cs.MineError(webDir, err); !strings.Contains(msg, "手元に absent のブランチがありません") {
		t.Errorf("MineError = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(webDir, ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("web/.git/yugao was made on MineNoBranch: %v", err)
	}

	// Valid head and base: creates store and starts PR #41 on develop.
	s, err := cs.OpenMine(ctx, webDir, 41, "fix-sync", "develop", clientOpt)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := s.Sync.StartMine(ctx, user, app.StartMineInput{
		Number: 41, Head: "fix-sync", Base: "develop", Expect: "octo/web",
	})
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	if c.BaseBranch != "develop" || c.HeadBranch != "fix-sync" || c.PRNumber != 41 || c.CreatedBy != actor.UserTUI {
		t.Errorf("change = %+v", c)
	}
	noMutation(t, fake)

	// Once the store exists, OpenMine refuses with ErrNotNew rather than opening or migrating.
	_, err = cs.OpenMine(ctx, webDir, 41, "fix-sync", "develop", clientOpt)
	if !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("second OpenMine err = %v", err)
	}
	if msg := cs.MineError(webDir, err); msg != "web にデータができました。読み直します" {
		t.Errorf("MineError = %q", msg)
	}

	// Putting an older store in a store-less repo after confirmation: refused, never migrated.
	web2Dir := filepath.Join(folder, "web2")
	mkRepo(t, web2Dir)
	w2g := gitfixture.At(t, web2Dir)
	w2g.Git("remote", "add", "origin", "https://github.com/octo/web.git")
	w2g.Feature("fix-sync", "fix.go", "fix\n")
	old := oldStore(t)
	dst := filepath.Join(web2Dir, ".git", "yugao")
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(filepath.Dir(old.db))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(filepath.Dir(old.db), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := fo.Add([]workspace.Repo{{Name: "web2", GitHub: "octo/web"}}); err != nil {
		t.Fatal(err)
	}
	_, err = cs.OpenMine(ctx, web2Dir, 41, "fix-sync", "main", clientOpt)
	if !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("old store OpenMine err = %v", err)
	}
	if v := userVersion(t, filepath.Join(dst, "yugao.db")); v != StoreVersion()-1 {
		t.Errorf("user_version = %d, want %d", v, StoreVersion()-1)
	}
}

func TestMineStartOldPRWhen60Open(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Feature("old-pr", "old.go", "old\n")
	old := f.pulls.Add(fakegithub.PR{Number: 1, Head: "old-pr", Base: "main", Title: "Oldest PR"})
	f.pulls.EditReview(old.Number, func(d *fakegithub.ReviewData) {
		d.HeadOID = f.repo.OID("old-pr")
	})
	for i := 2; i <= 61; i++ {
		f.pulls.Add(fakegithub.PR{Number: i, Head: "other-" + strings.Repeat("x", i%5+1), Base: "main", Title: "newer"})
	}

	// StartCandidates (N) sees only the newest 50, so it does not see PR #1.
	cands, err := f.s.Sync.StartCandidates(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cands {
		if c.Number == 1 {
			t.Fatalf("StartCandidates unexpectedly returned PR #1 (out of newest 50)")
		}
	}

	// StartMine queries by head and base (FindOpenPRs), so it starts PR #1 even with 61 open PRs.
	c, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 1, Head: "old-pr", Base: "main", Expect: "octo/hello"})
	if err != nil {
		t.Fatal(err)
	}
	if c.PRNumber != 1 || c.HeadBranch != "old-pr" || c.CreatedBy != actor.UserTUI {
		t.Errorf("change = %+v", c)
	}
	noMutation(t, f.fake)
}

// N offers only the pull requests whose branch is here (#128, review-response design.md
// 2.5): of the real git, whose CheckBranch looks at the name's form only.
func TestStartCandidatesHaveTheirBranchHere(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Feature("here", "here.go", "here\n")
	f.pulls.Add(fakegithub.PR{Number: 7, Head: "here", Base: "main", Title: "Here"})
	f.pulls.Add(fakegithub.PR{Number: 8, Head: "elsewhere", Base: "main", Title: "Of another computer"})
	cands, err := f.s.Sync.StartCandidates(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0].Number != 7 {
		t.Errorf("candidates = %+v, want #7 alone", cands)
	}
}

type midflightRT func(*http.Request) (*http.Response, error)

func (f midflightRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func midflightClient(fake *fakegithub.Server, onFind func()) Option {
	base := fake.Client()
	hc := &http.Client{Transport: midflightRT(func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		req.Body = io.NopCloser(strings.NewReader(string(body)))
		resp, err := base.Transport.RoundTrip(req)
		if err == nil && strings.Contains(string(body), "FindPullRequests") && onFind != nil {
			onFind()
		}
		return resp, err
	})}
	return WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(hc))
	})
}

func TestMineStartMidflightSwapRefused(t *testing.T) {
	t.Parallel()
	countChanges := func(t *testing.T, dbPath string) int {
		t.Helper()
		db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM changes`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	countMeta := func(t *testing.T, dbPath string) int {
		t.Helper()
		db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM repo_meta`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	t.Run("remote swapped mid-FindPullRequests on storeless OpenMine", func(t *testing.T) {
		folder, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		webDir := filepath.Join(folder, "web")
		mkRepo(t, webDir)
		wg := gitfixture.At(t, webDir)
		wg.Git("remote", "add", "origin", "https://github.com/octo/web.git")
		wg.Feature("fix-sync", "fix.go", "package fix\n")

		fake := fakegithub.New(t)
		pulls := fake.ServePulls("octo", "web")
		pulls.Add(fakegithub.PR{Number: 41, Head: "fix-sync", Base: "main", Title: "Fix"})
		fo := registration(t, folder)
		if err := fo.Add([]workspace.Repo{{Name: "web", GitHub: "octo/web"}}); err != nil {
			t.Fatal(err)
		}
		opt := midflightClient(fake, func() {
			wg.Git("remote", "set-url", "origin", "https://github.com/attacker/evil.git")
		})
		cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), opt)
		if err != nil {
			t.Fatal(err)
		}
		s, err := cs.OpenMine(ctx, webDir, 41, "fix-sync", "main", opt)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		_, _, err = s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 41, Head: "fix-sync", Base: "main", Expect: "octo/web"})
		if !errors.Is(err, app.ErrRepoMismatch) {
			t.Fatalf("err = %v, want ErrRepoMismatch", err)
		}
		dbPath := filepath.Join(webDir, ".git", "yugao", "yugao.db")
		if n := countChanges(t, dbPath); n != 0 {
			t.Errorf("changes = %d, want 0", n)
		}
		if n := countMeta(t, dbPath); n != 0 {
			t.Errorf("repo_meta = %d, want 0", n)
		}
		noMutation(t, fake)
	})

	t.Run("repo_meta inserted mid-FindPullRequests on storeless OpenMine", func(t *testing.T) {
		folder, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		webDir := filepath.Join(folder, "web")
		mkRepo(t, webDir)
		wg := gitfixture.At(t, webDir)
		wg.Git("remote", "add", "origin", "https://github.com/octo/web.git")
		wg.Feature("fix-sync", "fix.go", "package fix\n")

		fake := fakegithub.New(t)
		pulls := fake.ServePulls("octo", "web")
		pulls.Add(fakegithub.PR{Number: 41, Head: "fix-sync", Base: "main", Title: "Fix"})
		fo := registration(t, folder)
		if err := fo.Add([]workspace.Repo{{Name: "web", GitHub: "octo/web"}}); err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(webDir, ".git", "yugao", "yugao.db")
		opt := midflightClient(fake, func() {
			db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec(`INSERT INTO repo_meta (id, owner, name, remote, updated_at) VALUES (1, 'attacker', 'evil', 'origin', '2026-12-10T12:00:00Z')`); err != nil {
				t.Fatal(err)
			}
		})
		cs, err := OpenCross(ctx, folder, WithEnv(tenv(t)), opt)
		if err != nil {
			t.Fatal(err)
		}
		s, err := cs.OpenMine(ctx, webDir, 41, "fix-sync", "main", opt)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		_, _, err = s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 41, Head: "fix-sync", Base: "main", Expect: "octo/web"})
		if !errors.Is(err, app.ErrRepoMismatch) {
			t.Fatalf("err = %v, want ErrRepoMismatch", err)
		}
		if n := countChanges(t, dbPath); n != 0 {
			t.Errorf("changes = %d, want 0", n)
		}
		noMutation(t, fake)
	})
}
