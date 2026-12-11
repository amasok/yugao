package wire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The cross-repo view of the folder a published repository is in (openspec/changes/
// cross-repo-view design.md 5.4, 11 章), with the fake GitHub.

func (f *pubFixture) openCross(t *testing.T) *CrossServices {
	t.Helper()
	registration(t, filepath.Dir(f.repo.Dir)) // what the test registers is taken out after it
	t.Cleanup(func() { removeReposTOML(t) })
	cs, err := OpenCross(ctx, filepath.Dir(f.repo.Dir), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}))
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func crossRow(t *testing.T, cs *CrossServices, name string) readmodel.CrossRepo {
	t.Helper()
	repos, _, err := cs.Cross.Rows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repos {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no %s in %+v", name, repos)
	return readmodel.CrossRepo{}
}

func queriesOf(f *pubFixture, from int) (ops []string, mutations int) {
	for _, q := range f.fake.Queries()[from:] {
		ops = append(ops, q.Operation)
		if strings.Contains(q.Query, "mutation") {
			mutations++
		}
	}
	return ops, mutations
}

func TestCrossSyncsTheUsersPullRequest(t *testing.T) {
	f := published(t)
	f.reviewed(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	before := crossRow(t, cs, "hello")
	if before.Status != readmodel.CrossOK || len(before.Rows) != 1 || before.Rows[0].Awaiting != 0 || !before.Rows[0].SyncedAt.IsZero() {
		t.Fatalf("before = %+v", before)
	}
	from := len(f.fake.Queries())
	res, err := cs.Cross.SyncOwn(ctx, user, false)
	if err != nil || res.Tried != 1 || res.Synced != 1 {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	after := crossRow(t, cs, "hello")
	if after.Rows[0].Awaiting != 1 || after.Rows[0].SyncedAt.IsZero() || after.Rows[0].ReviewDecision != "CHANGES_REQUESTED" {
		t.Errorf("after = %+v", after.Rows[0])
	}
	if _, mutations := queriesOf(f, from); mutations != 0 {
		t.Errorf("%d mutations", mutations)
	}
	// Synced just now: neither the next round nor g asks again.
	for _, force := range []bool{false, true} {
		if res, err := cs.Cross.SyncOwn(ctx, user, force); err != nil || res.Tried != 0 {
			t.Errorf("again (force %v) = %+v, %v", force, res, err)
		}
	}
	// The repository's own view sees what was synced.
	ov, err := f.open(t).Query.Overview(ctx, user, f.change)
	if err != nil || ov.GH == nil || ov.GH.Awaiting != 1 {
		t.Errorf("overview = %+v, %v", ov.GH, err)
	}
}

// A registration whose GitHub owner/name is not the change's: GitHub is not asked of it.
func TestCrossSyncRefusesAnotherRepository(t *testing.T) {
	f := published(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/other"}}); err != nil {
		t.Fatal(err)
	}
	from := len(f.fake.Queries())
	res, err := cs.Cross.SyncOwn(ctx, user, true)
	if err != nil || res.Synced != 0 {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	if ops, _ := queriesOf(f, from); len(ops) != 0 {
		t.Errorf("asked GitHub: %v", ops)
	}
	notes := cs.Cross.SyncNotes()
	if len(notes) != 1 || !strings.Contains(notes[0].Text, "登録と違います") {
		t.Errorf("notes = %+v", notes)
	}
}

// The store's repository changed (from a sandbox) after GitHub was read and before the
// write: nothing is written.
func TestCrossSyncChecksTheRepositoryInTheWrite(t *testing.T) {
	f := published(t)
	f.reviewed(t)
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	app.ApplyHookForTests(t, func() {
		if _, err := f.rawDB(t).Exec(`UPDATE repo_meta SET owner = 'evil', name = 'other'`); err != nil {
			t.Error(err)
		}
	})
	res, err := cs.Cross.SyncOwn(ctx, user, true)
	if err != nil || res.Tried != 1 || res.Synced != 0 {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	var n int
	if err := f.rawDB(t).QueryRow(`SELECT count(*) FROM pr_snapshots`).Scan(&n); err != nil || n != 0 {
		t.Errorf("pr_snapshots = %d, %v", n, err)
	}
	if notes := cs.Cross.SyncNotes(); len(notes) != 1 || notes[0].ChangeID == "" {
		t.Errorf("notes = %+v", notes)
	}
}

// A registered folder without a store: nothing is made in it, by the rows or the sync.
func TestCrossMakesNoStore(t *testing.T) {
	f := published(t)
	f.reviewed(t)
	empty := filepath.Join(filepath.Dir(f.repo.Dir), "empty")
	if err := os.MkdirAll(filepath.Join(empty, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "empty", GitHub: "octo/empty"}, {Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	if r := crossRow(t, cs, "empty"); r.Status != readmodel.CrossNoData {
		t.Errorf("empty = %+v", r)
	}
	if _, err := cs.Cross.SyncOwn(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(empty, ".git", "yugao")); !os.IsNotExist(err) {
		t.Errorf(".git/yugao was made: %v", err)
	}
	if _, err := cs.Cross.Candidates(ctx); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(filepath.Join(empty, ".git")); len(entries) != 0 {
		t.Errorf(".git = %v", entries)
	}
	// The other repository is synced all the same.
	if r := crossRow(t, cs, "hello"); r.Rows[0].SyncedAt.IsZero() {
		t.Errorf("repo = %+v (notes %+v)", r.Rows[0], cs.Cross.SyncNotes())
	}
}

// GitHub's rate limit on the sync pauses the others' pull requests too.
func TestCrossSyncRateLimitPausesTheOthers(t *testing.T) {
	f := published(t)
	others := f.fake.ServeOthers("me")
	others.Repo("octo", "hello", fakegithub.OtherPR{Number: 7, Author: "alice", Users: []string{"me"}})
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	f.fake.Fail("PullRequestReview", 429, "slow down")
	if _, err := cs.Cross.SyncOwn(ctx, user, true); err != nil {
		t.Fatal(err)
	}
	var w *app.WaitError
	if _, err := cs.Cross.Others(ctx); !errors.As(err, &w) {
		t.Errorf("others = %v", err)
	}
}

func TestCrossReadsTheOthers(t *testing.T) {
	f := published(t)
	others := f.fake.ServeOthers("me")
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 7, Title: "\x1b]8;;https://evil\x07見て", Author: "alice", Users: []string{"me"}},
		fakegithub.OtherPR{Number: 1, Author: "me"})
	cs := f.openCross(t)
	if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	before, err := reg.Load()
	if err != nil {
		t.Fatal(err)
	}
	got, err := cs.Cross.Others(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PRs) != 1 || got.PRs[0].Number != 7 || got.PRs[0].Repo != "hello" || strings.Contains(got.PRs[0].Title, "\x1b") {
		t.Fatalf("others = %+v", got)
	}
	n := len(f.fake.Queries())
	var w *app.WaitError
	if _, err := cs.Cross.Others(ctx); !errors.As(err, &w) || len(f.fake.Queries()) != n {
		t.Errorf("again = %v", err)
	}
	if after, err := reg.Load(); err != nil || fmt.Sprintf("%+v", after) != fmt.Sprintf("%+v", before) {
		t.Errorf("the registration changed: %+v -> %+v (%v)", before, after, err)
	}
}
