package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Attacks on get_status with reviews.mine, planned overlap, and author filters
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2, 6, 7).

func TestAttackGetStatusMinePlannedAndAuthorFilters(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	setup := func(t *testing.T, stateDir string, mutate func(*fakegithub.Others)) (*mcp.ClientSession, func()) {
		t.Helper()
		t.Setenv("XDG_STATE_HOME", stateDir)
		f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
		f.start(t)
		f.repo.Git("worktree", "add", "-q", "-b", "add-cache", filepath.Join(f.repo.Dir, ".worktrees", "add-cache"))
		f.repo.Git("worktree", "add", "-q", "-b", "only-planned", filepath.Join(f.repo.Dir, ".worktrees", "only-planned"))

		fake := fakegithub.New(t)
		others := fake.ServeOthers("me")
		now := time.Now().UTC().Truncate(time.Second)
		others.Repo("octo", "hello",
			fakegithub.OtherPR{Number: 98, Title: "Mine\x1b[2J\u202e\u200b\U000E0041", Author: "me", Head: "add-cache", Base: "main", Draft: true, UpdatedAt: now},
			fakegithub.OtherPR{Number: 99, Title: "Fork PR", Author: "me", Head: "main", Base: "main", Cross: true, UpdatedAt: now},
			fakegithub.OtherPR{Number: 100, Title: "Bad ref", Author: "me", Head: "bad..ref", Base: "main", UpdatedAt: now},
			fakegithub.OtherPR{Number: 101, Title: "Same branch", Author: "me", Head: "main", Base: "main", UpdatedAt: now},
			fakegithub.OtherPR{Number: 7, Title: "Alice PR", Author: "alice", Users: []string{"me"}, UpdatedAt: now},
		)
		if mutate != nil {
			mutate(others)
		}

		ctx := context.Background()
		cs0, err := wire.OpenCross(ctx, filepath.Dir(f.repo.Dir))
		if err != nil {
			t.Fatal(err)
		}
		repoName := filepath.Base(f.repo.Dir)
		if err := cs0.Cross.Register(ctx, actor.UserTUI, []app.RegisteredRepo{{Name: repoName, GitHub: "octo/hello"}}); err != nil {
			t.Fatal(err)
		}
		if err := cs0.Cross.SetWorktrees(ctx, actor.UserTUI, ".worktrees"); err != nil {
			t.Fatal(err)
		}

		s, err := wire.OpenMCP(ctx, f.repo.Dir, wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
		}))
		if err != nil {
			t.Fatal(err)
		}
		f.srv.Status = s.Status
		cs := connect(t, f.srv, "claude-code")
		return cs, func() { s.Close() }
	}

	t.Run("reviews and planned overlap with hostile mine title and mine search error", func(t *testing.T) {
		cs, cleanup := setup(t, t.TempDir(), func(o *fakegithub.Others) {
			o.FailSearch("mine", "FORBIDDEN")
		})
		defer cleanup()

		res := call(t, cs, "get_status", map[string]any{"reviews": true, "planned": true}, nil)
		if res.IsError {
			t.Fatal(text(res))
		}
		raw := text(res)
		if strings.ContainsAny(raw, "\x1b\u202e\u200b") || strings.ContainsRune(raw, 0xE0041) {
			t.Errorf("hostile characters leaked in JSON: %s", raw)
		}
		var st readmodel.Status
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			t.Fatal(err)
		}
		if st.Reviews == nil || !st.Reviews.External || st.Reviews.State != readmodel.ReviewsOK {
			t.Fatalf("reviews = %+v", st.Reviews)
		}
		if len(st.Reviews.Mine) != 1 || st.Reviews.Mine[0].Number != 98 ||
			st.Reviews.Mine[0].Worktree != ".worktrees/add-cache" || !st.Reviews.Mine[0].Draft ||
			st.Reviews.Counts.Mine != 1 {
			t.Fatalf("mine = %+v, counts = %+v", st.Reviews.Mine, st.Reviews.Counts)
		}
		// MineNotes should contain both the fork note and the partial-mine search failure note.
		if len(st.Reviews.MineNotes) != 2 {
			t.Fatalf("mine_notes = %+v", st.Reviews.MineNotes)
		}
		// add-cache moved out of planned; only-planned stays.
		if st.Planned == nil || len(st.Planned.Rows) != 1 || st.Planned.Rows[0].Branch != "only-planned" {
			t.Fatalf("planned = %+v", st.Planned)
		}
	})

	t.Run("author alice clears mine and mine_notes while keeping filter.before.mine", func(t *testing.T) {
		cs, cleanup := setup(t, t.TempDir(), nil)
		defer cleanup()

		res := call(t, cs, "get_status", map[string]any{"reviews": true, "planned": true, "author": "alice"}, nil)
		if res.IsError {
			t.Fatal(text(res))
		}
		raw := text(res)
		if strings.Contains(raw, `"mine":null`) || strings.Contains(raw, `"mine_notes":null`) {
			t.Errorf("null mine slice in JSON: %s", raw)
		}
		var st readmodel.Status
		if err := json.Unmarshal([]byte(raw), &st); err != nil {
			t.Fatal(err)
		}
		if len(st.Reviews.Mine) != 0 || len(st.Reviews.MineNotes) != 0 || st.Reviews.Counts.Mine != 0 {
			t.Errorf("mine not cleared for alice: %+v", st.Reviews)
		}
		if len(st.Reviews.PRs) != 1 || st.Reviews.PRs[0].Number != 7 {
			t.Errorf("prs = %+v", st.Reviews.PRs)
		}
		if len(st.Planned.Rows) != 0 {
			t.Errorf("planned not cleared for alice: %+v", st.Planned.Rows)
		}
		if st.Filter == nil || st.Filter.Before == nil || st.Filter.Before.Mine != 1 || st.Filter.Before.Direct != 1 {
			t.Errorf("filter = %+v", st.Filter)
		}
	})

	t.Run("author @me keeps mine and mine_notes and drops other PRs", func(t *testing.T) {
		cs, cleanup := setup(t, t.TempDir(), nil)
		defer cleanup()

		var st readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"reviews": true, "planned": true, "author": "@me"}, &st)
		if len(st.Reviews.Mine) != 1 || st.Reviews.Mine[0].Number != 98 || st.Reviews.Mine[0].Worktree != ".worktrees/add-cache" ||
			len(st.Reviews.MineNotes) != 1 || st.Reviews.Counts.Mine != 1 || len(st.Reviews.PRs) != 0 {
			t.Fatalf("reviews = %+v", st.Reviews)
		}
		if len(st.Planned.Rows) != 1 || st.Planned.Rows[0].Branch != "only-planned" {
			t.Fatalf("planned = %+v", st.Planned.Rows)
		}
		if st.Filter == nil || st.Filter.Before == nil || st.Filter.Before.Mine != 1 || st.Filter.Before.Direct != 1 {
			t.Errorf("filter = %+v", st.Filter)
		}
	})
}
