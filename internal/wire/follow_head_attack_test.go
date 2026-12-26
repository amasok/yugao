package wire

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Ways to get the follow after "Update branch" to move what it may not (#419,
// openspec/changes/archive/2026-12-26-send-all design-follow.md 3・8 章), through the real store, git and reader.

// No writer but the TUI's user moves a branch with no one asked.
func TestAttackFollowHeadsWriters(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	f.sync(t)
	here := f.here(t)
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), actor.UserWeb, actor.UserChrome, actor.UserAuto, "github:x", ""} {
		got, err := f.s.Sync.FollowHeads(ctx, by, []string{f.change})
		if err == nil || len(got) != 0 {
			t.Errorf("%q: %+v, %v", by, got, err)
		}
	}
	if now := f.here(t); now != here {
		t.Errorf("moved:\n%s\n---\n%s", here, now)
	}
}

// The caller that stopped waiting moves nothing and records nothing.
func TestAttackFollowHeadsCanceled(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	f.sync(t)
	here := f.here(t)
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := f.s.Sync.FollowHeads(c, user, []string{f.change}); err == nil {
		t.Error("no error")
	}
	if now := f.here(t); now != here || f.count(t, "SELECT count(*) FROM auto_follows") != 0 {
		t.Errorf("moved or recorded:\n%s\n---\n%s", here, now)
	}
}

// Asked at once from several places, the branch is moved and recorded once.
func TestAttackFollowHeadsAtOnce(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	head := f.updateBranch(t, 1, "feat/x", "main")
	f.sync(t)
	var mu sync.Mutex
	var moved []app.HeadFollowed
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			got, err := f.s.Sync.FollowHeads(ctx, user, []string{f.change, f.change})
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, x := range got {
				if !x.Moved {
					t.Errorf("told of a stay: %+v", x)
					continue
				}
				moved = append(moved, x)
			}
		})
	}
	wg.Wait()
	if len(moved) != 1 || f.repo.OID("feat/x") != head || f.repo.Git("status", "--porcelain") != "" ||
		f.count(t, "SELECT count(*) FROM auto_follows") != 1 {
		t.Errorf("moved = %+v, %d records", moved, f.count(t, "SELECT count(*) FROM auto_follows"))
	}
}

// A closed pull request, one GitHub closed since the last sync, and one whose head on GitHub
// is another by now: nothing moves.
func TestAttackFollowHeadsPullRequestMovedOn(t *testing.T) {
	t.Parallel()
	for name, state := range map[string]string{"closed": "CLOSED", "merged": "MERGED"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := updatable(t)
			f.moveMain(t, "main1.txt")
			f.updateBranch(t, 1, "feat/x", "main")
			f.sync(t)
			f.pulls.SetState(1, state)
			here := f.here(t)
			for _, x := range f.followHeads(t) {
				if x.Moved {
					t.Errorf("moved: %+v", x)
				}
			}
			if now := f.here(t); now != here {
				t.Errorf("moved:\n%s\n---\n%s", here, now)
			}
		})
	}
}

// The base is another change's head only while that change's link checks out and it is not
// closed: GitHub's "Update branch" from it is else not taken in.
func TestAttackFollowHeadsBaseOfABrokenOrClosedLayer(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"as it is": `UPDATE changes SET state = state WHERE id = ?`, // the control: it moves
		"the link of the layer under does not check out": `UPDATE changes SET pr_number = 99 WHERE id = ?`,
		"the layer under is closed":                      `UPDATE changes SET state = 'closed' WHERE id = ?`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stacked(t)
			f.register(t, "octo/hello")
			dir := t.TempDir() + "/mid"
			f.repo.Git("worktree", "add", "-q", dir, "feat/z")
			f.updateBranch(t, 2, "feat/y", "feat/x")
			// feat/y moved on GitHub: that is what feat/z takes in.
			f.updateBranch(t, 3, "feat/z", "feat/y")
			f.s = f.open(t)
			for _, id := range f.ids {
				if _, err := f.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{}); err != nil {
					t.Fatal(err)
				}
			}
			f.rewrite(t, q, f.ids[1])
			was := f.repo.OID("feat/z")
			f.s = f.open(t)
			got := f.followHeads(t, f.ids[2])
			if name == "as it is" {
				if len(got) != 1 || !got[0].Moved {
					t.Errorf("the control = %+v", got)
				}
			} else if len(got) != 1 || got[0].Moved || got[0].Stay != app.StayLook || f.repo.OID("feat/z") != was {
				t.Errorf("followed = %+v", got)
			}
		})
	}
}

// While GitHub has commits that are not here, the push of the screen to send is not to be
// picked, and says why; approving it anyway is refused.
func TestAttackFollowHeadsPushWaitsWhileGitHubIsAhead(t *testing.T) {
	t.Parallel()
	for name, update := range map[string]bool{"Update branch, not followed": true, "another's commit": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := updatable(t)
			local := f.repo.OID("feat/x")
			if update {
				f.moveMain(t, "main1.txt")
				f.updateBranch(t, 1, "feat/x", "main")
			} else {
				tree := gitRun(t, f.bare, "rev-parse", local+"^{tree}")
				one := gitRun(t, f.bare, "commit-tree", "-p", local, "-m", "one", tree)
				gitRun(t, f.bare, "update-ref", "refs/heads/feat/x", one)
				f.onGitHub(1, one, gitRun(t, f.bare, "rev-parse", "refs/heads/main"))
			}
			f.repo.Write("mine.txt", "mine\n")
			f.repo.Commit("not pushed")
			f.sync(t)
			list, err := f.s.Publish.SendList(ctx, user, f.change)
			if err != nil {
				t.Fatal(err)
			}
			var pushes []readmodel.SendRow
			for _, r := range list.Rows {
				if r.Kind == readmodel.SendRowPush {
					pushes = append(pushes, r)
				}
			}
			if len(pushes) != 1 || pushes[0].Picked || !errors.Is(pushes[0].Why, app.ErrGitHubAhead) {
				t.Errorf("push rows = %+v", pushes)
			}
		})
	}
}
