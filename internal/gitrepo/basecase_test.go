package gitrepo

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// A base in another case than its branch is refused, with the branch's own name, however
// git keeps the ref and whether or not the file system tells the cases apart (#416).
func TestCheckBaseRefusesAnotherCase(t *testing.T) {
	t.Parallel()
	for _, packed := range []bool{false, true} {
		for _, ref := range []string{"refs/heads/feat/low", "refs/remotes/origin/feat/low"} {
			r := gitfixture.New(t)
			r.Git("update-ref", ref, r.Head())
			if packed {
				r.Git("pack-refs", "--all")
			}
			wt := filepath.Join(t.TempDir(), "wt")
			r.Git("worktree", "add", "-q", "--detach", wt)
			for _, dir := range []string{r.Dir, wt} {
				repo, err := Open(ctx, osEnv, dir)
				if err != nil {
					t.Fatal(err)
				}
				if err := repo.CheckBase(ctx, "origin", "feat/low"); err != nil {
					t.Errorf("%s packed %v: %v", ref, packed, err)
				}
				for bad, why := range map[string]string{
					"feat/LOW": ", but there is feat/low, which differs only in case: name that one",
					"Feat/Low": ", but there is feat/low, which differs only in case: name that one",
					// The folder's spelling may be another branch's: it is not said to be the name.
					"FEAT/low": ": git lists it here as feat/low, its folder in another case. If the remote's name is not that one, " +
						"git pack-refs --all and then git fetch --prune make the list the remote's",
					// Neither part of a name nor a folder of branches differs only in case.
					"FEAT": "", "feat": "", "low": "", "feat/lo": "",
				} {
					err := repo.CheckBase(ctx, "origin", bad)
					if got, want := i18n.Message(i18n.En, err), "there is no base branch "+bad+why; got != want {
						t.Errorf("%s packed %v: %q, want %q", ref, packed, got, want)
					}
				}
			}
		}
	}
}

// Two branches that differ only in case are each taken as named. Packed, they can both be
// there on every file system.
func TestCheckBaseTwoCases(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	first := r.Head()
	r.Write("b.txt", "b\n")
	second := r.Commit("second")
	head := r.Feature("work", "a.txt", "a\n")
	r.Git("update-ref", "refs/heads/topic", first)
	r.Git("pack-refs", "--all")
	r.Git("update-ref", "refs/heads/Topic", second)
	r.Git("pack-refs", "--all")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"topic": first, "Topic": second} {
		if err := repo.CheckBase(ctx, "origin", name); err != nil {
			t.Errorf("CheckBase(%s) = %v", name, err)
		}
		if mb, err := repo.MergeBase(ctx, "origin", name, head); err != nil || mb != want {
			t.Errorf("MergeBase of %s = %q, %v, want %s", name, mb, err, want)
		}
	}
	if err := repo.CheckBase(ctx, "origin", "TOPIC"); err == nil {
		t.Error("CheckBase(TOPIC) passed")
	}
}

// A name whose letters are not all ASCII is led to its branch too, which git's own
// --ignore-case does not find.
func TestCheckBaseOtherLetters(t *testing.T) {
	t.Parallel()
	for _, ref := range []string{"refs/heads/feat/été", "refs/remotes/origin/feat/été"} {
		r := gitfixture.New(t)
		r.Git("update-ref", ref, r.Head())
		repo, err := Open(ctx, osEnv, r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.CheckBase(ctx, "origin", "feat/été"); err != nil {
			t.Errorf("%s: %v", ref, err)
		}
		for bad, why := range map[string]string{
			"feat/ÉTÉ": ", but there is feat/été, which differs only in case: name that one",
			"feat/èté": "",
		} {
			err := repo.CheckBase(ctx, "origin", bad)
			if got, want := i18n.Message(i18n.En, err), "there is no base branch "+bad+why; got != want {
				t.Errorf("%s: %q, want %q", ref, got, want)
			}
		}
	}
}

// A local branch is not read from the remote's branch of another case, which a file system
// that ignores case finds under its name.
func TestMergeBaseIsNotAnothersTracking(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	first := r.Head()
	r.Write("b.txt", "b\n")
	second := r.Commit("second")
	head := r.Feature("work", "a.txt", "a\n")
	for ref, oid := range map[string]string{
		"refs/remotes/origin/topic": first, "refs/heads/Topic": second,
		"refs/remotes/origin/été": first, "refs/heads/ÉTÉ": second,
		// The remote's in its own spelling is read, whatever the local one is.
		"refs/remotes/origin/Both": first, "refs/heads/both": second,
		"refs/remotes/origin/same": first, "refs/heads/same": second,
		// Where Dir/ and dir/ share a folder, the remote's may be dir/b's own.
		"refs/remotes/origin/Dir/b": first, "refs/heads/dir/b": second,
		// Recorded in another case: read as before, where the file system finds it.
		"refs/remotes/origin/old": first,
	} {
		r.Git("update-ref", ref, oid)
	}
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"Topic": second, "ÉTÉ": second, "Both": first, "same": first, "dir/b": second}
	if _, err := r.TryGit("rev-parse", "-q", "--verify", "refs/remotes/origin/OLD"); err == nil { // the case is ignored
		want["dir/b"], want["OLD"] = first, first
	}
	for name, oid := range want {
		if mb, err := repo.MergeBase(ctx, "origin", name, head); err != nil || mb != oid {
			t.Errorf("MergeBase of %s = %q, %v, want %s", name, mb, err, oid)
		}
	}
}

// What the error for a folder in another case tells to do makes the list the remote's.
func TestCheckBaseFolderCaseIsMended(t *testing.T) {
	t.Parallel()
	up := gitfixture.New(t)
	up.Git("update-ref", "refs/heads/Dir/a", up.Head())
	up.Git("pack-refs", "--all")
	up.Git("update-ref", "refs/heads/dir/b", up.Head())
	up.Git("pack-refs", "--all")
	r := gitfixture.New(t)
	r.Git("remote", "add", "origin", up.Dir)
	r.Git("fetch", "-q", "origin")
	r.Git("pack-refs", "--all")
	r.Git("fetch", "-q", "--prune", "origin")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Dir/a", "dir/b"} {
		if err := repo.CheckBase(ctx, "origin", name); err != nil {
			t.Errorf("CheckBase(%s) = %v", name, err)
		}
	}
}
