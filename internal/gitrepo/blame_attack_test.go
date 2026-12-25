package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Names that git could read as patterns, options or revisions are read as they are, and
// the file a pattern would match is not read in their place.
func TestAttackBlameOddPaths(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "other.go", Content: "o\n"}}})
	base := r.Head()
	names := []string{"*.go", "a?.go", "[ab].go", "-x.go", "--incremental", "HEAD", "with space.go", "filename x 1 1", "日本語.go",
		"tab\there.go", "q\"uote.go", "back\\slash.go", ":!other.go", "..."}
	var files []gitfixture.File
	for _, n := range names {
		files = append(files, gitfixture.File{Path: n, Content: "1\n2\n"})
	}
	r.Commits(gitfixture.Change{Msg: "a b " + strings.Repeat("c", 40) + " 1 1 1", Files: files})
	head := r.Head()
	for _, n := range names {
		got, err := repo.Blame(ctx, base, head, n)
		if err != nil || len(got) != 2 || got[0] != head || got[1] != head {
			t.Errorf("%q: %v, %v", n, got, err)
		}
	}
	for _, bad := range []string{"a\x00b", "a\rb", ".", "..", "./other.go", "sub/../../x", "nothing*"} {
		if got, err := repo.Blame(ctx, base, head, bad); err == nil {
			t.Errorf("%q: read %v", bad, got)
		}
	}
}

// Both ids must be whole, of one kind, and of commits there are.
func TestAttackBlameOIDs(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	base := r.Head()
	r.Commits(gitfixture.Change{Msg: "next", Files: []gitfixture.File{{Path: "a.go", Content: "two\n"}}})
	head := r.Head()
	none := strings.Repeat("1", 40)
	for _, c := range [][2]string{{"", head}, {base, ""}, {"--reverse", head}, {base, head + "^"}, {base + "..", head},
		{strings.Repeat("a", 64), head}, {base, strings.Repeat("a", 64)}, {none, head}, {base, none}, {strings.Repeat("0", 40), head}} {
		if got, err := repo.Blame(ctx, c[0], c[1], "a.go"); err == nil {
			t.Errorf("%q: read %v", c, got)
		}
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := repo.Blame(done, base, head, "a.go"); err == nil {
		t.Errorf("a cancelled call read %v", got)
	}
}

// A base that is not an ancestor of the head: its own lines are not given to the range.
func TestAttackBlameUnrelatedBase(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "root", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	r.Branch("side")
	r.Switch("side")
	r.Commits(gitfixture.Change{Msg: "side", Files: []gitfixture.File{{Path: "a.go", Content: "one\nside\n"}}})
	side := r.Head()
	r.Switch("main")
	mine := r.Commits(gitfixture.Change{Msg: "mine", Files: []gitfixture.File{{Path: "a.go", Content: "one\nmine\n"}}})
	got, err := repo.Blame(ctx, side, r.Head(), "a.go")
	if err != nil || len(got) != 2 || got[1] != mine[0] || got[0] == mine[0] {
		t.Errorf("blame = %v, %v", got, err)
	}
}

// Lines keep the commit that put them through a move of the file; a file without a last
// newline, an empty one and one of CRLF have their lines; a directory and a removed file
// are errors.
func TestAttackBlameKindsOfFiles(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "gone.go", Content: "g\n"}}})
	base := r.Head()
	body := "a\nb\nc\nd\ne\nf\n"
	first := r.Commits(gitfixture.Change{Msg: "lower", Files: []gitfixture.File{
		{Path: "old.go", Content: body}, {Path: "no-eol", Content: "x\ny"}, {Path: "empty", Content: ""},
		{Path: "crlf", Content: "x\r\ny\r\n"}, {Path: "bin", Content: "\x00\x01\n\x00\n"}, {Path: "dir/in", Content: "i\n"},
	}})[0]
	second := r.Commits(gitfixture.Change{Msg: "upper", Files: []gitfixture.File{
		{Path: "old.go", Delete: true}, {Path: "new.go", Content: body + "g\n"}, {Path: "gone.go", Delete: true}}})[0]
	head := r.Head()
	got, err := repo.Blame(ctx, base, head, "new.go")
	if err != nil || strings.Join(got, ",") != strings.Repeat(first+",", 6)+second {
		t.Errorf("moved: %v, %v", got, err)
	}
	for path, n := range map[string]int{"no-eol": 2, "empty": 0, "crlf": 2, "bin": 2} {
		got, err := repo.Blame(ctx, base, head, path)
		if err != nil || len(got) != n {
			t.Errorf("%s: %v, %v, want %d lines", path, got, err, n)
		}
	}
	for _, path := range []string{"dir", "gone.go", "old.go"} {
		if got, err := repo.Blame(ctx, base, head, path); err == nil {
			t.Errorf("%s: read %v", path, got)
		}
	}
}

// A file of as many lines as a diff takes is read; one more is ErrTooLarge or refused.
func TestAttackBlameLineLimit(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "k", Content: "k\n"}}})
	base := r.Head()
	r.Commits(gitfixture.Change{Msg: "long", Files: []gitfixture.File{
		{Path: "most", Content: strings.Repeat("\n", maxBlameLines)},
		{Path: "over", Content: strings.Repeat("\n", maxBlameLines+1)}}})
	head := r.Head()
	if got, err := repo.Blame(ctx, base, head, "most"); err != nil || len(got) != maxBlameLines {
		t.Errorf("at the limit: %d lines, %v", len(got), err)
	}
	if got, err := repo.Blame(ctx, base, head, "over"); err == nil {
		t.Errorf("over the limit: read %d lines", len(got))
	}
}

// Nothing of the repository's settings, attributes, replace refs or grafts changes what
// blame tells or runs a command.
func TestAttackBlameHostileRepository(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	base := r.Head()
	lower := r.Commits(gitfixture.Change{Msg: "lower", Files: []gitfixture.File{{Path: "a.go", Content: "one\ntwo\n"}}})[0]
	upper := r.Commits(gitfixture.Change{Msg: "upper", Files: []gitfixture.File{
		{Path: "a.go", Content: "one\ntwo\nthree\n"}, {Path: ".gitattributes", Content: "*.go diff=run filter=run\n"}}})[0]
	ran := filepath.Join(t.TempDir(), "ran")
	cmd := "touch " + ran
	for k, v := range map[string]string{
		"core.fsmonitor": cmd, "core.hooksPath": filepath.Dir(ran), "diff.run.textconv": cmd + " && cat",
		"diff.run.command": cmd, "diff.external": cmd, "filter.run.smudge": cmd, "filter.run.clean": cmd,
		"core.pager": cmd, "blame.ignoreRevsFile": "/nowhere/at/all", "blame.blankBoundary": "true",
		"blame.showRoot": "true", "core.worktree": "/nowhere",
	} {
		r.Git("config", k, v)
	}
	// head replaced by a commit that changes nothing, and head's parent grafted away.
	other := strings.TrimSpace(r.Git("commit-tree", "-m", "forged", base+"^{tree}"))
	r.Git("replace", upper, other)
	info := filepath.Join(r.CommonDir(), "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "grafts"), []byte(upper+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Blame(ctx, base, upper, "a.go")
	if err != nil || len(got) != 3 || got[1] != lower || got[2] != upper || got[0] == lower || got[0] == upper {
		t.Errorf("blame = %v, %v, want [older, %s, %s]", got, err, lower, upper)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("a command of the repository's settings ran")
	}
}

// Calls at once each have their own temporary folder.
func TestAttackBlameAtOnce(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	base := r.Head()
	r.Commits(gitfixture.Change{Msg: "next", Files: []gitfixture.File{{Path: "a.go", Content: "one\ntwo\n"}}})
	head := r.Head()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := repo.Blame(ctx, base, head, "a.go"); err != nil || len(got) != 2 || got[1] != head {
				t.Errorf("blame = %v, %v", got, err)
			}
		}()
	}
	wg.Wait()
}

// Lines of a SHA-256 repository have its ids.
func TestAttackBlameSHA256(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", "main", "--object-format=sha256", dir).CombinedOutput(); err != nil {
		t.Skipf("git without SHA-256: %s", out)
	}
	r := gitfixture.At(t, dir)
	r.Write("a.go", "one\n")
	base := r.Commit("base")
	r.Write("a.go", "one\ntwo\n")
	head := r.Commit("next")
	repo, err := Open(ctx, osEnv, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.Blame(ctx, base, head, "a.go")
	if err != nil || len(got) != 2 || got[1] != head || len(got[0]) != 64 {
		t.Errorf("blame = %v, %v", got, err)
	}
}
