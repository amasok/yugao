package wire

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/workspace"
)

// Attacks on reading the viewer's own PRs end-to-end through wire
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2・6・7 章).

func TestAttackStatusMineCLIMCPConsistencyAndOverlap(t *testing.T) {
	t.Parallel()
	f := newPlanned(t, ".worktrees")
	// Add a closed change linked to PR #55: closed changes must NOT hide PR #55.
	db := f.rawDB(t)
	if _, err := db.Exec(`INSERT INTO changes
		(id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title, pr_number, created_by, created_at, updated_at)
		VALUES ('chg_closed', 'mine', 'main', 'closed-55', 'o', 'o', 'o', 'user', 1, 'closed', 'Closed PR', 55, 'user:tui', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	others := f.fake.ServeOthers("me")
	now := time.Now().UTC().Truncate(time.Second)
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 1, Title: "linked", Author: "me", Head: "feat/x", Base: "main", UpdatedAt: now},
		fakegithub.OtherPR{Number: 55, Title: "was closed", Author: "me", Head: "closed-55", Base: "main", UpdatedAt: now.Add(-time.Minute)},
		fakegithub.OtherPR{Number: 98, Title: "Mine\x1b[2J\u202e\u200b\U000E0041", Author: "me", Head: "add-cache", Base: "main", Draft: true, UpdatedAt: now.Add(-2 * time.Minute)},
		fakegithub.OtherPR{Number: 99, Title: "fork", Author: "me", Head: "main", Base: "main", Cross: true, UpdatedAt: now},
		fakegithub.OtherPR{Number: 100, Title: "bad ref", Author: "me", Head: "bad..ref", Base: "main", UpdatedAt: now},
		fakegithub.OtherPR{Number: 101, Title: "same", Author: "me", Head: "main", Base: "main", UpdatedAt: now},
		fakegithub.OtherPR{Number: 7, Title: "Alice PR", Author: "alice", Users: []string{"me"}, UpdatedAt: now},
	)

	ghOpt := WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	})

	for _, ask := range []app.StatusAsk{
		{Reviews: true, Planned: true},
		{Reviews: true, Planned: true, Author: "alice"},
		{Reviews: true, Planned: true, Author: "@me"},
	} {
		t.Run("author="+ask.Author, func(t *testing.T) {
			cliState := filepath.Join(t.TempDir(), "yugao")
			sCLI, err := OpenStatus(ctx, f.repo.Dir, WithEnv(tenv(t)), ghOpt, WithStatusReviews(), WithStatusPlanned(), func(o *options) { o.stateDir = cliState })
			if err != nil {
				t.Fatal(err)
			}
			stCLI, err := sCLI.ReadWith(ctx, ask)
			if err != nil {
				t.Fatal(err)
			}

			mcpState := filepath.Join(t.TempDir(), "yugao")
			sMCP, err := OpenMCP(ctx, f.repo.Dir, WithEnv(tenv(t)), ghOpt, func(o *options) { o.stateDir = mcpState })
			if err != nil {
				t.Fatal(err)
			}
			defer sMCP.Close()
			stMCP, err := sMCP.Status.ReadWith(ctx, ask)
			if err != nil {
				t.Fatal(err)
			}

			if stCLI.Reviews.ReadAt.IsZero() || stMCP.Reviews.ReadAt.IsZero() {
				t.Fatalf("missing ReadAt: cli=%v mcp=%v", stCLI.Reviews.ReadAt, stMCP.Reviews.ReadAt)
			}
			cliR, mcpR := *stCLI.Reviews, *stMCP.Reviews
			cliR.ReadAt, mcpR.ReadAt = time.Time{}, time.Time{}
			cliRev, _ := json.Marshal(cliR)
			mcpRev, _ := json.Marshal(mcpR)
			if string(cliRev) != string(mcpRev) {
				t.Errorf("reviews mismatch:\nCLI: %s\nMCP: %s", cliRev, mcpRev)
			}
			if hostile(string(cliRev)) {
				t.Errorf("hostile chars in JSON: %s", cliRev)
			}
			cliPlan, _ := json.Marshal(stCLI.Planned)
			mcpPlan, _ := json.Marshal(stMCP.Planned)
			if string(cliPlan) != string(mcpPlan) {
				t.Errorf("planned mismatch:\nCLI: %s\nMCP: %s", cliPlan, mcpPlan)
			}
			cliFilt, _ := json.Marshal(stCLI.Filter)
			mcpFilt, _ := json.Marshal(stMCP.Filter)
			if string(cliFilt) != string(mcpFilt) {
				t.Errorf("filter mismatch:\nCLI: %s\nMCP: %s", cliFilt, mcpFilt)
			}

			switch ask.Author {
			case "":
				if len(stCLI.Reviews.Mine) != 2 || stCLI.Reviews.Mine[0].Number != 55 ||
					stCLI.Reviews.Mine[1].Number != 98 || stCLI.Reviews.Mine[1].Worktree != ".worktrees/add-cache" ||
					stCLI.Reviews.Counts.Mine != 2 || len(stCLI.Planned.Rows) != 0 {
					t.Fatalf("unfiltered unexpected: reviews=%+v planned=%+v", stCLI.Reviews, stCLI.Planned)
				}
			case "alice":
				if len(stCLI.Reviews.Mine) != 0 || len(stCLI.Reviews.MineNotes) != 0 || stCLI.Reviews.Counts.Mine != 0 ||
					len(stCLI.Reviews.PRs) != 1 || stCLI.Filter.Before.Mine != 2 {
					t.Fatalf("alice unexpected: reviews=%+v filter=%+v", stCLI.Reviews, stCLI.Filter)
				}
			case "@me":
				if len(stCLI.Reviews.Mine) != 2 || len(stCLI.Reviews.MineNotes) != 1 || len(stCLI.Reviews.PRs) != 0 ||
					stCLI.Filter.Before.Mine != 2 || stCLI.Filter.Before.Direct != 1 {
					t.Fatalf("@me unexpected: reviews=%+v filter=%+v", stCLI.Reviews, stCLI.Filter)
				}
			}
		})
	}
}

func TestAttackStatusMineMixedCloneStatesAndLinkedFull(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, spoil func(t *testing.T, f *pubFixture)) readmodel.StatusReviews {
		t.Helper()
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

		spoil(t, f)

		others := f.fake.ServeOthers("me")
		now := time.Now().UTC().Truncate(time.Second)
		others.Repo("octo", "hello",
			fakegithub.OtherPR{Number: 2000, Title: "unlinked", Author: "me", Head: "docs-2000", Base: "main", UpdatedAt: now},
		)
		state := filepath.Join(t.TempDir(), "yugao")
		s, err := OpenStatus(ctx, folder, WithEnv(tenv(t)), WithStatusReviews(), WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
		}), func(o *options) { o.stateDir = state })

		if err != nil {
			t.Fatal(err)
		}
		st, err := s.ReadWithReviews(ctx)
		if err != nil || st.Reviews == nil {
			t.Fatalf("status = %+v, err = %v", st.Reviews, err)
		}
		return *st.Reviews
	}

	t.Run("1001 linked PRs sets LinkedFull and hides unconfirmed mine PRs", func(t *testing.T) {
		rv := setup(t, func(t *testing.T, f *pubFixture) {
			db := f.rawDB(t)
			defer db.Close()
			if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 100 UNION ALL SELECT i+1 FROM n WHERE i < 1100)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  pr_number, created_by, created_at, updated_at)
SELECT 'bulk'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'published','t', i, 'user:tui','2026-12-01T00:00:00Z','2026-12-01T00:00:00Z' FROM n`); err != nil {
				t.Fatal(err)
			}
		})
		if len(rv.Mine) != 0 || rv.Counts.Mine != 0 || len(rv.MineNotes) != 1 ||
			rv.MineNotes[0].Repo != "hello" || filepath.Base(rv.MineNotes[0].Key) != "clone-a" {
			t.Fatalf("LinkedFull clone: %+v", rv)
		}
	})

	t.Run("older store in one clone makes group unconfirmed", func(t *testing.T) {
		rv := setup(t, func(t *testing.T, f *pubFixture) {
			db := f.rawDB(t)
			defer db.Close()
			if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.Version()-1)); err != nil {
				t.Fatal(err)
			}
		})
		if len(rv.Mine) != 0 || rv.Counts.Mine != 0 || len(rv.MineNotes) != 1 {
			t.Fatalf("older clone: %+v", rv)
		}
	})

	t.Run("corrupted store in one clone makes group unconfirmed", func(t *testing.T) {
		rv := setup(t, func(t *testing.T, f *pubFixture) {
			p := store.Path(filepath.Join(f.repo.Dir, ".git"))
			_ = os.Remove(p + "-wal")
			_ = os.Remove(p + "-shm")
			if err := os.WriteFile(p, []byte("not a sqlite database"), 0o600); err != nil {
				t.Fatal(err)
			}
		})
		if len(rv.Mine) != 0 || rv.Counts.Mine != 0 || len(rv.MineNotes) != 1 {
			t.Fatalf("corrupted clone: %+v", rv)
		}
	})
}

func TestAttackStatusMineQueryCountAndSearchFailure(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	folder := filepath.Dir(f.repo.Dir)
	others := f.fake.ServeOthers("me")
	now := time.Now().UTC().Truncate(time.Second)

	var repos []workspace.Repo
	for i := range 25 {
		name := fmt.Sprintf("r%02d", i)
		dir := filepath.Join(folder, name)
		mkRepo(t, dir)
		others.Repo("octo", name, fakegithub.OtherPR{
			Number: i + 1, Title: "mine " + name, Author: "me", Head: "feat", Base: "main", UpdatedAt: now,
		})
		repos = append(repos, workspace.Repo{Name: name, GitHub: "octo/" + name})
	}
	fo := registration(t, folder)
	if err := fo.Add(repos); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, r := range repos {
			_ = fo.Remove(r.Name)
		}
	})

	others.FailSearch("mine", "FORBIDDEN")
	n0 := len(f.fake.Queries())
	state := filepath.Join(t.TempDir(), "yugao")
	s, err := OpenStatus(ctx, folder, WithEnv(tenv(t)), WithStatusReviews(), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}), func(o *options) { o.stateDir = state })

	if err != nil {
		t.Fatal(err)
	}
	st, err := s.ReadWithReviews(ctx)
	if err != nil || st.Reviews == nil {
		t.Fatalf("status = %+v, err = %v", st.Reviews, err)
	}
	// 25 repos / 10 per batch = 3 OthersPRs + 1 OthersSearch (1 Viewer already cached? Count ops).
	lists, searches := 0, 0
	for _, q := range f.fake.Queries()[n0:] {
		switch q.Operation {
		case "OthersPRs":
			lists++
		case "OthersSearch":
			searches++
		}
	}
	if lists != 3 || searches != 1 {
		t.Errorf("queries: lists=%d searches=%d, want 3 lists and 1 search", lists, searches)
	}
	if len(st.Reviews.Mine) != 25 || len(st.Reviews.MineNotes) != 1 || st.Reviews.DirectNote != "" || st.Reviews.TeamNote != "" {
		t.Errorf("reviews = %+v", st.Reviews)
	}
}
