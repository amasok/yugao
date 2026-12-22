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

// settingsLate is a repository whose settings are written while yugao works in it: before
// the at-th git of the run (0: the first).
type settingsLate struct {
	repo        *Repo
	common, wt  string // the common directory, and the work tree the run is on
	mark        string // what a command of the settings writes
	at, seen    int
	attrsInTree bool // a .gitattributes in the work tree too
}

// arm makes the repository include a file (harmless for now), and every tracked file one
// whose content git has to read again.
func (l *settingsLate) arm(t *testing.T) {
	t.Helper()
	inc := filepath.Join(l.common, "inc.cfg")
	writeFile(t, inc, "[core]\n\tabbrev = 12\n")
	gitIn(t, l.wt, "config", "include.path", inc)
	gitIn(t, l.wt, "config", "extensions.worktreeConfig", "true")
	old := time.Now().Add(-time.Hour)
	for _, name := range strings.Fields(gitIn(t, l.wt, "ls-files")) {
		if err := os.Chtimes(filepath.Join(l.wt, name), old, old); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	l.repo.beforeGit = func([]string) {
		if l.seen == l.at {
			l.write(t)
		}
		l.seen++
	}
}

// write adds a filter and a hook to every file of settings git may read.
func (l *settingsLate) write(t *testing.T) {
	bad := func(how string) string {
		run := `"echo ` + how + ` >>'` + l.mark + `'; cat"`
		s := "[filter \"x\"]\n\tclean = " + run + "\n\tsmudge = " + run + "\n[core]\n\tfsmonitor = \"echo fsmonitor >>'" + l.mark + "' #\"\n"
		for _, ev := range []string{"reference-transaction", "post-checkout", "post-index-change", "post-merge"} {
			s += "[hook \"" + how + ev + "\"]\n\tcommand = \"echo " + ev + " >>'" + l.mark + "' #\"\n\tevent = " + ev + "\n"
		}
		return s
	}
	app := func(p, s string) {
		f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return // the worktree is gone
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Error(err)
		}
	}
	app(filepath.Join(l.common, "config"), bad("config"))
	app(filepath.Join(l.common, "inc.cfg"), bad("include"))
	app(filepath.Join(l.common, "config.worktree"), bad("config.worktree"))
	es, _ := os.ReadDir(filepath.Join(l.common, "worktrees"))
	for _, e := range es {
		app(filepath.Join(l.common, "worktrees", e.Name(), "config.worktree"), bad("config.worktree"))
	}
	_ = os.MkdirAll(filepath.Join(l.common, "info"), 0o755)
	app(filepath.Join(l.common, "info", "attributes"), "* filter=x\n")
	if l.attrsInTree {
		app(filepath.Join(l.wt, ".gitattributes"), "* filter=x\n")
	}
}

// Whatever is written to the repository's settings, and whenever in the run, no command of
// them runs: each case is run once for each git it runs, with the settings written right
// before that one.
func TestAttackSettingsWrittenBetweenLookAndUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cleanup := func(t *testing.T) (*cleanFixture, *settingsLate) {
		f := newCleanFixture(t)
		return f, &settingsLate{repo: f.repo, common: filepath.Join(f.work, ".git"), wt: f.tree}
	}
	ff := func(t *testing.T, linked bool) (outbox.FFRequest, *settingsLate) {
		f := newFF(t)
		wt := f.work
		if linked {
			wt = filepath.Join(f.root, "wt")
			gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
		} else {
			gitIn(t, f.work, "switch", "-q", "feat/x")
		}
		return f.req(t), &settingsLate{repo: f.repo, common: filepath.Join(f.work, ".git"), wt: wt}
	}
	for name, start := range map[string]func(t *testing.T) (*settingsLate, func()){
		"look before removing": func(t *testing.T) (*settingsLate, func()) {
			f, l := cleanup(t)
			return l, func() { _, _ = f.repo.CheckRemovable(ctx, f.tree, "feat/a", f.head, "main") }
		},
		"remove": func(t *testing.T) (*settingsLate, func()) {
			f, l := cleanup(t)
			return l, func() {
				_, _ = f.repo.RemoveWorktree(ctx, f.ask())
				_, _ = f.repo.DeleteBranchIf(ctx, "feat/a", f.head)
			}
		},
		"fast-forward's look": func(t *testing.T) (*settingsLate, func()) {
			r, l := ff(t, true)
			return l, func() {
				wt, err := l.repo.BranchWorktree(ctx, "feat/x")
				if err != nil {
					t.Error(err)
				}
				_ = l.repo.WorktreeState(ctx, wt, r.Runs)
			}
		},
		"fast-forward": func(t *testing.T) (*settingsLate, func()) {
			r, l := ff(t, false)
			return l, func() { _ = l.repo.FastForward(ctx, r) }
		},
		"fast-forward a linked worktree": func(t *testing.T) (*settingsLate, func()) {
			r, l := ff(t, true)
			return l, func() { _ = l.repo.FastForward(ctx, r) }
		},
		"a fix's worktree": func(t *testing.T) (*settingsLate, func()) {
			f := newFixRepo(t, nil)
			return &settingsLate{repo: f.repo, common: filepath.Join(f.work, ".git"), wt: f.work}, func() {
				_, _ = f.repo.AddFixWorktree(ctx, f.path, review.FixBranch(61), f.head, false, false)
				_, _ = f.repo.FixDirty(ctx, f.path)
				_ = f.repo.RemoveFixWorktree(ctx, f.path, review.FixBranch(61), false, "")
			}
		},
	} {
		for _, inTree := range []bool{false, true} {
			label := name
			if inTree {
				label += ", attributes in the tree"
			}
			t.Run(label, func(t *testing.T) {
				t.Parallel()
				for at := 0; ; at++ {
					l, run := start(t)
					l.mark, l.at, l.attrsInTree = filepath.Join(filepath.Dir(l.common), "..", "ran"), at, inTree
					l.arm(t)
					run()
					if b, err := os.ReadFile(l.mark); err == nil {
						t.Errorf("written before git %d: a command of the settings ran: %s", at, b)
					}
					if l.seen <= at {
						if at == 0 {
							t.Fatal("no git ran")
						}
						return
					}
					if at == 0 && there(l.wt) {
						// The settings written do run for a git that reads them.
						l.repo.beforeGit = nil
						now := time.Now()
						_ = os.Chtimes(filepath.Join(l.wt, "a.txt"), now, now)
						_ = exec.Command("git", "-C", l.wt, "status").Run()
						if !there(l.mark) {
							t.Fatal("the settings run nothing: the test proves nothing")
						}
					}
				}
			})
		}
	}
}

// git in a submodule reads the submodule's own settings: none is run there.
func TestAttackFastForwardSubmoduleSettings(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	gitIn(t, f.work, "switch", "-q", "feat/x")
	sub := filepath.Join(f.work, "sub")
	gitIn(t, f.root, "init", "-q", sub)
	writeFile(t, filepath.Join(sub, "s.txt"), "s\n")
	gitIn(t, sub, "add", ".")
	at := commit(t, sub, "sub")
	gitIn(t, f.work, "update-index", "--add", "--cacheinfo", "160000,"+at+",sub")
	f.local = commit(t, f.work, "with a submodule")
	gitIn(t, f.work, "push", "-q", "-f", f.gh, "feat/x")
	next := gitIn(t, f.work, "commit-tree", "-p", f.local, "-m", "next", f.remoteTree(t))
	gitIn(t, f.work, "push", "-q", f.gh, next+":refs/heads/feat/x")
	f.remote = next
	mark := filepath.Join(f.root, "ran")
	gitIn(t, sub, "config", "filter.x.clean", "touch '"+mark+"'; cat")
	writeFile(t, filepath.Join(sub, ".git", "info", "attributes"), "* filter=x\n")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(sub, "s.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
		t.Fatal(err)
	}
	if there(mark) {
		t.Error("the submodule's filter ran")
	}
	if !there(filepath.Join(sub, "s.txt")) || !there(filepath.Join(f.work, "added.txt")) {
		t.Error("the submodule is gone, or the files did not move")
	}
	// A submodule at another commit is a change, as before.
	commit(t, sub, "moved")
	wt, err := f.repo.BranchWorktree(context.Background(), "feat/x")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.repo.WorktreeState(context.Background(), wt, nil); reason(err) != outbox.FFDirty {
		t.Errorf("a submodule at another commit: %v", err)
	}
}

// remoteTree is the tree of the work tree's HEAD with added.txt.
func (f *ffFixture) remoteTree(t *testing.T) string {
	t.Helper()
	p := filepath.Join(f.root, "blob")
	writeFile(t, p, "suggested\n")
	blob := gitIn(t, f.work, "hash-object", "-w", p)
	gitIn(t, f.work, "update-index", "--add", "--cacheinfo", "100644,"+blob+",added.txt")
	tree := gitIn(t, f.work, "write-tree")
	gitIn(t, f.work, "update-index", "--force-remove", "added.txt")
	return tree
}

// The settings git is given are the ones read, value by value.
func TestSettingsWrittenAsRead(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	ctx := context.Background()
	global := filepath.Join(f.root, "gitconfig")
	want := [][2]string{
		{"filter.a \"b\\c.d.clean", "x \"y\" \\ 'z' ; # not a comment"}, {"alias.two", "one\ntwo\ttab"},
		{"credential.https://example.com.helper", "store"}, {"my.key", " spaces "}, {"core.excludesfile", "~/ignore"},
	}
	for _, kv := range want {
		gitIn(t, f.root, "config", "--file", global, kv[0], kv[1])
	}
	b, _ := os.ReadFile(global)
	writeFile(t, global, string(b)+"[status]\n\tshort\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, f.work, "config", "core.autocrlf", "input")
	gitIn(t, f.work, "config", "core.pager", "evil")
	gitIn(t, f.work, "config", "credential.helper", "!evil")
	gitIn(t, f.work, "config", "core.worktree", f.root)
	gitIn(t, f.work, "config", "core.worktree", f.work)
	gitIn(t, f.work, "config", "remote.a.b.url", "https://example.com/x")
	gitIn(t, f.work, "config", "remote.a.b.uploadpack", "evil")
	s, err := r.readSettings(ctx, r.common, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(f.root, "made")
	writeFile(t, cfg, s.text(r.common))
	out := exec.Command("git", "config", "--file", cfg, "--list", "-z")
	raw, err := out.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	for _, kv := range append(want, [2]string{"core.autocrlf", "input"}, [2]string{"remote.a.b.url", "https://example.com/x"},
		[2]string{"lfs.storage", filepath.Join(r.common, "lfs")}) {
		if !slices.Contains(got, kv[0]+"\n"+kv[1]) {
			t.Errorf("%q is not among them", kv)
		}
	}
	if !slices.Contains(got, "status.short") {
		t.Error("a key without a value got one")
	}
	for _, x := range got {
		if strings.Contains(x, "evil") || strings.HasPrefix(x, "core.worktree") {
			t.Errorf("given: %q", x)
		}
	}
}

// The user's own filter runs as ever, also one set by an includeIf for the repository's
// place, on files the repository's attributes name.
func TestFastForwardUsersConditionalFilter(t *testing.T) {
	t.Parallel()
	f := newFF(t)
	ctx := context.Background()
	gitIn(t, f.work, "switch", "-q", "feat/x")
	work := filepath.Join(f.root, "gitconfig-work")
	writeFile(t, work, "[filter \"up\"]\n\tsmudge = tr a-z A-Z\n\tclean = tr A-Z a-z\n")
	global := filepath.Join(f.root, "gitconfig")
	writeFile(t, global, "[includeIf \"gitdir:"+f.work+"/\"]\n\tpath = "+work+"\n")
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "added.txt filter=up\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global, "PATH": os.Getenv("PATH")}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	f.repo = r
	if err := r.FastForward(ctx, f.req(t)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(f.work, "added.txt")); string(b) != "SUGGESTED\n" {
		t.Errorf("added.txt = %q", b)
	}
}

// The kinds of work tree the fast-forward has always moved.
func TestFastForwardKindsOfWorkTree(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(t *testing.T, f *ffFixture){
		"split index": func(t *testing.T, f *ffFixture) { gitIn(t, f.work, "update-index", "--split-index") },
		"index v4":    func(t *testing.T, f *ffFixture) { gitIn(t, f.work, "update-index", "--index-version=4") },
		"autocrlf":    func(t *testing.T, f *ffFixture) { gitIn(t, f.work, "config", "core.autocrlf", "true") },
		"sparse": func(t *testing.T, f *ffFixture) {
			gitIn(t, f.work, "sparse-checkout", "set", "--no-cone", "/a.txt")
		},
		"sparse index": func(t *testing.T, f *ffFixture) {
			gitIn(t, f.work, "sparse-checkout", "set", "--cone", "--sparse-index", "d")
		},
		"packed refs": func(t *testing.T, f *ffFixture) { gitIn(t, f.work, "pack-refs", "--all") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFF(t)
			gitIn(t, f.work, "switch", "-q", "feat/x")
			set(t, f)
			if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
				t.Fatal(err)
			}
			if got := f.branch(t); got != f.remote {
				t.Errorf("feat/x = %s", got)
			}
			if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
				t.Errorf("status: %s", st)
			}
			b, err := os.ReadFile(filepath.Join(f.work, "added.txt"))
			switch want := "suggested\n"; name {
			case "sparse":
				if err == nil {
					t.Error("a file outside the sparse checkout was written")
				}
			case "autocrlf":
				want = "suggested\r\n"
				fallthrough
			default:
				if string(b) != want {
					t.Errorf("added.txt = %q, %v", b, err)
				}
			}
		})
	}
}

// The same reflogs and ORIG_HEAD as git merge --ff-only leaves.
func TestFastForwardReflogs(t *testing.T) {
	t.Parallel()
	for _, linked := range []bool{false, true} {
		f := newFF(t)
		wt := f.work
		if linked {
			wt = filepath.Join(f.root, "wt")
			gitIn(t, f.work, "worktree", "add", "-q", wt, "feat/x")
		} else {
			gitIn(t, f.work, "switch", "-q", "feat/x")
		}
		if err := f.repo.FastForward(context.Background(), f.req(t)); err != nil {
			t.Fatal(err)
		}
		for _, ref := range []string{"HEAD", "refs/heads/feat/x"} {
			if got := gitIn(t, wt, "log", "-1", "-g", "--format=%H %gs", ref); got != f.remote+" merge "+f.remote+": Fast-forward" {
				t.Errorf("linked %v: %s's reflog: %q", linked, ref, got)
			}
		}
		if got := gitIn(t, wt, "rev-parse", "ORIG_HEAD"); got != f.local {
			t.Errorf("ORIG_HEAD = %s", got)
		}
	}
}

// The branch, the index and the files never part: whatever fails, they are where they were.
func TestFastForwardFailsWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	isMerge := func(args []string) bool { return slices.Contains(args, "merge") }
	same := func(t *testing.T, f *ffFixture, at string) {
		t.Helper()
		if got := f.branch(t); got != at {
			t.Errorf("feat/x = %s", got)
		}
		if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
			t.Errorf("status: %s", st)
		}
		if there(filepath.Join(f.work, "added.txt")) {
			t.Error("the files moved")
		}
	}
	t.Run("the branch cannot be written at the end", func(t *testing.T) {
		t.Parallel()
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		r := f.req(t)
		held := false
		f.repo.beforeGit = func(args []string) {
			if isMerge(args) {
				held = os.Remove(filepath.Join(f.work, ".git", "refs", "heads", "feat", "x.lock")) == nil
			}
		}
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFFailed {
			t.Fatalf("err = %v", err)
		}
		if !held {
			t.Fatal("the branch was not held while the files moved")
		}
		same(t, f, f.local)
	})
	t.Run("the branch moved", func(t *testing.T) {
		t.Parallel()
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		r := f.req(t)
		next := gitIn(t, f.work, "commit-tree", "-p", f.local, "-m", "late", f.local+"^{tree}")
		f.repo.beforeGit = func(args []string) {
			if slices.Contains(args, "--stdin") && slices.Contains(args, "update-ref") {
				gitIn(t, f.work, "update-ref", "refs/heads/feat/x", next)
			}
		}
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFLocalMoved {
			t.Fatalf("err = %v", err)
		}
		same(t, f, next)
	})
	t.Run("the index is locked", func(t *testing.T) {
		t.Parallel()
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		r := f.req(t)
		lock := filepath.Join(f.work, ".git", "index.lock")
		f.repo.beforeGit = func(args []string) {
			if isMerge(args) {
				writeFile(t, lock, "")
			}
		}
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFFailed {
			t.Fatalf("err = %v", err)
		}
		if err := os.Remove(lock); err != nil {
			t.Fatal(err)
		}
		same(t, f, f.local)
	})
	t.Run("a file changed at the last moment", func(t *testing.T) {
		t.Parallel()
		f := newFF(t)
		gitIn(t, f.work, "switch", "-q", "feat/x")
		r := f.req(t)
		f.repo.beforeGit = func(args []string) {
			if isMerge(args) {
				writeFile(t, filepath.Join(f.work, "added.txt"), "mine\n")
			}
		}
		if err := f.repo.FastForward(ctx, r); reason(err) != outbox.FFFailed {
			t.Fatalf("err = %v", err)
		}
		if b, _ := os.ReadFile(filepath.Join(f.work, "added.txt")); string(b) != "mine\n" || f.branch(t) != f.local {
			t.Errorf("added.txt = %q, feat/x %s", b, f.branch(t))
		}
	})
}

// A repository of SHA-256 objects: looked at, removed and its refs written the same.
func TestCleanupSHA256(t *testing.T) {
	t.Parallel()
	isolate(t)
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	work, tree := filepath.Join(root, "work"), filepath.Join(root, "tree")
	gitIn(t, root, "init", "-q", "--object-format=sha256", work)
	writeFile(t, filepath.Join(work, "a.txt"), "a\n")
	gitIn(t, work, "add", ".")
	head := commit(t, work, "first")
	gitIn(t, work, "worktree", "add", "-q", "-b", "feat/a", tree)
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
	if out := gitIn(t, work, "for-each-ref", "refs/heads/feat/a"); out != "" {
		t.Error("the branch is there")
	}
}

// A change of the same size in the second the index was written is seen in the copy of the
// index too.
func TestRemoveWorktreeSeesAChangeOfTheSameSize(t *testing.T) {
	t.Parallel()
	for range 5 {
		f := newCleanFixture(t)
		writeFile(t, filepath.Join(f.tree, "b.txt"), "1\n")
		gitIn(t, f.tree, "add", "b.txt")
		f.head = commit(t, f.tree, "third")
		writeFile(t, filepath.Join(f.tree, "b.txt"), "2\n")
		if c, err := f.repo.RemoveWorktree(context.Background(), f.ask()); err != nil || c.Reason != review.KeptDirty || !there(f.tree) {
			t.Fatalf("%+v %v", c, err)
		}
	}
}

// The user's filters count in a cleanup as they do for the user's git.
func TestCheckRemovableUsersFilter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCleanFixture(t)
	global := filepath.Join(filepath.Dir(f.work), "gitconfig")
	writeFile(t, global, "[filter \"up\"]\n\tsmudge = tr a-z A-Z\n\tclean = tr A-Z a-z\n")
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "b.txt filter=up\n")
	writeFile(t, filepath.Join(f.tree, "b.txt"), "B\n")
	r, err := Open(ctx, mapEnv(t, map[string]string{"GIT_CONFIG_GLOBAL": global, "PATH": os.Getenv("PATH")}), f.work)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := r.CheckRemovable(ctx, f.tree, "feat/a", f.head, "main"); err != nil || c.Reason != "" {
		t.Errorf("%+v %v", c, err)
	}
}
