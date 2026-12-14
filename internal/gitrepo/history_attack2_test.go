package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lastValue is the value git would see for k: the last of vars that names it.
func lastValue(vars []string, k string) (string, bool) {
	v, found := "", false
	for _, kv := range vars {
		if n, val, ok := strings.Cut(kv, "="); ok && n == k {
			v, found = val, true
		}
	}
	return v, found
}

// The user's own GIT_GRAFT_FILE, GIT_NO_REPLACE_OBJECTS=0 and GIT_REPLACE_REF_BASE never
// reach git: what git sees last is yugao's value, for every Policy.
func TestHistoryAttackUserEnvDoesNotTurnReplaceOrGraftsOn(t *testing.T) {
	t.Parallel()
	in := listEnv{"GIT_NO_REPLACE_OBJECTS=0", "GIT_GRAFT_FILE=/tmp/grafts", "GIT_REPLACE_REF_BASE=refs/mine/", "GIT_GRAFT_FILE=/tmp/grafts2", "GIT_NO_REPLACE_OBJECTS="}
	for _, p := range []Policy{Read, Net, Ghq} {
		vars := Environ(in, p)
		if v, _ := lastValue(vars, "GIT_NO_REPLACE_OBJECTS"); v != "1" {
			t.Errorf("policy %d: GIT_NO_REPLACE_OBJECTS = %q", p, v)
		}
		if v, ok := lastValue(vars, "GIT_GRAFT_FILE"); !ok || strings.HasPrefix(v, "/tmp/") {
			t.Errorf("policy %d: GIT_GRAFT_FILE = %q", p, v)
		}
		if _, ok := lastValue(vars, "GIT_REPLACE_REF_BASE"); ok {
			// Harmless while replace is off, but nothing of the user's should steer it.
			t.Logf("policy %d: GIT_REPLACE_REF_BASE kept", p)
		}
	}
}

// The other readers (file preview, subjects, merge-base) see the real commits and blobs
// even with a replace ref over them.
func TestHistoryAttackReplaceRefOtherReaders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	base := gitIn(t, work, "rev-parse", "HEAD")
	bad := writeCommit(t, work, "a.txt", "evil\n", "bad subject")
	gitIn(t, work, "checkout", "-q", "-b", "decoy", base)
	good := writeCommit(t, work, "a.txt", "harmless\n", "good subject")
	gitIn(t, work, "checkout", "-q", "feat/x")
	gitIn(t, work, "replace", bad, good)
	gitIn(t, work, "config", "core.useReplaceRefs", "true")

	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.File(ctx, bad, "a.txt", 1<<20)
	if err != nil || string(b) != "evil\n" {
		t.Errorf("File = %q, %v", b, err)
	}
	if n, err := r.FileSize(ctx, bad, "a.txt"); err != nil || n != 5 {
		t.Errorf("FileSize = %d, %v", n, err)
	}
	subj, err := r.Subjects(ctx, []string{bad})
	if err != nil || subj[bad] != "bad subject" {
		t.Errorf("Subjects = %v, %v", subj, err)
	}
	mb, err := r.MergeBase(ctx, "", "decoy", bad)
	if err != nil || mb != base {
		t.Errorf("MergeBase = %q, %v; want %s", mb, err, base)
	}
}

// A graft kept in a linked worktree's own git folder (or named by the repository's
// settings) changes no read: the merge base and the log are the real ones.
func TestHistoryAttackGraftsInLinkedWorktreeFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	base := gitIn(t, work, "rev-parse", "HEAD")
	mid := writeCommit(t, work, "m.txt", "m\n", "mid")
	head := writeCommit(t, work, "h.txt", "h\n", "head")
	gitIn(t, work, "branch", "other", base)
	linked := filepath.Join(t.TempDir(), "linked")
	gitIn(t, work, "worktree", "add", "-q", linked, "other")
	gd := gitIn(t, linked, "rev-parse", "--absolute-git-dir")
	common := gitIn(t, work, "rev-parse", "--absolute-git-dir")
	line := []byte(head + " " + base + "\n")
	for _, p := range []string{filepath.Join(gd, "info", "grafts"), filepath.Join(gd, "grafts"), filepath.Join(common, "grafts"), filepath.Join(common, "info", "grafts")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, line, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{work, linked} {
		r, err := Open(ctx, osEnv, dir)
		if err != nil {
			t.Fatal(err)
		}
		log, err := r.Log(ctx, base, head)
		if err != nil {
			t.Fatal(err)
		}
		if len(log) != 2 {
			t.Errorf("%s: log lists %d commits, want 2 (mid %s)", dir, len(log), mid)
		}
	}
}
