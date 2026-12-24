package wire

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/workspace"
)

// Normal integration tests for reading the viewer's own PRs in status and get_status
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2・7 章).

// askReviews asks a status for the reviews too.
var askReviews = app.StatusAsk{Reviews: true}

func TestStatusAndGetStatusMineMatch(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	now := time.Now().UTC().Truncate(time.Second)
	// #1 is already linked in the published fixture; #98 is unlinked.
	x.others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 1, Title: "linked", Author: "me", Head: "feat/x", Base: "main", UpdatedAt: now},
		fakegithub.OtherPR{Number: 98, Title: "unlinked mine", Author: "me", Head: "docs-98", Base: "main", Draft: true, UpdatedAt: now.Add(-time.Minute)},
	)

	cliState := x.state(t)
	sCLI, err := OpenStatus(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(cliState, WithStatusReviews())...)...)
	if err != nil {
		t.Fatal(err)
	}
	stCLI, err := sCLI.ReadWith(ctx, askReviews)
	if err != nil || stCLI.Reviews == nil {
		t.Fatalf("cli status = %+v, err = %v", stCLI.Reviews, err)
	}
	if stCLI.Reviews.State != readmodel.ReviewsOK || len(stCLI.Reviews.Mine) != 1 || stCLI.Reviews.Mine[0].Number != 98 ||
		stCLI.Reviews.Counts.Mine != 1 {
		t.Fatalf("cli reviews = %+v", stCLI.Reviews)
	}

	mcpState := x.state(t)
	mcpSvc, err := OpenMCP(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(mcpState)...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer mcpSvc.Close()
	stMCP, err := mcpSvc.Status.ReadWith(ctx, askReviews)
	if err != nil || stMCP.Reviews == nil {
		t.Fatalf("mcp status = %+v, err = %v", stMCP.Reviews, err)
	}
	a, _ := json.Marshal(stCLI.Reviews.Mine)
	b, _ := json.Marshal(stMCP.Reviews.Mine)
	if string(a) != string(b) {
		t.Errorf("cli mine = %s\nmcp mine = %s", a, b)
	}
	// The summaries of screen 1 (cross-repo-first design.md 6) are the same, the viewer's
	// unlinked pull request counted.
	if len(stCLI.Repos) != 1 || stCLI.Repos[0].Summary == nil || stCLI.Repos[0].Summary.Mine == nil || *stCLI.Repos[0].Summary.Mine != 1 {
		t.Fatalf("cli summary = %+v", stCLI.Repos)
	}
	a, _ = json.Marshal(stCLI.Repos[0].Summary)
	b, _ = json.Marshal(stMCP.Repos[0].Summary)
	if string(a) != string(b) {
		t.Errorf("cli summary = %s\nmcp summary = %s", a, b)
	}
}

func TestStatusReviewsPlannedOverlap(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	others := f.fake.ServeOthers("me")
	now := time.Now().UTC().Truncate(time.Second)
	// #1 is linked on feat/x; #98 is on add-cache (matches .worktrees/add-cache).
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 1, Title: "linked", Author: "me", Head: "feat/x", Base: "main", UpdatedAt: now},
		fakegithub.OtherPR{Number: 98, Title: "Add cache", Author: "me", Head: "add-cache", Base: "main", UpdatedAt: now},
	)
	state := filepath.Join(t.TempDir(), "yugao")
	opts := []Option{
		WithStatusReviews(),
		WithStatusPlanned(),
		WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
		}),
		func(o *options) { o.stateDir = state },
	}
	st := f.read(t, f.folder, app.StatusAsk{Reviews: true, Planned: true}, opts...)
	if st.Reviews == nil || len(st.Reviews.Mine) != 1 || st.Reviews.Mine[0].Number != 98 || st.Reviews.Mine[0].Worktree != ".worktrees/add-cache" {
		t.Fatalf("reviews.mine = %+v", st.Reviews)
	}
	if st.Planned == nil || len(st.Planned.Rows) != 1 || st.Planned.Rows[0].Repo != "hello" ||
		filepath.Base(st.Planned.Rows[0].Key) != "web" || st.Planned.Rows[0].Branch != "feat/search" {
		t.Fatalf("planned = %+v", st.Planned)
	}
}

func TestStatusMineUnionAcrossClones(t *testing.T) {
	t.Parallel()
	// Register two clones of octo/hello: "clone-a" (nodata) and "repo" (linked PR #1).
	// PR #1 is linked in "repo", so it must not appear in reviews.mine.
	f := published(t)
	f.quiesce(t)
	folder := filepath.Dir(f.repo.Dir)
	cloneA := filepath.Join(folder, "clone-a")
	mkRepo(t, cloneA)

	fo := registration(t, folder)
	if err := fo.Add([]workspace.Repo{
		{Name: "clone-a", GitHub: "octo/hello"},
		{Name: "repo", GitHub: "octo/hello"},
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = fo.Remove("clone-a")
		_ = fo.Remove("repo")
	})

	others := f.fake.ServeOthers("me")
	now := time.Now().UTC().Truncate(time.Second)
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 1, Title: "linked in repo", Author: "me", Head: "feat/x", Base: "main", UpdatedAt: now},
		fakegithub.OtherPR{Number: 98, Title: "unlinked\x1b[2J", Author: "me", Head: "docs-98", Base: "main", UpdatedAt: now},
	)
	state := filepath.Join(t.TempDir(), "yugao")
	s, err := OpenStatus(ctx, folder, WithEnv(tenv(t)), WithStatusReviews(), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}), func(o *options) { o.stateDir = state })

	if err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadWith(ctx, askReviews)
	if err != nil || st.Reviews == nil {
		t.Fatalf("status = %+v, err = %v", st.Reviews, err)
	}
	if len(st.Reviews.Mine) != 1 || st.Reviews.Mine[0].Number != 98 || strings.ContainsRune(string(st.Reviews.Mine[0].Title), 0x1b) {
		t.Fatalf("mine = %+v", st.Reviews.Mine)
	}
}
