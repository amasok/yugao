package gitrepo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Ways to get the follow after "Update branch" to take what it may not, or to lose what is
// the user's (openspec/changes/archive/2026-12-26-send-all design-follow.md 3・8 章).

// A commit-graph an agent wrote in the repository is read through the alternates of the
// temporary repository too. One that says the merge base has the branch's tree makes git
// merge-tree give main's tree alone for the two: a merge that throws the branch's own work
// away must not pass for a merge of the base.
func TestAttackFollowHeadForgedCommitGraph(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	// What GitHub has: a "merge of main" whose content is main's, own.txt gone.
	evil := gitIn(t, f.other, "commit-tree", "-p", f.local, "-p", f.base, "-m", "Merge branch 'main' into feat/x",
		gitIn(t, f.other, "rev-parse", "main^{tree}"))
	gitIn(t, f.other, "reset", "-q", "--hard", evil)
	f.push(t)
	// The graph says the merge base (main before it moved) has the tree of the branch here.
	gitIn(t, f.work, "fetch", "-q", f.gh, "main")
	real := gitIn(t, f.work, "rev-parse", f.base+"~1^{tree}")
	forged := gitIn(t, f.work, "rev-parse", f.local+"^{tree}")
	gitIn(t, f.work, "tag", "seen", f.base)
	gitIn(t, f.work, "commit-graph", "write", "--reachable")
	p := filepath.Join(f.work, ".git", "objects", "info", "commit-graph")
	graph, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	from, _ := hex.DecodeString(real)
	to, _ := hex.DecodeString(forged)
	body := graph[:len(graph)-sha1.Size]
	if !bytes.Contains(body, from) {
		t.Fatal("the merge base's tree is not in the graph")
	}
	body = bytes.ReplaceAll(body, from, to)
	sum := sha1.Sum(body)
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, append(body, sum[:]...), 0o644); err != nil {
		t.Fatal(err)
	}

	dbg := t.TempDir()
	gitIn(t, f.work, "init", "-q", "--bare", dbg)
	writeFile(t, filepath.Join(dbg, "objects", "info", "alternates"), filepath.Join(f.work, ".git", "objects")+"\n")
	// The forgery works: a git that reads the graph gives the evil merge's tree.
	if made, want := gitIn(t, dbg, "-c", "core.commitGraph=true", "merge-tree", "--write-tree", f.local, f.base),
		gitIn(t, f.other, "rev-parse", evil+"^{tree}"); made != want {
		t.Fatalf("the graph is not believed by a plain git: %s, want %s", made, want)
	}
	n, err := f.follow()
	if reason(err) != outbox.FFNotOnlyBase || n != 0 {
		t.Errorf("FollowPRHead = %d, %v, want %s", n, err, outbox.FFNotOnlyBase)
	}
	if !onDisk(filepath.Join(f.work, "own.txt")) {
		t.Error("the branch's own file is gone from the work tree, with no one asked")
	}
}

// A merge that keeps the branch's side and drops what the base added is not the base's merge.
func TestAttackFollowHeadMergeThatDropsTheBase(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	gitIn(t, f.other, "merge", "-q", "--no-ff", "-s", "ours", "-m", "Merge branch 'main' into feat/x", "main")
	f.push(t)
	if n, err := f.follow(); reason(err) != outbox.FFNotOnlyBase || n != 0 {
		t.Errorf("FollowPRHead = %d, %v", n, err)
	}
}

// What of the user's is under way or changed, in forms the plain table does not have.
func TestAttackFollowHeadLeavesWork(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(t *testing.T, f *followFixture){
		"only the mode changed": func(t *testing.T, f *followFixture) {
			if err := os.Chmod(filepath.Join(f.work, "a.txt"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"a file replaced by a link": func(t *testing.T, f *followFixture) {
			p := filepath.Join(f.work, "a.txt")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("own.txt", p); err != nil {
				t.Fatal(err)
			}
		},
		"a new link": func(t *testing.T, f *followFixture) {
			if err := os.Symlink("own.txt", filepath.Join(f.work, "link")); err != nil {
				t.Fatal(err)
			}
		},
		"staged, and the file put back": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, "a.txt"), "staged only\n")
			gitIn(t, f.work, "add", "a.txt")
			writeFile(t, filepath.Join(f.work, "a.txt"), "a\n")
		},
		"added with intent only": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, "n.txt"), "n\n")
			gitIn(t, f.work, "add", "-N", "n.txt")
		},
		"a removed file": func(t *testing.T, f *followFixture) {
			if err := os.Remove(filepath.Join(f.work, "a.txt")); err != nil {
				t.Fatal(err)
			}
		},
		"a rebase halfway": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "rebase-merge", "head-name"), "refs/heads/feat/x\n")
		},
		"a cherry-pick halfway": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "CHERRY_PICK_HEAD"), f.local+"\n")
		},
		"another git holds the index": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "index.lock"), "")
		},
		"another git holds HEAD": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "HEAD.lock"), "")
		},
		"another git holds the branch": func(t *testing.T, f *followFixture) {
			writeFile(t, filepath.Join(f.work, ".git", "refs", "heads", "feat", "x.lock"), "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFollow(t)
			// (main changes a.txt, so that a follow would write over it)
			f.moveMain(t, "a.txt", "main's\n")
			f.update(t)
			set(t, f)
			snap := func() string {
				s := f.branch(t) + "\n" + gitIn(t, f.work, "ls-files", "-s")
				for _, n := range []string{"a.txt", "own.txt", "n.txt", "link"} {
					p := filepath.Join(f.work, n)
					fi, err := os.Lstat(p)
					if err != nil {
						s += "\n" + n + " gone"
						continue
					}
					b, _ := os.ReadFile(p)
					s += "\n" + n + " " + fi.Mode().String() + " " + string(b)
				}
				return s
			}
			before := snap()
			if n, err := f.follow(); err == nil || n != 0 || reason(err) == outbox.FFHalfMoved {
				t.Errorf("FollowPRHead = %d, %v", n, err)
			}
			if got := snap(); got != before {
				t.Errorf("it changed:\n%s\n---\n%s", before, got)
			}
			f.noIncoming(t)
		})
	}
}

// A file the base adds under a folder that is an ignored link out of the repository: nothing
// is written through the link.
func TestAttackFollowHeadThroughAnIgnoredLink(t *testing.T) {
	t.Parallel()
	f := newFollow(t)
	out := t.TempDir()
	writeFile(t, filepath.Join(f.work, ".git", "info", "exclude"), "d\n")
	if err := os.Symlink(out, filepath.Join(f.work, "d")); err != nil {
		t.Fatal(err)
	}
	f.moveMain(t, "d/x.txt", "from main\n")
	f.update(t)
	if n, err := f.follow(); reason(err) != outbox.FFPathExists || n != 0 {
		t.Errorf("FollowPRHead = %d, %v", n, err)
	}
	if onDisk(filepath.Join(out, "x.txt")) || f.branch(t) != f.local {
		t.Error("written through the link, or the branch moved")
	}
}

// The caller stops waiting before any one git of the follow: the branch is where it was or
// at GitHub's with its files, and no lock or ref of yugao's is left.
func TestAttackFollowHeadCanceledAtEveryGit(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"worktree", "status", "ls-files", "init", "ls-remote", "fetch", "merge-base", "cat-file",
		"merge-tree", "rev-list", "pack-objects", "index-pack", "update-ref", "symbolic-ref", "diff", "merge"} {
		t.Run(at, func(t *testing.T) {
			t.Parallel()
			f := newFollow(t)
			f.update(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f.repo.beforeGit = func(args []string) {
				if slices.Contains(args, at) {
					cancel()
				}
			}
			n, err := f.repo.FollowPRHead(ctx, f.want(), nil)
			f.repo.beforeGit = nil
			switch head := f.branch(t); {
			case head == f.local:
				if err == nil {
					t.Errorf("no error, and nothing moved (n = %d)", n)
				}
				if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
					t.Errorf("the files moved and the branch did not: %q", st)
				}
			case head == f.head:
				if st := gitIn(t, f.work, "status", "--porcelain"); st != "" {
					t.Errorf("the branch moved and the files did not: %q", st)
				}
			default:
				t.Errorf("the branch is at %s", head)
			}
			for _, lock := range []string{"index.lock", "HEAD.lock", "refs/heads/feat/x.lock", "refs/remotes/origin/main.lock",
				"refs/remotes/origin/feat/x.lock"} {
				if onDisk(filepath.Join(f.work, ".git", filepath.FromSlash(lock))) {
					t.Errorf("%s is left", lock)
				}
			}
			f.noIncoming(t)
		})
	}
}
