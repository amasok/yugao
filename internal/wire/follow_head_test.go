package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The branch is moved by git (app looks for it on its Git).
var _ app.HeadFollower = (*gitrepo.Repo)(nil)

// Bringing the local branch to GitHub's head after "Update branch" (#419,
// openspec/changes/archive/2026-12-26-send-all design-follow.md 3・4・8 章), through the real store, git and
// reader of GitHub. What git looks at is tested in internal/gitrepo.

// updatable is mergeable, registered, feat/x checked out and pushed.
func updatable(t *testing.T) *pubFixture {
	t.Helper()
	f := mergeable(t)
	f.register(t, "octo/hello")
	f.repo.Switch("feat/x")
	return f
}

// moveMain puts a commit adding file on GitHub's main, and gives it.
func (f *pubFixture) moveMain(t *testing.T, file string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "main")
	gitRun(t, "", "clone", "-q", "-b", "main", f.bare, dir)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(file+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", file)
	gitRun(t, dir, "commit", "-q", "-m", "main: "+file)
	gitRun(t, dir, "push", "-q", "origin", "main")
	return gitRun(t, dir, "rev-parse", "HEAD")
}

// updateBranch is "Update branch" pressed on pull request n, from head into base: GitHub
// merges base into head.
func (f *pubFixture) updateBranch(t *testing.T, n int, head, base string) string {
	t.Helper()
	h, b := gitRun(t, f.bare, "rev-parse", "refs/heads/"+head), gitRun(t, f.bare, "rev-parse", "refs/heads/"+base)
	tree := gitRun(t, f.bare, "merge-tree", "--write-tree", h, b)
	tip := gitRun(t, f.bare, "commit-tree", "-p", h, "-p", b, "-m", "Merge branch '"+base+"' into "+head, tree)
	gitRun(t, f.bare, "update-ref", "refs/heads/"+head, tip)
	f.onGitHub(n, tip, b)
	return tip
}

func (f *pubFixture) onGitHub(n int, head, base string) {
	f.pulls.EditReview(n, func(r *fakegithub.ReviewData) { r.HeadOID, r.BaseOID = head, base })
}

func (f *pubFixture) followHeads(t *testing.T, ids ...string) []app.HeadFollowed {
	t.Helper()
	if len(ids) == 0 {
		ids = []string{f.change}
	}
	got, err := f.s.Sync.FollowHeads(ctx, user, ids)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// stays checks that the change's branch was left for why, and nothing of the user's moved.
func (f *pubFixture) stays(t *testing.T, why app.HeadStay) app.HeadFollowed {
	t.Helper()
	here := f.here(t)
	got := f.followHeads(t)
	if len(got) != 1 || got[0].Moved || got[0].Stay != why {
		t.Fatalf("followed = %+v, want it left: %s", got, why)
	}
	if now := f.here(t); now != here {
		t.Errorf("the user's branches or work tree moved:\n%s\n---\n%s", here, now)
	}
	if n := f.count(t, "SELECT count(*) FROM auto_follows"); n != 0 {
		t.Errorf("%d records of what was not done", n)
	}
	return got[0]
}

// The whole way: no hook of the repository runs, no mutation reaches GitHub, the branch, its
// files and the change are GitHub's, the diff has nothing of the base's, and the record
// comes to the overview.
func TestFollowHeadsThroughTheAdapters(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	from := f.repo.OID("feat/x")
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	base := f.moveMain(t, "main2.txt")
	head := f.updateBranch(t, 1, "feat/x", "main")
	marker := filepath.Join(t.TempDir(), "ran")
	for _, h := range []string{"reference-transaction", "post-merge", "post-checkout"} {
		p := filepath.Join(f.repo.Dir, ".git", "hooks", h)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\ntouch '"+marker+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A sync alone moves nothing.
	here := f.here(t)
	f.sync(t)
	if now := f.here(t); now != here {
		t.Fatalf("the sync moved:\n%s\n---\n%s", here, now)
	}
	os.Remove(marker)
	q := len(f.fake.Queries())
	got := f.followHeads(t)
	if len(got) != 1 || !got[0].Moved || got[0].From != from || got[0].To != head || got[0].Commits != 4 || got[0].Base != "main" ||
		got[0].Number != 1 || len(got[0].Warnings) != 0 {
		t.Fatalf("followed = %+v", got)
	}
	noMutations(t, f, q)
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook of the repository ran")
	}
	if err := os.RemoveAll(filepath.Join(f.repo.Dir, ".git", "hooks")); err != nil {
		t.Fatal(err)
	}
	if f.repo.OID("HEAD") != head || f.repo.OID("feat/x") != head || f.repo.OID("refs/remotes/origin/main") != base ||
		f.repo.Git("status", "--porcelain") != "" {
		t.Errorf("after: %s", f.here(t))
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil || ov.HeadOID != head || len(ov.Followed) != 1 || ov.Followed[0].Kind != string(review.FollowHead) ||
		string(ov.Followed[0].From) != from || string(ov.Followed[0].To) != head || ov.Followed[0].Commits != 4 {
		t.Errorf("overview = %s %+v, %v", ov.HeadOID, ov.Followed, err)
	}
	df, err := f.s.Query.Diff(ctx, f.change, "")
	if err != nil || len(df.Files) != 1 {
		t.Errorf("the diff has the base's files: %+v, %v", df.Files, err)
	}
	if got := f.followHeads(t); len(got) != 0 {
		t.Errorf("again = %+v", got)
	}
	// Other ways in may not.
	if _, err := f.s.Sync.FollowHeads(ctx, mcp, []string{f.change}); err == nil {
		t.Error("an agent may")
	}
	if got, err := f.openMCP(t).Sync.FollowHeads(ctx, user, []string{f.change}); err != nil || len(got) != 0 {
		t.Errorf("the agents' process = %+v, %v", got, err)
	}
}

// What is the user's or the agent's stays, told; once put away, the next time goes on.
func TestFollowHeadsLeavesWorkAlone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  func(t *testing.T, f *pubFixture)
		undo func(t *testing.T, f *pubFixture)
		want app.HeadStay
	}{
		"a changed file": {func(t *testing.T, f *pubFixture) { f.repo.Write("a.go", "being edited\n") },
			func(t *testing.T, f *pubFixture) { f.repo.Git("checkout", "-q", "--", "a.go") }, app.StayDirty},
		"a new file": {func(t *testing.T, f *pubFixture) { f.repo.Write("new.txt", "new\n") },
			func(t *testing.T, f *pubFixture) { os.Remove(filepath.Join(f.repo.Dir, "new.txt")) }, app.StayDirty},
		"the agent's turn": {func(t *testing.T, f *pubFixture) {
			f.rewrite(t, `UPDATE changes SET turn = 'agent'`)
		}, func(t *testing.T, f *pubFixture) {
			f.rewrite(t, `UPDATE changes SET turn = 'user'`)
		}, app.StayAgent},
		"a request under way": {func(t *testing.T, f *pubFixture) { f.request(t, "ask", "taken", "") },
			func(t *testing.T, f *pubFixture) { f.rewrite(t, `DELETE FROM agent_requests`) }, app.StayAgent},
		"a fix to accept": {func(t *testing.T, f *pubFixture) { f.request(t, "fix", "done", strings.Repeat("a", 40)) },
			// (as Tx.DropFixWorktree leaves it once discarded)
			func(t *testing.T, f *pubFixture) {
				f.rewrite(t, `UPDATE agent_requests SET worktree = NULL, accepted_oid = NULL`)
			}, app.StayFix},
		"a send not finished": {func(t *testing.T, f *pubFixture) { f.rewrite(t, `UPDATE outbox SET state = 'held'`) },
			func(t *testing.T, f *pubFixture) { f.rewrite(t, `UPDATE outbox SET state = 'done'`) }, app.StaySending},
		"a setting of the repository's": {func(t *testing.T, f *pubFixture) {
			gitRun(t, f.repo.Dir, "config", "core.sshCommand", "touch '"+filepath.Join(f.repo.Dir, "ran")+"' #")
		}, func(t *testing.T, f *pubFixture) {
			gitRun(t, f.repo.Dir, "config", "--unset", "core.sshCommand")
		}, app.StayLook},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := updatable(t)
			f.moveMain(t, "main1.txt")
			head := f.updateBranch(t, 1, "feat/x", "main")
			f.sync(t)
			tc.set(t, f)
			f.s = f.open(t)
			got := f.stays(t, tc.want)
			if tc.want == app.StayDirty && got.Files != 1 {
				t.Errorf("files = %d", got.Files)
			}
			if _, err := os.Stat(filepath.Join(f.repo.Dir, "ran")); err == nil {
				t.Error("the repository's command ran")
			}
			tc.undo(t, f)
			f.s = f.open(t)
			if got := f.followHeads(t); len(got) != 1 || !got[0].Moved || f.repo.OID("feat/x") != head {
				t.Errorf("put away: %+v", got)
			}
		})
	}
}

// request writes a request of the user's to the agent, as the store keeps it.
func (f *pubFixture) request(t *testing.T, kind, state, result string) {
	t.Helper()
	f.rewrite(t, `INSERT INTO agent_requests (id, change_id, kind, head_oid, state, worktree, result_oid, created_by, created_at, updated_at)
		VALUES ('req_01J0000000000000000000000A', ?, ?, ?, ?, '/w', nullif(?, ''), 'user:tui', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		f.change, kind, f.repo.OID("feat/x"), state, result)
}

// The setting off: nothing is fetched, and that GitHub is ahead is said.
func TestFollowHeadsTurnedOff(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	f.opts = append(f.opts, WithFollowBranch(false))
	f.sync(t)
	q := len(f.fake.Queries())
	f.stays(t, app.StayLook)
	if len(f.fake.Queries()) != q {
		t.Error("GitHub was asked")
	}
}

// Another's commit is told with its author, and GitHub is not asked again until the user
// reads again.
func TestFollowHeadsTellsWhoseCommits(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	local := f.repo.OID("feat/x")
	tree := gitRun(t, f.bare, "rev-parse", local+"^{tree}")
	one := gitRun(t, f.bare, "commit-tree", "-p", local, "-m", "one", tree)
	two := gitRun(t, f.bare, "commit-tree", "-p", one, "-m", "two", tree)
	gitRun(t, f.bare, "update-ref", "refs/heads/feat/x", two)
	f.onGitHub(1, two, gitRun(t, f.bare, "rev-parse", "refs/heads/main"))
	f.sync(t)
	(&ffWire{pubFixture: f}).answerHead(t, "OPEN", two, []string{local, one, two})
	got := f.stays(t, app.StayOthers)
	if got.Author != "octocat" || got.Commits != 2 {
		t.Errorf("whose = %+v", got)
	}
	q := len(f.fake.Queries())
	if again := f.stays(t, app.StayOthers); again.Author != "octocat" || len(f.fake.Queries()) != q {
		t.Errorf("again = %+v, %d queries", again, len(f.fake.Queries())-q)
	}
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	q = len(f.fake.Queries())
	if f.stays(t, app.StayOthers); len(f.fake.Queries()) == q {
		t.Error("read again by the user, GitHub was not asked")
	}
}

// Commits here GitHub has not, or a history rewritten there: left, and told.
func TestFollowHeadsDiverged(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	f.repo.Write("mine.txt", "mine\n")
	f.repo.Commit("not pushed")
	f.sync(t)
	f.stays(t, app.StayDiverged)
	// Only ahead: nothing to say.
	f.onGitHub(1, f.repo.OID("feat/x~1"), f.repo.OID("main"))
	f.sync(t)
	if got := f.followHeads(t); len(got) != 0 {
		t.Errorf("only ahead = %+v", got)
	}
}

// A base GitHub does not say is the default branch, nor is another change's head, is not
// taken in, whatever the repository says of origin/HEAD.
func TestFollowHeadsKnowsTheBase(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	gitRun(t, f.repo.Dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	f.pulls.SetDefaultBranch("trunk")
	f.sync(t)
	f.stays(t, app.StayLook)
	f.pulls.SetDefaultBranch("main")
	if got := f.followHeads(t); len(got) != 1 || !got[0].Moved {
		t.Errorf("the default branch = %+v", got)
	}
}

// What begins after the first look, while GitHub is read, stops it in time.
func TestFollowHeadsLooksAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		do   func(t *testing.T, f *pubFixture, s *Services)
		stay app.HeadStay // "": nothing told
	}{
		"a request to the agent": {func(t *testing.T, f *pubFixture, s *Services) {
			if _, err := s.Review.Request(ctx, user, app.RequestInput{Change: f.change, Kind: "ask", Note: "do it"}); err != nil {
				t.Error(err)
			}
		}, app.StayAgent},
		"a commit": {func(t *testing.T, f *pubFixture, _ *Services) {
			f.repo.Write("mine.txt", "mine\n")
			f.repo.Commit("now")
		}, ""},
		"a file saved": {func(t *testing.T, f *pubFixture, _ *Services) { f.repo.Write("a.go", "saved now\n") }, app.StayDirty},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := updatable(t)
			f.moveMain(t, "main1.txt")
			head := f.updateBranch(t, 1, "feat/x", "main")
			f.sync(t)
			other := f.s
			here := ""
			s, ht := f.hooked(t, func() {
				tc.do(t, f, other)
				here = f.here(t)
			})
			ht.armed = true
			got, err := s.Sync.FollowHeads(ctx, user, []string{f.change})
			if err != nil || here == "" {
				t.Fatalf("%v, the hook ran: %v", err, here != "")
			}
			if tc.stay == "" && len(got) != 0 || tc.stay != "" && (len(got) != 1 || got[0].Stay != tc.stay) {
				t.Errorf("followed = %+v, want %q", got, tc.stay)
			}
			if now := f.here(t); now != here || f.repo.OID("feat/x") == head {
				t.Errorf("moved:\n%s\n---\n%s", here, now)
			}
		})
	}
}

// A stack: the middle one has a file being edited, the lowest and the top go on; put away,
// it goes on too. Each takes in GitHub's branch under it, not the local one.
func TestFollowHeadsLayerByLayer(t *testing.T) {
	t.Parallel()
	f := stacked(t)
	f.register(t, "octo/hello")
	mid := filepath.Join(t.TempDir(), "mid")
	f.repo.Git("worktree", "add", "-q", mid, "feat/y")
	f.moveMain(t, "main1.txt")
	want := map[string]string{}
	for i, l := range [][2]string{{"feat/x", "main"}, {"feat/y", "feat/x"}, {"feat/z", "feat/y"}} {
		want[l[0]] = f.updateBranch(t, i+1, l[0], l[1])
	}
	f.s = f.open(t)
	for _, id := range f.ids {
		if _, err := f.s.Sync.SyncPR(ctx, user, id, app.SyncOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	editing := filepath.Join(mid, "a.go")
	if err := os.WriteFile(editing, []byte("being edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := f.repo.OID("feat/y")
	got := f.followHeads(t, f.ids[2], f.ids[0], f.ids[1])
	if len(got) != 3 || !got[0].Moved || got[0].Number != 1 || got[1].Stay != app.StayDirty || got[1].Number != 2 || !got[2].Moved || got[2].Number != 3 {
		t.Fatalf("followed = %+v", got)
	}
	if f.repo.OID("feat/x") != want["feat/x"] || f.repo.OID("feat/y") != was || f.repo.OID("feat/z") != want["feat/z"] {
		t.Error("the branches are not where they should be")
	}
	if b, err := os.ReadFile(editing); err != nil || string(b) != "being edited\n" {
		t.Errorf("the file edited = %q, %v", b, err)
	}
	gitRun(t, mid, "checkout", "-q", "--", "a.go")
	f.s = f.open(t) // (opened again: it goes on)
	if got := f.followHeads(t, f.ids...); len(got) != 1 || !got[0].Moved || got[0].Number != 2 || f.repo.OID("feat/y") != want["feat/y"] {
		t.Errorf("put away = %+v", got)
	}
}

// After Stop (yugao ending) no branch moves.
func TestFollowHeadsNotAfterStop(t *testing.T) {
	t.Parallel()
	f := updatable(t)
	f.moveMain(t, "main1.txt")
	f.updateBranch(t, 1, "feat/x", "main")
	f.sync(t)
	here := f.here(t)
	f.s.FastForward.Stop()
	if got := f.followHeads(t); len(got) != 0 || f.here(t) != here {
		t.Errorf("followed = %+v", got)
	}
}
