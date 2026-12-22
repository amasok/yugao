package gitrepo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The repository's own settings (and attributes) do not change what LastTouched reads, and
// run nothing.
func TestAttackLastTouchedUserConfig(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Write("a.bin", "1\n")
	r.Write("old.go", "a\nb\nc\nd\n")
	r.Commit("seed")
	base := r.Head()
	r.Git("mv", "old.go", "new.go")
	r.Write("a.bin", "2\n")
	r.Write(".gitattributes", "*.bin diff=evil\n")
	head := r.Commit("move and change")

	ran := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "evil.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch '"+ran+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"diff.renames": "copies", "diff.external": script, "diff.evil.command": script, "diff.evil.textconv": script,
		"log.showSignature": "true", "gpg.program": script, "diff.noprefix": "true", "diff.ignoreSubmodules": "all",
		"diff.submodule": "log", "diff.relative": "true", "format.pretty": "oneline", "log.diffMerges": "first-parent",
		"core.quotepath": "true", "core.abbrev": "4", "diff.orderFile": "/nonexistent/order",
		"core.fsmonitor": script, "core.pager": script,
	} {
		r.Git("config", k, v)
	}
	_ = os.Remove(ran) // (the test's own gits may have run it)
	got, err := repo.LastTouched(context.Background(), base, head)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"old.go", "new.go", "a.bin", ".gitattributes"} {
		if got[p].OID != head || got[p].Subject != "move and change" {
			t.Errorf("%q: %+v", p, got[p])
		}
	}
	if len(got) != 4 {
		t.Errorf("%+v", got)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a program named by the repository's settings was run")
	}
}

// A submodule's pointer and a change of mode alone are changes of the file.
func TestAttackLastTouchedSubmoduleAndMode(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "seed", Files: []gitfixture.File{{Path: "run.sh", Content: "x\n"}}})
	one := r.Head()
	r.Git("update-index", "--add", "--cacheinfo", "160000,"+one+",sub")
	r.Git("commit", "-qm", "add sub")
	base := r.Head()
	r.Git("update-index", "--cacheinfo", "160000,"+base+",sub")
	r.Git("commit", "-qm", "move sub")
	moved := r.Head()
	r.Git("update-index", "--chmod=+x", "run.sh")
	r.Git("commit", "-qm", "mode only")
	mode := r.Head()
	r.Git("config", "diff.ignoreSubmodules", "all")
	r.Git("config", "core.fileMode", "false")
	got, err := repo.LastTouched(context.Background(), base, mode)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["sub"].OID != moved || got["run.sh"].OID != mode {
		t.Errorf("%+v", got)
	}
}

// A commit whose content is not what its id says names no file: its subject is not shown
// (the call may fail as a whole, when git itself sees it).
func TestAttackLastTouchedForgedCommit(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	r.Write("bad.go", "1\n")
	bad := r.Commit("honest")
	r.Write("good.go", "1\n")
	good := r.Commit("good")
	content := r.Git("cat-file", "commit", bad)
	forgeLoose(t, r.CommonDir(), bad, "commit", strings.Replace(content, "honest", "forged", 1))
	got, err := repo.LastTouched(context.Background(), base, good)
	t.Logf("%+v %v", got, err)
	for p, c := range got {
		if c.OID == bad || strings.Contains(c.Subject, "forged") {
			t.Errorf("%q: the forged commit is given: %+v", p, c)
		}
	}
}

// A tree that is gone is an error (the caller gives the diff without the commits), and a
// context already over gives nothing.
func TestAttackLastTouchedFailures(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	r.Write("one.go", "1\n")
	one := r.Commit("one")

	over, cancel := context.WithCancel(context.Background())
	cancel()
	if got, err := repo.LastTouched(over, base, one); err == nil {
		t.Errorf("a context over: %+v", got)
	}

	tree := strings.TrimSpace(r.Git("rev-parse", one+"^{tree}"))
	if err := os.Remove(filepath.Join(r.CommonDir(), "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.LastTouched(context.Background(), base, one); err == nil && len(got) != 0 {
		t.Errorf("a tree gone: %+v", got)
	}
}

// Output over the limit: what was read is given, the files only older commits changed are
// left out, and there is no error.
func TestAttackLastTouchedOutputLimit(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	long := strings.Repeat("n", 200)
	files := make([]gitfixture.File, 16000) // about 300 bytes each: over 4 MiB
	for i := range files {
		files[i] = gitfixture.File{Path: fmt.Sprintf("d/%05d-%s", i, long), Content: "x\n"}
	}
	oids := r.Commits(
		gitfixture.Change{Msg: "old", Files: []gitfixture.File{{Path: "old.go", Content: "x\n"}}},
		gitfixture.Change{Msg: "many", Files: files},
		gitfixture.Change{Msg: "new", Files: []gitfixture.File{{Path: "new.go", Content: "x\n"}}},
	)
	got, err := repo.LastTouched(context.Background(), base, oids[2])
	if err != nil {
		t.Fatal(err)
	}
	if got["new.go"].OID != oids[2] || got[files[0].Path].OID != oids[1] {
		t.Errorf("new.go %+v, the first of the many %+v", got["new.go"], got[files[0].Path])
	}
	if _, ok := got["old.go"]; ok {
		t.Error("a commit past the output limit was read")
	}
	if len(got) >= len(files) {
		t.Errorf("%d files: not cut", len(got))
	}
	for p, c := range got {
		if p != "new.go" && (len(p) != len(files[0].Path) || c.OID != oids[1]) {
			t.Fatalf("a path cut in the middle: %q %+v", p, c)
		}
	}
}

// Paths that are no text, or are written as diff-tree's own lines, are kept as they are.
func TestAttackLastTouchedOddPaths(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	r.Write("seed.txt", "seed\n")
	r.Commit("seed")
	base = r.Head()
	blob := strings.TrimSpace(r.Git("rev-parse", "HEAD:seed.txt"))
	paths := []string{":100644 100644 " + blob + " " + blob + " M", base, "-rf", "--stdin", " lead", "trail ", "a\nb\tc", "\xff\xfe.go",
		"‮evil.go"}
	for _, p := range paths {
		r.Git("update-index", "--add", "--cacheinfo", "100644", blob, p)
	}
	r.Git("commit", "-qm", "odd")
	head := r.Head()
	got, err := repo.LastTouched(context.Background(), base, head)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if got[p].OID != head {
			t.Errorf("%q: %+v", p, got[p])
		}
	}
	if len(got) != len(paths) {
		t.Errorf("%d paths, want %d: %q", len(got), len(paths), got)
	}
}

// Many calls at once give the same answer.
func TestAttackLastTouchedConcurrent(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	base := r.Head()
	r.Write("one.go", "1\n")
	one := r.Commit("one")
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := repo.LastTouched(context.Background(), base, one)
			if err != nil || got["one.go"].OID != one || got["one.go"].Subject != "one" {
				t.Errorf("%+v %v", got, err)
			}
		}()
	}
	wg.Wait()
}
