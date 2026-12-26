package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Bringing the branch to GitHub's after "Update branch" with no one asked
// (openspec/changes/archive/2026-12-26-send-all design-follow.md 3・8 章).

// followFixture is ffFixture with a commit of its own on feat/x (own.txt), checked out in
// work, and GitHub's main ahead of it (base): update is "Update branch" pressed there.
type followFixture struct {
	*ffFixture
	other, base, head string
}

func newFollow(t *testing.T) *followFixture {
	t.Helper()
	f := &followFixture{ffFixture: newFF(t)}
	f.other = filepath.Join(f.root, "other")
	gitIn(t, f.work, "switch", "-q", "feat/x")
	writeFile(t, filepath.Join(f.work, "own.txt"), "one\ntwo\nthree\n")
	gitIn(t, f.work, "add", "own.txt")
	f.local = commit(t, f.work, "mine")
	gitIn(t, f.work, "push", "-q", f.gh, "+feat/x", "main")
	gitIn(t, f.work, "config", "remote.origin.url", ffURL)
	gitIn(t, f.work, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	gitIn(t, f.work, "update-ref", baseRef, "refs/heads/main")
	gitIn(t, f.work, "update-ref", "refs/remotes/origin/feat/x", f.local)
	gitIn(t, f.other, "fetch", "-q", "origin")
	gitIn(t, f.other, "switch", "-q", "-C", "feat/x", f.local)
	gitIn(t, f.other, "branch", "-q", "-f", "main", "origin/main")
	f.moveMain(t, "base.txt", "base\n")
	return f
}

// moveMain puts one more commit on GitHub's main, writing file.
func (f *followFixture) moveMain(t *testing.T, file, text string) {
	t.Helper()
	gitIn(t, f.other, "switch", "-q", "main")
	writeFile(t, filepath.Join(f.other, file), text)
	gitIn(t, f.other, "add", file)
	f.base = commit(t, f.other, "main moves: "+file)
	gitIn(t, f.other, "push", "-q", "origin", "main")
	gitIn(t, f.other, "switch", "-q", "feat/x")
}

// update merges main into feat/x as GitHub does, and pushes it.
func (f *followFixture) update(t *testing.T) {
	t.Helper()
	gitIn(t, f.other, "merge", "-q", "--no-ff", "-m", "Merge branch 'main' into feat/x", "main")
	f.push(t)
}

// push is feat/x of other as it is now, GitHub's.
func (f *followFixture) push(t *testing.T) {
	t.Helper()
	gitIn(t, f.other, "push", "-q", "origin", "+feat/x")
	f.head = gitIn(t, f.other, "rev-parse", "feat/x")
}

func (f *followFixture) want() outbox.HeadFollowRequest {
	return outbox.HeadFollowRequest{ChangeID: "ch_1", Remote: "origin", Branch: "feat/x", Base: "main", URL: ffURL, Allowed: ffAllowed,
		LocalOID: f.local, HeadOID: f.head, BaseOID: f.base}
}

func (f *followFixture) follow() (int, error) {
	return f.repo.FollowPRHead(context.Background(), f.want(), nil)
}

// all is what a follow that does not go on leaves: the refs, HEAD, the index and the files.
func (f *followFixture) all(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{gitIn(t, f.work, "symbolic-ref", "HEAD"), gitIn(t, f.work, "for-each-ref", "refs/heads/", "refs/tags/", "refs/yugao/"),
		gitIn(t, f.work, "ls-files", "-s"), gitIn(t, f.work, "-c", "core.hooksPath=/nowhere", "status", "--porcelain", "--ignored")}, "\n")
}

func onDisk(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func TestFollowHeadTakesTheBaseIn(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	marker := filepath.Join(f.root, "ran")
	for _, h := range []string{"reference-transaction", "post-merge", "post-checkout", "post-index-change", "pre-auto-gc"} {
		hook(t, filepath.Join(f.work, ".git"), h, "touch "+marker)
	}
	f.update(t)
	f.moveMain(t, "more.txt", "more\n")
	f.update(t) // pressed twice
	n, err := f.follow()
	if err != nil || n != 4 {
		t.Fatalf("FollowHead = %d, %v (two merges and two commits of main)", n, err)
	}
	if onDisk(marker) {
		t.Error("a hook of the repository ran")
	}
	if err := os.RemoveAll(filepath.Join(f.work, ".git", "hooks")); err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{"HEAD": f.head, "refs/heads/feat/x": f.head, baseRef: f.base, "refs/remotes/origin/feat/x": f.head} {
		if got := gitIn(t, f.work, "rev-parse", ref); got != want {
			t.Errorf("%s = %s, want %s", ref, got, want)
		}
	}
	if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
		t.Errorf("status = %q", st)
	}
	// The change's own diff has nothing of the base's.
	if d := gitIn(t, f.work, "diff", "--name-only", baseRef+"...HEAD"); d != "own.txt" {
		t.Errorf("the diff has %q", d)
	}
	f.noIncoming(t)
	// Nothing new: nothing done.
	f.local = f.head
	if n, err := f.follow(); n != 0 || err != nil {
		t.Errorf("again = %d, %v", n, err)
	}
}

func TestFollowHeadNotCheckedOut(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	gitIn(t, f.work, "switch", "-q", "main")
	writeFile(t, filepath.Join(f.work, "a.txt"), "being edited\n") // another branch's work tree
	gitIn(t, f.work, "update-ref", "-d", baseRef)
	gitIn(t, f.work, "update-ref", "-d", "refs/remotes/origin/feat/x")
	f.update(t)
	if n, err := f.follow(); err != nil || n != 2 {
		t.Fatalf("FollowHead = %d, %v", n, err)
	}
	if got := f.branch(t); got != f.head {
		t.Errorf("feat/x = %s", got)
	}
	if onDisk(filepath.Join(f.work, "base.txt")) || gitIn(t, f.work, "rev-parse", baseRef) != f.base {
		t.Error("the files moved, or the base's ref was not made")
	}
	if out := gitIn(t, f.work, "for-each-ref", "refs/remotes/origin/feat/x"); out != "" {
		t.Errorf("a ref for the head was made: %s", out)
	}
}

// Each of 3.2 taken away: the branch and the files stay.
func TestFollowHeadTakesOnlyMergesOfTheBase(t *testing.T) {
	t.Parallel()
	tree := func(t *testing.T, f *followFixture, rev string) string {
		return gitIn(t, f.other, "rev-parse", rev+"^{tree}")
	}
	made := func(t *testing.T, f *followFixture, tree string, parents ...string) {
		args := []string{"commit-tree", "-m", "Merge branch 'main' into feat/x", tree}
		for _, p := range parents {
			args = append(args, "-p", gitIn(t, f.other, "rev-parse", p))
		}
		gitIn(t, f.other, "reset", "-q", "--hard", gitIn(t, f.other, args...))
		f.push(t)
	}
	for name, tc := range map[string]struct {
		set  func(t *testing.T, f *followFixture)
		want outbox.FFReason
	}{
		"a merge with a line written by hand": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.other, "merge", "-q", "--no-ff", "--no-commit", "main")
			writeFile(t, filepath.Join(f.other, "base.txt"), "base\nby hand\n")
			gitIn(t, f.other, "add", "base.txt")
			commit(t, f.other, "Merge branch 'main' into feat/x")
			f.push(t)
		}, outbox.FFNotOnlyBase},
		"a conflict someone settled": {func(t *testing.T, f *followFixture) {
			f.moveMain(t, "own.txt", "main's\n")
			gitIn(t, f.other, "merge", "-q", "--no-ff", "-X", "ours", "-m", "Merge branch 'main' into feat/x", "main")
			f.push(t)
		}, outbox.FFNotOnlyBase},
		"a plain commit": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.other, "x.txt"), "x\n")
			gitIn(t, f.other, "add", "x.txt")
			commit(t, f.other, "Merge branch 'main' into feat/x")
			f.push(t)
		}, outbox.FFNotOnlyBase},
		"a plain commit below the merge": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.other, "x.txt"), "x\n")
			gitIn(t, f.other, "add", "x.txt")
			commit(t, f.other, "x")
			f.update(t)
		}, outbox.FFNotOnlyBase},
		"written as GitHub": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.other, "x.txt"), "x\n")
			gitIn(t, f.other, "add", "x.txt")
			gitIn(t, f.other, "-c", "user.name=GitHub", "-c", "user.email=noreply@github.com", "commit", "-q", "-m", "Merge branch 'main' into feat/x")
			f.push(t)
		}, outbox.FFNotOnlyBase},
		"three parents": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.other, "merge", "-q", "--no-ff", "-m", "m", "main")
			made(t, f, tree(t, f, "HEAD"), f.local, "main", "main~1")
		}, outbox.FFNotOnlyBase},
		"the parents the other way round": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.other, "merge", "-q", "--no-ff", "-m", "m", "main")
			made(t, f, tree(t, f, "HEAD"), "main", f.local)
		}, outbox.FFNotOnlyBase},
		"a merge of another branch": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.other, "switch", "-q", "-c", "topic", "main")
			writeFile(t, filepath.Join(f.other, "topic.txt"), "t\n")
			gitIn(t, f.other, "add", "topic.txt")
			commit(t, f.other, "topic")
			gitIn(t, f.other, "switch", "-q", "feat/x")
			gitIn(t, f.other, "merge", "-q", "--no-ff", "-m", "Merge branch 'main' into feat/x", "topic")
			f.push(t)
		}, outbox.FFNotOnlyBase},
		"rewritten": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.other, "reset", "-q", "--hard", "main")
			writeFile(t, filepath.Join(f.other, "own.txt"), "one\n")
			gitIn(t, f.other, "add", "own.txt")
			commit(t, f.other, "mine, rebased")
			f.push(t)
		}, outbox.FFDiverged},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFollow(t)
			tc.set(t, f)
			before := f.all(t)
			if n, err := f.follow(); reason(err) != tc.want || n != 0 {
				t.Errorf("FollowHead = %d, %v, want %s", n, err, tc.want)
			}
			if got := f.all(t); got != before {
				t.Errorf("the repository changed:\n%s\n---\n%s", before, got)
			}
		})
	}
}

// What the repository says of its history, attributes and merge drivers does not make a
// hand-written merge pass for one of the base alone.
func TestFollowHeadIsNotToldWhatToSee(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(t *testing.T, f *followFixture, clean string){
		"a replaced commit": func(t *testing.T, f *followFixture, clean string) {
			gitIn(t, f.work, "fetch", "-q", f.gh, "feat/x")
			gitIn(t, f.work, "fetch", "-q", f.other, "clean")
			gitIn(t, f.work, "replace", f.head, clean)
		},
		"grafts": func(t *testing.T, f *followFixture, clean string) {
			writeFile(t, filepath.Join(f.work, ".git", "info", "grafts"), f.head+" "+f.local+" "+f.base+"\n")
		},
		"a driver that takes GitHub's": func(t *testing.T, f *followFixture, clean string) {
			gitIn(t, f.work, "config", "merge.theirs.driver", "touch "+filepath.Join(f.root, "ran")+"; cp %B %A")
			writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "* merge=theirs\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFollow(t)
			f.moveMain(t, "own.txt", "main's\ntwo\nthree\n")
			gitIn(t, f.other, "merge", "-q", "--no-ff", "-X", "theirs", "-m", "m", "main")
			gitIn(t, f.other, "branch", "clean")
			clean := gitIn(t, f.other, "rev-parse", "HEAD")
			writeFile(t, filepath.Join(f.other, "evil.txt"), "evil\n")
			if strings.HasPrefix(name, "a driver") {
				writeFile(t, filepath.Join(f.other, "evil.txt"), "")
			}
			gitIn(t, f.other, "add", "evil.txt")
			gitIn(t, f.other, "commit", "-q", "--amend", "-m", "Merge branch 'main' into feat/x")
			f.push(t)
			set(t, f, clean)
			before := f.branch(t)
			if _, err := f.follow(); reason(err) != outbox.FFNotOnlyBase {
				t.Errorf("err = %v", err)
			}
			if f.branch(t) != before || onDisk(filepath.Join(f.work, "evil.txt")) || onDisk(filepath.Join(f.root, "ran")) {
				t.Error("it moved, or the driver ran")
			}
		})
	}
}

// Each of 3.1 taken away before it begins.
func TestFollowHeadStops(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set   func(t *testing.T, f *followFixture)
		want  outbox.FFReason
		files int
	}{
		"changed files": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, "own.txt"), "mine\n")
			writeFile(t, filepath.Join(f.work, "a.txt"), "staged\n")
			gitIn(t, f.work, "add", "a.txt")
		}, outbox.FFDirty, 2},
		"a new file":   {func(t *testing.T, f *followFixture) { writeFile(t, filepath.Join(f.work, "new.txt"), "n\n") }, outbox.FFDirty, 1},
		"a new folder": {func(t *testing.T, f *followFixture) { writeFile(t, filepath.Join(f.work, "d/new.txt"), "n\n") }, outbox.FFDirty, 1},
		"a merge halfway": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "MERGE_HEAD"), f.local+"\n")
		}, outbox.FFInProgress, 0},
		"a change git is told not to see": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "update-index", "--assume-unchanged", "own.txt")
			writeFile(t, filepath.Join(f.work, "own.txt"), "mine\n")
		}, outbox.FFCannotTell, 0},
		"a file skipped that is there": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "update-index", "--skip-worktree", "own.txt")
			writeFile(t, filepath.Join(f.work, "own.txt"), "mine\n")
		}, outbox.FFCannotTell, 0},
		"new files not shown by a setting": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "config", "status.showUntrackedFiles", "no")
			writeFile(t, filepath.Join(f.work, "new.txt"), "n\n")
		}, outbox.FFDirty, 1},
		"a submodule checked out": {func(t *testing.T, f *followFixture) {
			sub := filepath.Join(f.work, "sub")
			gitIn(t, f.root, "init", "-q", sub)
			writeFile(t, filepath.Join(sub, "s.txt"), "s\n")
			gitIn(t, sub, "add", "s.txt")
			commit(t, sub, "s")
			gitIn(t, f.work, "add", "sub")
			f.local = commit(t, f.work, "a submodule")
			gitIn(t, f.work, "push", "-q", f.gh, "feat/x")
			gitIn(t, f.other, "pull", "-q", "--ff-only", "origin", "feat/x")
		}, outbox.FFCannotTell, 0},
		"a connection's setting": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "config", "core.sshCommand", "touch "+filepath.Join(f.root, "ran")+" #")
		}, outbox.FFNeedsConfirm, 0},
		"where git-lfs asks": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "config", "remote.origin.lfsurl", "https://lfs.example/x")
		}, outbox.FFNeedsConfirm, 0},
		"which remote git-lfs asks": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "config", "remote.lfsdefault", "other")
		}, outbox.FFNeedsConfirm, 0},
		"a filter in the repository": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "config", "filter.x.smudge", "touch "+filepath.Join(f.root, "ran"))
		}, outbox.FFSettings, 0},
		"a shallow repository": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "shallow"), gitIn(t, f.work, "rev-parse", "main")+"\n")
		}, outbox.FFCannotTell, 0},
		"the base's ref names another": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "symbolic-ref", baseRef, "refs/heads/main")
		}, outbox.FFUnsafeWorktree, 0},
		"the base's ref went apart": {func(t *testing.T, f *followFixture) {
			gitIn(t, f.work, "update-ref", baseRef, gitIn(t, f.work, "commit-tree", "-m", "apart", "HEAD^{tree}"))
		}, outbox.FFCannotTell, 0},
		"a commit made here": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, "own.txt"), "more\n")
			gitIn(t, f.work, "add", "own.txt")
			f.local = commit(t, f.work, "not pushed")
		}, outbox.FFDiverged, 0},
		"an ignored file in the way": {func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), "base.txt\n")
			writeFile(t, filepath.Join(f.work, "base.txt"), "a secret\n")
		}, outbox.FFPathExists, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFollow(t)
			tc.set(t, f)
			f.update(t)
			before := f.all(t)
			n, err := f.follow()
			if reason(err) != tc.want || n != 0 {
				t.Fatalf("FollowHead = %d, %v, want %s", n, err, tc.want)
			}
			if s := new(outbox.FFStop); errors.As(err, &s) && s.Files != tc.files {
				t.Errorf("files = %d, want %d", s.Files, tc.files)
			}
			if got := f.all(t); got != before {
				t.Errorf("the repository changed:\n%s\n---\n%s", before, got)
			}
			if onDisk(filepath.Join(f.root, "ran")) {
				t.Error("a command of the repository's ran")
			}
		})
	}
}

// What the user does after all was looked at, right before git writes the files, is not lost.
func TestFollowHeadMeanwhile(t *testing.T) {
	t.Parallel()
	save := func(name string) func(*testing.T, *followFixture) {
		return func(t *testing.T, f *followFixture) { writeFile(t, filepath.Join(f.work, name), "saved now\n") }
	}
	saved := func(name string) func(*testing.T, *followFixture) {
		return func(t *testing.T, f *followFixture) {
			if b, err := os.ReadFile(filepath.Join(f.work, name)); err != nil || string(b) != "saved now\n" {
				t.Errorf("%s = %q, %v", name, b, err)
			}
		}
	}
	// at: which git of the move it comes before.
	for _, at := range []string{"index-pack", "merge"} {
		for name, tc := range map[string]struct {
			do, check func(*testing.T, *followFixture)
		}{
			"a file the merge changes is saved": {save("a.txt"), saved("a.txt")},
			"a new file where one is added":     {save("base.txt"), saved("base.txt")},
			"a commit": {func(t *testing.T, f *followFixture) {
				writeFile(t, filepath.Join(f.work, "a.txt"), "saved now\n")
				gitIn(t, f.work, "add", "a.txt")
				if at == "index-pack" {
					commit(t, f.work, "now")
				}
			}, saved("a.txt")},
			"another branch": {func(t *testing.T, f *followFixture) {
				gitIn(t, f.work, "switch", "-q", "main")
			}, func(t *testing.T, f *followFixture) {
				if onDisk(filepath.Join(f.work, "base.txt")) {
					t.Error("main's work tree was changed")
				}
			}},
		} {
			if at == "merge" && name == "another branch" {
				continue // HEAD is locked by then (TestFastForwardHeadMovesMeanwhile)
			}
			t.Run(at+": "+name, func(t *testing.T) {
				t.Parallel()
				f := newFollow(t)
				f.moveMain(t, "a.txt", "main's\n")
				f.update(t)
				did := false
				f.repo.beforeGit = func(args []string) {
					if !did && slices.Contains(args, at) {
						did = true
						tc.do(t, f)
					}
				}
				_, err := f.follow()
				if !did {
					t.Fatal("no such git ran")
				}
				tc.check(t, f)
				if err == nil || reason(err) == outbox.FFHalfMoved || f.branch(t) == f.head {
					t.Errorf("err = %v; the branch is at %s", err, f.branch(t))
				}
				f.noIncoming(t)
			})
		}
	}
}

// The caller's own conditions are asked after the fetch, before anything is moved.
func TestFollowHeadAsksAgain(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	f.update(t)
	refs := gitIn(t, f.work, "for-each-ref", "refs/heads/", "refs/remotes/")
	no := errors.New("the agent began")
	fetched := false
	f.repo.beforeGit = func(args []string) { fetched = fetched || slices.Contains(args, "fetch") }
	_, err := f.repo.FollowPRHead(context.Background(), f.want(), func(context.Context) error {
		if !fetched {
			t.Error("asked before the fetch")
		}
		return no
	})
	if !errors.Is(err, no) || gitIn(t, f.work, "for-each-ref", "refs/heads/", "refs/remotes/") != refs {
		t.Errorf("err = %v, or refs moved", err)
	}
	f.noIncoming(t)
}

func TestFollowHeadStepsAreBounded(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	for i := range outbox.MaxFollowMerges {
		f.moveMain(t, "n.txt", strconv.Itoa(i))
		gitIn(t, f.other, "merge", "-q", "--no-ff", "-m", "m", "main")
	}
	f.push(t)
	good := f.want()
	f.moveMain(t, "n.txt", "last")
	f.update(t)
	if _, err := f.follow(); reason(err) != outbox.FFNotOnlyBase {
		t.Errorf("%d merges: %v", outbox.MaxFollowMerges+1, err)
	}
	gitIn(t, f.other, "reset", "-q", "--hard", good.HeadOID)
	f.push(t)
	if _, err := f.follow(); err != nil {
		t.Errorf("%d merges: %v", outbox.MaxFollowMerges, err)
	}
}

func TestFollowHeadRefusesValuesOfNoForm(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	f.update(t)
	for name, edit := range map[string]func(*outbox.HeadFollowRequest){
		"remote":      func(r *outbox.HeadFollowRequest) { r.Remote = "--upload-pack=x" },
		"branch":      func(r *outbox.HeadFollowRequest) { r.Branch = "a b" },
		"base":        func(r *outbox.HeadFollowRequest) { r.Base = "+main:refs/heads/main" },
		"the same":    func(r *outbox.HeadFollowRequest) { r.Base = r.Branch },
		"local":       func(r *outbox.HeadFollowRequest) { r.LocalOID = "HEAD" },
		"head":        func(r *outbox.HeadFollowRequest) { r.HeadOID = "-x" },
		"base commit": func(r *outbox.HeadFollowRequest) { r.BaseOID = "" },
		"change":      func(r *outbox.HeadFollowRequest) { r.ChangeID = "../x" },
		"url":         func(r *outbox.HeadFollowRequest) { r.URL = "ext::sh -c x" },
		"allowed":     func(r *outbox.HeadFollowRequest) { r.Allowed = nil },
	} {
		r := f.want()
		edit(&r)
		if _, err := f.repo.FollowPRHead(context.Background(), r, nil); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	r := f.want()
	r.HeadOID = f.base
	if _, err := f.repo.FollowPRHead(context.Background(), r, nil); reason(err) != outbox.FFRemoteMoved {
		t.Errorf("another head: %v", err)
	}
	if f.branch(t) != f.local {
		t.Error("the branch moved")
	}
}
