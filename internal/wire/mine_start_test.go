package wire

import (
	"context"
	"errors"
	"io/fs"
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

// Starting from the viewer's own pull request (openspec/changes/cross-organize
// design-read.md 8 章, tasks.md 7.4): reading again with FindOpenPRs, starting on the
// pull request's base, creating a store only when git allows starting, and refusing on
// mismatches or changes since the confirmation. Nothing is written to GitHub.

func TestMineStartExistingStoreNonDefaultBase(t *testing.T) {
	f := newPubFixture(t)
	f.repo.Git("checkout", "-q", "-b", "develop", "main")
	f.repo.Git("checkout", "-q", "main")
	f.repo.Write("main-only.txt", "ahead\n")
	f.repo.Commit("main ahead")
	f.repo.Git("checkout", "-q", "-b", "feat/dev", "develop")
	f.repo.Write("dev.go", "package d\n")
	f.repo.Commit("dev change")

	pr := f.pulls.Add(fakegithub.PR{Number: 10, Head: "feat/dev", Base: "develop", Title: "dev PR"})
	f.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) {
		d.HeadOID = f.repo.OID("feat/dev")
		d.BaseOID = f.repo.OID("develop")
	})

	from := len(f.fake.Queries())
	c, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{
		Number: 10, Head: "feat/dev", Base: "develop", Expect: "octo/hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Role != review.RoleMine || c.CreatedBy != actor.UserTUI || c.PRNumber != 10 ||
		c.BaseBranch != "develop" || c.HeadBranch != "feat/dev" || c.State != review.StatePublished ||
		c.BaseOID != f.repo.OID("develop") {
		t.Errorf("change = %+v", c)
	}
	ov, err := f.s.Query.Overview(ctx, user, c.ID)
	if err != nil || ov.PRNumber != 10 || ov.GH == nil || ov.GH.LinkUnverified || ov.Title != "dev PR" {
		t.Errorf("overview = %+v (gh %+v), %v", ov, ov.GH, err)
	}
	noMutation(t, f.fake)
	ops, _ := queriesOf(f, from)
	if !containsOp(ops, "FindPullRequests") {
		t.Errorf("expected FindPullRequests, got %v", ops)
	}
}

func containsOp(ops []string, want string) bool {
	for _, op := range ops {
		if op == want {
			return true
		}
	}
	return false
}

func TestOpenMineCreatesStoreWithPRBase(t *testing.T) {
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
	cs, err := OpenCross(ctx, folder, clientOpt)
	if err != nil {
		t.Fatal(err)
	}

	// Refused before store creation when the branch has no commits over the PR's base.
	_, err = cs.OpenMine(ctx, "web", 41, "no-commits", "develop", clientOpt)
	if !errors.Is(err, review.ErrNoCommits) {
		t.Fatalf("no-commits err = %v", err)
	}
	if msg := cs.MineError("web", err); !strings.Contains(msg, "web で始められません") {
		t.Errorf("MineError = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(webDir, ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("web/.git/yugao was made on ErrNoCommits: %v", err)
	}

	// Refused before store creation when the local head branch does not exist.
	_, err = cs.OpenMine(ctx, "web", 41, "absent", "develop", clientOpt)
	var me *app.MineStartError
	if !errors.As(err, &me) || me.Reason != app.MineNoBranch {
		t.Fatalf("absent err = %v", err)
	}
	if msg := cs.MineError("web", err); !strings.Contains(msg, "手元に absent のブランチがありません") {
		t.Errorf("MineError = %q", msg)
	}
	if _, err := os.Lstat(filepath.Join(webDir, ".git", "yugao")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("web/.git/yugao was made on MineNoBranch: %v", err)
	}

	// Valid head and base: creates store and starts PR #41 on develop.
	s, err := cs.OpenMine(ctx, "web", 41, "fix-sync", "develop", clientOpt)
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
	_, err = cs.OpenMine(ctx, "web", 41, "fix-sync", "develop", clientOpt)
	if !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("second OpenMine err = %v", err)
	}
	if msg := cs.MineError("web", err); msg != "web にデータができました。読み直します" {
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
	_, err = cs.OpenMine(ctx, "web2", 41, "fix-sync", "main", clientOpt)
	if !errors.Is(err, store.ErrNotNew) {
		t.Fatalf("old store OpenMine err = %v", err)
	}
	if v := userVersion(t, filepath.Join(dst, "yugao.db")); v != StoreVersion()-1 {
		t.Errorf("user_version = %d, want %d", v, StoreVersion()-1)
	}
}

func TestMineStartRefusalsAfterConfirm(t *testing.T) {
	t.Run("closed", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "closed PR"})
		f.pulls.SetState(2, "CLOSED")
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"})
		var me *app.MineStartError
		if !errors.As(err, &me) || me.Reason != app.MineNotOpen {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(me.Error(), "開いていません") {
			t.Errorf("msg = %q", me.Error())
		}
	})

	t.Run("head replaced by another PR", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "old"})
		f.pulls.SetState(2, "CLOSED")
		f.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/y", Base: "main", Title: "replacement"})
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"})
		var me *app.MineStartError
		if !errors.As(err, &me) || me.Reason != app.MineChanged {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(me.Error(), "変わりました") {
			t.Errorf("msg = %q", me.Error())
		}
	})

	t.Run("not viewer", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "alice's", AuthorID: "U_alice", AuthorLogin: "alice"})
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 2, Head: "feat/y", Base: "main", Expect: "octo/hello"})
		var me *app.MineStartError
		if !errors.As(err, &me) || me.Reason != app.MineChanged {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("linked meanwhile", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		pr := f.pulls.Add(fakegithub.PR{Number: 5, Head: "feat/y", Base: "main", Title: "y"})
		f.pulls.EditReview(5, func(d *fakegithub.ReviewData) {
			d.HeadOID = f.repo.OID("feat/y")
		})
		other := f.open(t)
		linked, _, err := other.Sync.StartFromPR(ctx, user, review.OpenPR{
			NodeID: pr.ID, Number: 5, URL: pr.URL, Title: pr.Title, Head: "feat/y", Base: "main", ByViewer: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 5, Head: "feat/y", Base: "main", Expect: "octo/hello"})
		var me *app.MineStartError
		if !errors.As(err, &me) || me.Reason != app.MineLinked || me.ID != linked.ID {
			t.Fatalf("err = %v, want MineLinked %s", err, linked.ID)
		}
		items, err := f.s.Query.Board(ctx, user)
		if err != nil || len(items) != 2 {
			t.Errorf("board = %+v, %v (expected 2 changes, no duplicate)", items, err)
		}
	})

	t.Run("no local branch", func(t *testing.T) {
		f := newPubFixture(t)
		f.pulls.Add(fakegithub.PR{Number: 6, Head: "remote-only", Base: "main", Title: "remote only"})
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 6, Head: "remote-only", Base: "main", Expect: "octo/hello"})
		var me *app.MineStartError
		if !errors.As(err, &me) || me.Reason != app.MineNoBranch || me.Head != "remote-only" {
			t.Fatalf("err = %v", err)
		}
		if !strings.Contains(me.Error(), "手元に remote-only のブランチがありません") {
			t.Errorf("msg = %q", me.Error())
		}
	})

	t.Run("wrong remote vs registration", func(t *testing.T) {
		f := newPubFixture(t)
		f.repo.Feature("feat/y", "b.go", "b\n")
		f.pulls.Add(fakegithub.PR{Number: 7, Head: "feat/y", Base: "main", Title: "y"})
		from := len(f.fake.Queries())
		_, _, err := f.s.Sync.StartMine(ctx, user, app.StartMineInput{Number: 7, Head: "feat/y", Base: "main", Expect: "other/wrong"})
		var me *app.MineStartError
		if !errors.As(err, &me) || me.Reason != app.MineOtherRepo || me.Repo != "other/wrong" {
			t.Fatalf("err = %v", err)
		}
		if ops, _ := queriesOf(f, from); containsOp(ops, "FindPullRequests") {
			t.Errorf("queried FindPullRequests on mismatched repository: %v", ops)
		}
	})
}

func TestMineStartOldPRWhen60Open(t *testing.T) {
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
