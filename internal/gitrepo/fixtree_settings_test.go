//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// ownSettings are the settings of the new worktree's own config.worktree, one a line, ""
// when it has none.
func ownSettings(t *testing.T, f *fixRepo) string {
	t.Helper()
	p := filepath.Join(f.work, ".git", "worktrees", filepath.Base(f.path), "config.worktree")
	if !there(p) {
		return ""
	}
	out, err := exec.Command("git", "config", "--file", p, "--no-includes", "--list").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// noCommitter is the tests' environment without the variables that say who commits: the
// settings do.
func noCommitter(t *testing.T) env.Env {
	t.Helper()
	m := gitfixture.Vars()
	for k := range m {
		if strings.HasPrefix(k, "GIT_COMMITTER_") || strings.HasPrefix(k, "GIT_AUTHOR_") {
			delete(m, k)
		}
	}
	m["PATH"], m["HOME"] = realGitDir(t), t.TempDir()
	return env.Map(m)
}

// recordHas reports whether a plain file of the repository's git directory has word.
func recordHas(t *testing.T, f *fixRepo, word string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(filepath.Join(f.work, ".git"), func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		found = found || strings.Contains(string(b), word)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A new worktree gets the settings of the repository's config.worktree that yugao knows
// (repoKeys), and they are in effect there.
func TestFixWorktreeGetsTheRepositorysSettings(t *testing.T) {
	t.Parallel()
	for name, noLinks := range map[string]bool{"links": false, "no links": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			getsTheRepositorysSettings(t, noLinks)
		})
	}
}

func getsTheRepositorysSettings(t *testing.T, noLinks bool) {
	f := newFixRepo(t, noCommitter(t))
	f.repo.noLinks = noLinks
	gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
	for _, kv := range [][2]string{
		{"user.email", "made-up@example.com"}, {"user.name", "a \"b\" \\ c"}, {"core.autocrlf", "input"},
		{"core.pager", "made-up-pager"}, {"core.worktree", f.work},
	} {
		gitIn(t, f.work, "config", "--worktree", kv[0], kv[1])
	}
	f.add(t)
	if got, want := ownSettings(t, f), "user.email=made-up@example.com\nuser.name=a \"b\" \\ c\ncore.autocrlf=input"; got != want {
		t.Errorf("config.worktree:\n%s\nwant:\n%s", got, want)
	}
	// (gitIn itself gives user.*.)
	if got := gitIn(t, f.path, "config", "--worktree", "--get", "user.email"); got != "made-up@example.com" {
		t.Errorf("user.email = %q", got)
	}
	if dirty, err := f.repo.FixDirty(context.Background(), f.path); err != nil || dirty {
		t.Errorf("dirty %v %v", dirty, err)
	}
	log, err := os.ReadFile(filepath.Join(f.work, ".git", "logs", "refs", "heads", filepath.FromSlash(review.FixBranch(61))))
	if err != nil || !strings.Contains(string(log), "<made-up@example.com>") {
		t.Errorf("the branch's reflog: %q %v", log, err)
	}
}

// The settings a new worktree gets are those the repository's config.worktree has itself,
// however another file comes into it.
func TestFixWorktreeSettingsOfOtherFilesStayThere(t *testing.T) {
	t.Parallel()
	const word = "made-up-value"
	other := "[user]\n\tname = " + word + "\n[remote \"origin\"]\n\turl = https://" + word + "@example.com/x\n[other]\n\tkey = " + word + "\n"
	for name, set := range map[string]func(t *testing.T, own, out string){
		"include": func(t *testing.T, own, out string) {
			writeFile(t, own, "[user]\n\temail = own@example.com\n[include]\n\tpath = "+out+"\n")
		},
		"include by a relative path": func(t *testing.T, own, out string) {
			rel, err := filepath.Rel(filepath.Dir(own), out)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, own, "[user]\n\temail = own@example.com\n[include]\n\tpath = "+rel+"\n")
		},
		"include by a link in the repository": func(t *testing.T, own, out string) {
			in := filepath.Join(filepath.Dir(own), "in")
			if err := os.Symlink(out, in); err != nil {
				t.Fatal(err)
			}
			writeFile(t, own, "[user]\n\temail = own@example.com\n[include]\n\tpath = "+in+"\n")
		},
		"include in the config of the repository": func(t *testing.T, own, out string) {
			writeFile(t, own, "[user]\n\temail = own@example.com\n")
			gitIn(t, filepath.Dir(own), "config", "include.path", out)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixRepo(t, noCommitter(t))
			out := filepath.Join(filepath.Dir(f.work), "outside")
			writeFile(t, out, other)
			gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
			own := filepath.Join(f.work, ".git", "config.worktree")
			set(t, own, out)
			if got := gitIn(t, f.work, "config", "other.key"); got != word {
				t.Fatalf("the test's setting is not read: %q", got)
			}
			f.add(t)
			if got, want := ownSettings(t, f), "user.email=own@example.com"; got != want {
				t.Errorf("config.worktree = %q, want %q", got, want)
			}
			if recordHas(t, f, word) {
				t.Error("another file's value is in the repository")
			}
			if !recordHas(t, f, "<own@example.com>") {
				t.Error("the repository's own user.email is not in the reflog")
			}
		})
	}
}

// A config.worktree that is not a plain file of the repository stops the making of a
// worktree, with nothing made.
func TestFixWorktreeConfigMustBeTheRepositorys(t *testing.T) {
	t.Parallel()
	for name, noLinks := range map[string]bool{"links": false, "no links": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixRepo(t, nil)
			f.repo.noLinks = noLinks
			out := filepath.Join(filepath.Dir(f.work), "outside")
			writeFile(t, out, "[other]\n\tkey = made-up-value\n")
			gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
			if err := os.Symlink(out, filepath.Join(f.work, ".git", "config.worktree")); err != nil {
				t.Fatal(err)
			}
			made, err := f.repo.AddFixWorktree(context.Background(), f.path, review.FixBranch(61), f.head, false, false)
			if err == nil || made || !strings.Contains(err.Error(), "config.worktree") {
				t.Errorf("made %v, err %v", made, err)
			}
			if there(f.path) || recordHas(t, f, "made-up-value") {
				t.Error("something was made")
			}
		})
	}
}

// info/sparse-checkout that is not a plain file of the repository stops the making of a
// worktree, with nothing made.
func TestFixWorktreeSparsePatternsMustBeTheRepositorys(t *testing.T) {
	t.Parallel()
	const word = "/made-up-line/"
	for name, set := range map[string]func(info, out string) error{
		"the file is a link": func(info, out string) error {
			if err := os.Remove(filepath.Join(info, "sparse-checkout")); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(out, "sparse-checkout"), filepath.Join(info, "sparse-checkout"))
		},
		"the folder is a link": func(info, out string) error {
			if err := os.RemoveAll(info); err != nil {
				return err
			}
			return os.Symlink(out, info)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixRepo(t, nil)
			gitIn(t, f.work, "sparse-checkout", "set", "--no-cone", "/a.txt")
			out := filepath.Join(filepath.Dir(f.work), "outside")
			writeFile(t, filepath.Join(out, "sparse-checkout"), "/a.txt\n"+word+"\n")
			if err := set(filepath.Join(f.work, ".git", "info"), out); err != nil {
				t.Fatal(err)
			}
			made, err := f.repo.AddFixWorktree(context.Background(), f.path, review.FixBranch(61), f.head, false, false)
			if err == nil || made || !strings.Contains(err.Error(), "info/sparse-checkout") {
				t.Errorf("made %v, err %v", made, err)
			}
			if there(f.path) {
				t.Error("the worktree was made")
			}
			if _, err := f.repo.BranchOID(context.Background(), review.FixBranch(61)); err == nil {
				t.Error("the branch was made")
			}
			if recordHas(t, f, word) {
				t.Error("another file's text is in the repository")
			}
		})
	}
}

// When git fails on a fix's commit, the error says which command and its exit code, and
// has nothing of what git wrote.
func TestFixStateErrorHasNoWordsOfGit(t *testing.T) {
	t.Parallel()
	const word = "made+up/word"
	f := newFixRepo(t, nil)
	f.add(t)
	oid := f.commitIn(t, map[string]string{"a.txt": "b\n"}, "Fix it")
	attrs := filepath.Join(filepath.Dir(f.work), "attributes")
	writeFile(t, attrs, "x "+word+"\n")
	gitIn(t, f.work, "config", "core.attributesFile", attrs)
	gitIn(t, f.work, "config", "diff.x.xfuncname", "[")
	writeFile(t, filepath.Join(f.work, ".git", "info", "attributes"), "* diff=x\n")
	_, err := f.repo.FixState(context.Background(), f.head, oid, review.FixBranch(61))
	if err == nil {
		t.Fatal("git did not fail")
	}
	if strings.Contains(err.Error(), word) || !strings.HasPrefix(err.Error(), "git diff: ") {
		t.Errorf("err = %v", err)
	}
}

// The same when the check of the commit's objects fails.
func TestFixStateObjectErrorHasNoWordsOfGit(t *testing.T) {
	t.Parallel()
	const word = "made-up-word"
	f := newFixRepo(t, nil)
	f.add(t)
	oid := f.commitIn(t, map[string]string{"a.txt": "b\n"}, "Fix it")
	blob := gitIn(t, f.work, "rev-parse", oid+":a.txt")
	objects := filepath.Join(f.work, ".git", "objects")
	if err := os.Remove(filepath.Join(objects, blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(objects, "info", "alternates"), word+"\n")
	_, err := f.repo.FixState(context.Background(), f.head, oid, review.FixBranch(61))
	var ge *Error
	if !errors.As(err, &ge) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), word) || strings.Contains(err.Error(), f.work) || !strings.Contains(err.Error(), "exit status") {
		t.Errorf("err = %v", err)
	}
}

// A setting found in the worktree later is named by its section only.
func TestFixDirtyNamesTheSectionOnly(t *testing.T) {
	t.Parallel()
	const word = "made-up-word"
	f := newFixRepo(t, nil)
	f.add(t)
	gitIn(t, f.work, "config", "extensions.worktreeConfig", "true")
	gitIn(t, f.path, "config", "--worktree", "filter."+word+".clean", "cat")
	_, err := f.repo.FixDirty(context.Background(), f.path)
	if err == nil || strings.Contains(err.Error(), word) || !strings.Contains(err.Error(), "filter.*") {
		t.Errorf("err = %v", err)
	}
}

// The git directory made for a split index has the one shared index it is over, not the
// others git keeps.
func TestTreeCopiesTheSharedIndexInUse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixRepo(t, nil)
	gitIn(t, f.work, "update-index", "--split-index")
	g := filepath.Join(f.work, ".git")
	used, err := filepath.Glob(filepath.Join(g, "sharedindex.*"))
	if err != nil || len(used) != 1 {
		t.Fatalf("shared indexes: %v %v", used, err)
	}
	writeFile(t, filepath.Join(g, "sharedindex."+strings.Repeat("ab", 20)), "another\n")
	s, err := f.repo.readSettings(ctx, f.repo.common, f.work)
	if err != nil {
		t.Fatal(err)
	}
	r, done, err := f.repo.newFFRun()
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	dir, err := r.tree(s, f.head)
	if err != nil {
		t.Fatal(err)
	}
	got, err := filepath.Glob(filepath.Join(dir, "sharedindex.*"))
	if err != nil || len(got) != 1 || filepath.Base(got[0]) != filepath.Base(used[0]) {
		t.Errorf("copied %v, want %s", got, filepath.Base(used[0]))
	}
	if out, err := r.local(ctx, dir, "ls-files"); err != nil || out != "a.txt\n" {
		t.Errorf("ls-files: %q %v", out, err)
	}
}

// A file is in a folder also by a name of other case, where the file system has one file
// for both.
func TestInAnyOtherCase(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "folder")
	writeFile(t, filepath.Join(dir, "file"), "x")
	p := filepath.Join(filepath.Dir(dir), "FOLDER", "file")
	if !there(p) {
		t.Skip("the file system tells case apart")
	}
	if !inAny(p, []string{dir}) {
		t.Error("not found in its folder")
	}
	if inAny(filepath.Dir(dir), []string{dir}) {
		t.Error("the folder above is in it")
	}
}
