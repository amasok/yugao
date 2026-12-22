//go:build unix

package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// plainFile fails the test unless p is a regular file, not a link.
func plainFile(t *testing.T, p string) string {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("%s is not a plain file: %v %v", filepath.Base(p), fi, err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A branch that is only in packed-refs is removed from the repository's own file, and the
// other packed refs stay.
func TestAttackDeletePackedBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	gitIn(t, f.work, "branch", "gone", f.head)
	gitIn(t, f.work, "branch", "kept", f.head)
	gitIn(t, f.work, "tag", "v1", f.head)
	gitIn(t, f.work, "pack-refs", "--all", "--prune")
	if why, err := f.repo.DeleteBranchIf(ctx, "gone", f.head); err != nil || why != "" {
		t.Fatalf("%q %v", why, err)
	}
	packed := plainFile(t, filepath.Join(f.work, ".git", "packed-refs"))
	if strings.Contains(packed, "refs/heads/gone") {
		t.Error("the branch is still packed")
	}
	for _, ref := range []string{"refs/heads/kept", "refs/heads/main", "refs/tags/v1"} {
		if !strings.Contains(packed, ref) {
			t.Errorf("%s is gone from packed-refs", ref)
		}
	}
	if f.branchThere(t, "gone") || !f.branchThere(t, "kept") {
		t.Error("the wrong branches")
	}
}

// A branch only in packed-refs is moved, checked out or not.
func TestAttackFastForwardPackedOnly(t *testing.T) {
	t.Parallel()
	for _, checkedOut := range []bool{false, true} {
		f := newFF(t)
		if checkedOut {
			gitIn(t, f.work, "switch", "-q", "feat/x")
		}
		gitIn(t, f.work, "pack-refs", "--all", "--prune")
		if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
			t.Fatal(err)
		}
		if got := f.branch(t); got != f.remote {
			t.Errorf("checked out %v: feat/x = %s", checkedOut, got)
		}
		plainFile(t, filepath.Join(f.work, ".git", "packed-refs"))
		f.noIncoming(t)
	}
}

// reflogs is what a move leaves behind: the reflogs' words and ORIG_HEAD.
func reflogs(t *testing.T, wt string) string {
	t.Helper()
	var b strings.Builder
	for _, ref := range []string{"HEAD", "refs/heads/feat/x"} {
		c := exec.Command("git", "-C", wt, "reflog", "show", "--format=%H %gs", ref, "--")
		out, _ := c.Output()
		lines := strings.SplitN(string(out), "\n", 2)
		b.WriteString(ref + ": " + lines[0] + "\n")
	}
	out, _ := exec.Command("git", "-C", wt, "rev-parse", "-q", "--verify", "ORIG_HEAD").Output()
	b.WriteString("ORIG_HEAD: " + string(out))
	return b.String()
}

// The reflogs are those git merge --ff-only leaves in the same repository, also with
// reflogs turned off and in a bare repository with a linked worktree (whose config has no
// core.logAllRefUpdates, and where git in the worktree writes reflogs all the same).
func TestAttackFastForwardReflogsAsGitMerge(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(t *testing.T, f *ffFixture){
		"reflogs off": func(t *testing.T, f *ffFixture) {
			gitIn(t, f.work, "config", "core.logAllRefUpdates", "false")
			if err := os.RemoveAll(filepath.Join(f.work, ".git", "logs")); err != nil {
				t.Fatal(err)
			}
		},
		"bare with a linked worktree": func(t *testing.T, f *ffFixture) {
			gitIn(t, f.work, "config", "--unset", "core.logAllRefUpdates")
			gitIn(t, f.work, "config", "core.bare", "true")
		},
		"linked worktree": func(*testing.T, *ffFixture) {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got [2]string
			for i := range got {
				f := newFF(t)
				wt := filepath.Join(f.root, "wt")
				gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
				set(t, f)
				if i == 0 {
					gitIn(t, wt, "fetch", "-q", f.gh, "feat/x")
					gitIn(t, wt, "merge", "-q", "--ff-only", f.remote)
				} else {
					RedirectRepoForTests(t, wt, ffURL, f.gh)
					r, err := Open(context.Background(), osEnv, wt)
					if err != nil {
						t.Fatal(err)
					}
					f.repo = r
					if err := r.FastForward(context.Background(), f.req(t)); err != nil {
						t.Fatal(err)
					}
				}
				got[i] = reflogs(t, wt)
			}
			if got[0] != got[1] {
				t.Errorf("git merge leaves\n%s\nyugao leaves\n%s", got[0], got[1])
			}
		})
	}
}

// A repository of SHA-256 objects is fast-forwarded.
func TestAttackFastForwardSHA256(t *testing.T) {
	t.Parallel()
	for _, checkedOut := range []bool{false, true} {
		isolate(t)
		root, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		f := &ffFixture{root: root, work: filepath.Join(root, "work"), gh: filepath.Join(root, "gh.git")}
		gitIn(t, root, "init", "-q", "--object-format=sha256", f.work)
		gitIn(t, root, "init", "-q", "--bare", "--object-format=sha256", f.gh)
		writeFile(t, filepath.Join(f.work, "a.txt"), "a\n")
		gitIn(t, f.work, "add", ".")
		f.local = commit(t, f.work, "first")
		gitIn(t, f.work, "switch", "-q", "-c", "feat/x")
		writeFile(t, filepath.Join(f.work, "added.txt"), "suggested\n")
		gitIn(t, f.work, "add", ".")
		f.remote = commit(t, f.work, "next")
		gitIn(t, f.work, "push", "-q", f.gh, "feat/x")
		gitIn(t, f.work, "reset", "-q", "--hard", f.local)
		if !checkedOut {
			gitIn(t, f.work, "switch", "-q", "main")
		}
		RedirectRepoForTests(t, f.work, ffURL, f.gh)
		if f.repo, err = Open(context.Background(), osEnv, f.work); err != nil {
			t.Fatal(err)
		}
		if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
			t.Fatalf("checked out %v: %v", checkedOut, err)
		}
		if got := f.branch(t); got != f.remote {
			t.Errorf("feat/x = %s", got)
		}
		if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
			t.Errorf("status: %s", st)
		}
		f.noIncoming(t)
	}
}

// A shallow repository's worktree is looked at and removed.
func TestAttackCleanupShallow(t *testing.T) {
	t.Parallel()
	isolate(t)
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src, work, tree := filepath.Join(root, "src"), filepath.Join(root, "work"), filepath.Join(root, "tree")
	gitIn(t, root, "init", "-q", src)
	writeFile(t, filepath.Join(src, "a.txt"), "a\n")
	gitIn(t, src, "add", ".")
	commit(t, src, "first")
	commit(t, src, "second")
	gitIn(t, root, "clone", "-q", "--depth=1", "file://"+src, work)
	gitIn(t, work, "worktree", "add", "-q", "-b", "feat/a", tree)
	head := gitIn(t, tree, "rev-parse", "HEAD")
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := r.RemoveWorktree(ctx, review.RemoveAsk{Path: tree, Branch: "feat/a", Head: head}); err != nil || c.Reason != "" || there(tree) {
		t.Fatalf("%+v %v", c, err)
	}
	if why, err := r.DeleteBranchIf(ctx, "feat/a", head); err != nil || why != "" {
		t.Fatalf("%q %v", why, err)
	}
	if !there(filepath.Join(work, ".git", "shallow")) {
		t.Error("the shallow file is gone")
	}
}

// A shallow repository is not fast-forwarded (the temporary repository of the fetch does
// not have the commits it cut): it stops with nothing changed.
func TestAttackFastForwardShallow(t *testing.T) {
	t.Parallel()
	isolate(t)
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &ffFixture{root: root, work: filepath.Join(root, "work"), gh: filepath.Join(root, "gh.git")}
	seed := filepath.Join(root, "seed")
	gitIn(t, root, "init", "-q", "--bare", f.gh)
	gitIn(t, root, "init", "-q", seed)
	writeFile(t, filepath.Join(seed, "a.txt"), "a\n")
	gitIn(t, seed, "add", ".")
	commit(t, seed, "first")
	f.local = commit(t, seed, "second")
	gitIn(t, seed, "push", "-q", f.gh, "HEAD:refs/heads/feat/x")
	gitIn(t, root, "clone", "-q", "--depth=1", "-b", "feat/x", "file://"+f.gh, f.work)
	writeFile(t, filepath.Join(seed, "added.txt"), "suggested\n")
	gitIn(t, seed, "add", ".")
	f.remote = commit(t, seed, "third")
	gitIn(t, seed, "push", "-q", f.gh, "HEAD:refs/heads/feat/x")
	RedirectRepoForTests(t, f.work, ffURL, f.gh)
	if f.repo, err = Open(ctx, osEnv, f.work); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.FastForward(ctx, f.req(t)); reason(err) == "" {
		t.Errorf("err = %v", err)
	}
	if got := f.branch(t); got != f.local {
		t.Errorf("feat/x = %s", got)
	}
	if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
		t.Errorf("status: %s", st)
	}
}

// A fix's worktree takes the main work tree's sparse checkout from its config.worktree,
// as git worktree add does.
func TestAttackFixWorktreeSparseFromWorktreeConfig(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"cone":     {"sparse-checkout", "set", "--cone", "in"},
		"non-cone": {"sparse-checkout", "set", "--no-cone", "/a.txt", "/in/"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newFixRepo(t, nil)
			writeFile(t, filepath.Join(f.work, "in", "i.txt"), "i\n")
			writeFile(t, filepath.Join(f.work, "out", "o.txt"), "o\n")
			gitIn(t, f.work, "add", ".")
			f.head = commit(t, f.work, "folders")
			gitIn(t, f.work, args...)
			if got := gitIn(t, f.work, "config", "--worktree", "core.sparseCheckout"); got != "true" {
				t.Fatalf("core.sparseCheckout in config.worktree = %q", got)
			}
			// What git itself does.
			plain := filepath.Join(f.work, ".worktrees", "plain")
			gitIn(t, f.work, "worktree", "add", "-q", "-b", "plain", plain, f.head)
			if there(filepath.Join(plain, "out", "o.txt")) {
				t.Skip("this git does not give a new worktree the sparse checkout")
			}
			f.add(t)
			if there(filepath.Join(f.path, "out", "o.txt")) {
				t.Error("a file outside the sparse checkout was written")
			}
			if !there(filepath.Join(f.path, "in", "i.txt")) {
				t.Error("a file inside the sparse checkout was not written")
			}
			if dirty, err := f.repo.FixDirty(ctx, f.path); err != nil || dirty {
				t.Errorf("dirty %v %v", dirty, err)
			}
		})
	}
}

// core.autocrlf: the files of a fix's worktree are written with CRLF, and neither it nor a
// merged worktree counts as changed for that.
func TestAttackAutocrlf(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("fix worktree", func(t *testing.T) {
		t.Parallel()
		f := newFixRepo(t, nil)
		gitIn(t, f.work, "config", "core.autocrlf", "true")
		f.add(t)
		if b, _ := os.ReadFile(filepath.Join(f.path, "a.txt")); string(b) != "a\r\n" {
			t.Errorf("a.txt = %q", b)
		}
		if dirty, err := f.repo.FixDirty(ctx, f.path); err != nil || dirty {
			t.Errorf("dirty %v %v", dirty, err)
		}
	})
	t.Run("cleanup", func(t *testing.T) {
		t.Parallel()
		f := newCleanFixture(t)
		gitIn(t, f.work, "config", "core.autocrlf", "true")
		if err := os.Remove(filepath.Join(f.tree, "b.txt")); err != nil {
			t.Fatal(err)
		}
		gitIn(t, f.tree, "checkout", "-q", "--", "b.txt")
		if b, _ := os.ReadFile(filepath.Join(f.tree, "b.txt")); string(b) != "b\r\n" {
			t.Fatalf("b.txt = %q", b)
		}
		if c, err := f.repo.RemoveWorktree(ctx, f.ask()); err != nil || c.Reason != "" || there(f.tree) {
			t.Fatalf("%+v %v", c, err)
		}
	})
}

// When the branch cannot be written at the end, the files go back, and the user's
// untracked and ignored files stay, also in a folder the commits made. A file of the
// commits the user changed meanwhile stays, with a reason said.
func TestAttackFastForwardRollbackKeepsFiles(t *testing.T) {
	t.Parallel()
	for _, changed := range []bool{false, true} {
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), "*.env\n")
		// GitHub's branch also adds dir/new.txt.
		other := filepath.Join(f.root, "other")
		writeFile(t, filepath.Join(other, "dir", "new.txt"), "new\n")
		gitIn(t, other, "add", ".")
		f.remote = commit(t, other, "more")
		gitIn(t, other, "push", "-q", "origin", "feat/x")
		writeFile(t, filepath.Join(f.work, "note.txt"), "untracked\n")
		writeFile(t, filepath.Join(f.work, "local.env"), "ignored\n")
		r := f.req(t)
		f.repo.beforeGit = func(args []string) {
			switch {
			case slices.Contains(args, "merge"):
				_ = os.Remove(filepath.Join(f.work, ".git", "refs", "heads", "feat", "x.lock"))
			case slices.Contains(args, "read-tree"):
				writeFile(t, filepath.Join(f.work, "dir", "secret.env"), "ignored\n")
				if changed {
					writeFile(t, filepath.Join(f.work, "added.txt"), "mine\n")
				}
			}
		}
		err := f.repo.FastForward(context.Background(), r)
		want := outbox.FFFailed
		if changed {
			want = outbox.FFHalfMoved
		}
		if reason(err) != want {
			t.Fatalf("err = %v", err)
		}
		if got := f.branch(t); got != f.local {
			t.Errorf("feat/x = %s", got)
		}
		for _, p := range []string{"note.txt", "local.env", "dir/secret.env"} {
			if !there(filepath.Join(f.work, p)) {
				t.Errorf("changed %v: %s is gone", changed, p)
			}
		}
		if changed {
			if b, _ := os.ReadFile(filepath.Join(f.work, "added.txt")); string(b) != "mine\n" {
				t.Errorf("added.txt = %q", b)
			}
			if !strings.Contains(err.Error(), "added.txt, dir/new.txt") {
				t.Errorf("the files left are not told: %v", err)
			}
		} else if there(filepath.Join(f.work, "added.txt")) || there(filepath.Join(f.work, "dir", "new.txt")) {
			t.Error("the files did not go back")
		} else if st := gitIn(t, f.work, "status", "--porcelain", "--untracked-files=no"); st != "" {
			t.Errorf("status: %s", st)
		}
	}
}

// Values and subsections of the repository's own settings that are copied cannot add a
// section or a line to the config git is given.
func TestAttackSettingsInjection(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	ctx := context.Background()
	const payload = "\n[filter \"x\"]\n\tclean = evil\n"
	want := [][2]string{
		{"core.excludesfile", "a\"" + payload},
		{"core.attributesfile", "b\\" + payload},
		{"user.name", "é 名前 ; # \r"},
		{"user.email", "a\r\n\tb\\\"\\n"},
		{"remote.a\"]\\ [filter \"x.url", "u" + payload},
		{"remote.o.r.i.g.url", "\\"},
		{"branch.b\"\\]#;.merge", "refs/heads/\t x "},
		{"branch.é.ü.remote", "\""},
	}
	for _, kv := range want {
		gitIn(t, f.work, "config", "--replace-all", kv[0], kv[1])
	}
	s, err := f.repo.readSettings(ctx, f.repo.common, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(f.root, "made")
	writeFile(t, cfg, s.text(f.repo.common))
	raw, err := exec.Command("git", "config", "--file", cfg, "--list", "-z").Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	// As git reads the repository's own file (git 2.42 does not read back a carriage
	// return it wrote).
	for _, kv := range want {
		out, err := exec.Command("git", "-C", f.work, "config", "-z", "--get", kv[0]).Output()
		if err != nil {
			t.Fatal(err)
		}
		if read := strings.TrimSuffix(string(out), "\x00"); !slices.Contains(got, kv[0]+"\n"+read) {
			t.Errorf("%q is not among them: %q", []string{kv[0], read}, got)
		}
	}
	for _, x := range got {
		if strings.HasPrefix(x, "filter.") {
			t.Errorf("added: %q", x)
		}
	}
}

// A change of the same size made in the moment the index was written (the file's time is
// the index's, and nothing else of it tells) is seen before a fast-forward: the copy of
// the index git reads has the index's time, so git reads the file again.
func TestAttackFastForwardSeesRacyChange(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	gitIn(t, f.work, "config", "core.trustctime", "false")
	gitIn(t, f.work, "config", "core.checkStat", "minimal")
	r := f.req(t)
	at := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	p, index := filepath.Join(f.work, "a.txt"), filepath.Join(f.work, ".git", "index")
	touch := func(path string) {
		t.Helper()
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	touch(p)
	gitIn(t, f.work, "update-index", "-q", "--refresh")
	writeFile(t, p, "b\n")
	touch(p)
	touch(index)
	if err := f.repo.FastForward(context.Background(), r); reason(err) != outbox.FFDirty {
		t.Errorf("err = %v", err)
	}
	if got := f.branch(t); got != f.local {
		t.Errorf("feat/x = %s", got)
	}
}

// While the files move, another process cannot move the branch, and what it stages stays.
func TestAttackFastForwardOtherProcess(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	r := f.req(t)
	var moved error
	ran := false
	f.repo.beforeGit = func(args []string) {
		if !slices.Contains(args, "merge") {
			return
		}
		ran = true
		next := gitIn(t, f.work, "commit-tree", "-p", f.local, "-m", "other", f.local+"^{tree}")
		moved = exec.Command("git", "-C", f.work, "update-ref", "refs/heads/feat/x", next).Run()
		writeFile(t, filepath.Join(f.work, "staged.txt"), "staged\n")
		gitIn(t, f.work, "add", "staged.txt")
	}
	if err := f.repo.FastForward(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if !ran || moved == nil {
		t.Errorf("another process moved the branch (merge seen %v)", ran)
	}
	if got := f.branch(t); got != f.remote {
		t.Errorf("feat/x = %s", got)
	}
	if st := gitIn(t, f.work, "status", "--porcelain"); st != "A  staged.txt" {
		t.Errorf("status: %q", st)
	}
}

// A repository with reftable refs (git 2.45): each operation stops or succeeds, and what
// stops leaves nothing changed.
func TestAttackReftable(t *testing.T) {
	t.Parallel()
	isolate(t)
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work, tree := filepath.Join(root, "work"), filepath.Join(root, "tree")
	if exec.Command("git", "init", "-q", "--ref-format=reftable", filepath.Join(root, "probe")).Run() != nil {
		t.Skip("this git has no reftable")
	}
	gitIn(t, root, "init", "-q", "--ref-format=reftable", work)
	writeFile(t, filepath.Join(work, "a.txt"), "a\n")
	gitIn(t, work, "add", ".")
	head := commit(t, work, "first")
	gitIn(t, work, "worktree", "add", "-q", "-b", "feat/a", tree)
	gitIn(t, work, "branch", "gone")
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.RemoveWorktree(ctx, review.RemoveAsk{Path: tree, Branch: "feat/a", Head: head})
	t.Logf("remove: %+v %v", c, err)
	if (err != nil || c.Reason != "") && !there(filepath.Join(tree, "a.txt")) {
		t.Error("kept, but the files are gone")
	}
	why, err := r.DeleteBranchIf(ctx, "gone", head)
	t.Logf("delete: %q %v", why, err)
	if left := gitIn(t, work, "for-each-ref", "refs/heads/gone") != ""; left != (err != nil || why != "") {
		t.Errorf("the branch left %v, but %q %v", left, why, err)
	}
	path := filepath.Join(work, ".worktrees", review.FixDirName("o", "r", 1))
	_, err = r.AddFixWorktree(ctx, path, review.FixBranch(1), head, false, false)
	t.Logf("fix: %v", err)
	if err != nil {
		if there(path) || gitIn(t, work, "for-each-ref", "refs/heads/"+review.FixBranch(1)) != "" {
			t.Error("a refused worktree or its branch is left")
		}
	}
}

// A filter of the user's that fails partway stops the fast-forward with git's words: the
// branch, the index and the tracked files stay. A file already written that the commits
// add is left, as with git merge itself, and is named.
func TestAttackFastForwardFailingUsersFilter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	other := filepath.Join(f.root, "other")
	writeFile(t, filepath.Join(other, "z.bad"), "z\n")
	gitIn(t, other, "add", ".")
	f.remote = commit(t, other, "more")
	gitIn(t, other, "push", "-q", "origin", "feat/x")
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, "[filter \"no\"]\n\tsmudge = false\n\trequired = true\n")
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "*.bad filter=no\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global, "PATH": os.Getenv("PATH")}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = r
	err = r.FastForward(ctx, f.req(t))
	if reason(err) != outbox.FFHalfMoved || !strings.Contains(err.Error(), "added.txt") {
		t.Fatalf("err = %v", err)
	}
	if got := f.branch(t); got != f.local {
		t.Errorf("feat/x = %s", got)
	}
	if st := gitIn(t, f.work, "status", "--porcelain", "--untracked-files=no"); st != "" {
		t.Errorf("status: %s", st)
	}
	if !strings.Contains(err.Error(), "z.bad") {
		t.Errorf("the file is not named: %v", err)
	}
}

// A merged worktree with a split index is looked at and removed.
func TestAttackCleanupSplitIndex(t *testing.T) {
	t.Parallel()
	f := newCleanFixture(t)
	gitIn(t, f.tree, "update-index", "--split-index")
	if c, err := f.repo.RemoveWorktree(context.Background(), f.ask()); err != nil || c.Reason != "" || there(f.tree) {
		t.Fatalf("%+v %v", c, err)
	}
}

// The index's time is kept by its copy to the nanosecond.
func TestAttackCopyKeepsTime(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "src"), filepath.Join(dir, "dst")
	writeFile(t, src, "x")
	at := time.Date(2001, 2, 3, 4, 5, 6, 123456789, time.UTC)
	if err := os.Chtimes(src, at, at); err != nil {
		t.Fatal(err)
	}
	if err := copyIn(src, dst, 10); err != nil {
		t.Fatal(err)
	}
	a, _ := os.Stat(src)
	b, err := os.Stat(dst)
	if err != nil || !a.ModTime().Equal(b.ModTime()) {
		t.Errorf("%v != %v (%v)", a.ModTime(), b, err)
	}
}
