package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Each line of the file has the commit that put it there; a line older than the base has
// a commit that is not of the range.
func TestBlame(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\ntwo\nthree\n"}}})
	base := r.Head()
	oids := r.Commits(
		gitfixture.Change{Msg: "lower", Files: []gitfixture.File{{Path: "a.go", Content: "one\nTWO\nthree\nfour\n"}}},
		gitfixture.Change{Msg: "upper", Files: []gitfixture.File{{Path: "a.go", Content: "zero\none\nTWO\nthree\nfour\n"}}},
	)
	got, err := repo.Blame(ctx, base, r.Head(), "a.go")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{oids[1], "", oids[0], "", oids[0]}
	if len(got) != len(want) {
		t.Fatalf("lines = %d (%v), want %d", len(got), got, len(want))
	}
	in := map[string]bool{oids[0]: true, oids[1]: true}
	for i, w := range want {
		if w == "" && in[got[i]] || w != "" && got[i] != w {
			t.Errorf("line %d: %s, want %q", i+1, got[i], w)
		}
	}
	// Nothing between a commit and itself.
	if got, err := repo.Blame(ctx, base, base, "a.go"); err != nil || len(got) != 0 {
		t.Errorf("same commit: %v, %v", got, err)
	}
}

// What is not an oid or a plain path does not reach git; a path is read as it is written,
// not as a pattern or an option.
func TestBlameRefusesBadInput(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	base := r.Head()
	r.Commits(gitfixture.Change{Msg: "next", Files: []gitfixture.File{{Path: "a.go", Content: "two\n"}, {Path: "--help", Content: "x\n"},
		{Path: ":(glob)*.go", Content: "y\n"}}})
	head := r.Head()
	for _, c := range [][3]string{{"HEAD", head, "a.go"}, {base, "--all", "a.go"}, {base, head, ""}, {base, head, "../a.go"},
		{base, head, "/etc/passwd"}, {base, head, "a.go\nb.go"}, {base, head[:20], "a.go"}} {
		if got, err := repo.Blame(ctx, c[0], c[1], c[2]); err == nil {
			t.Errorf("%q: read %v", c, got)
		}
	}
	for _, p := range []string{"--help", ":(glob)*.go"} {
		got, err := repo.Blame(ctx, base, head, p)
		if err != nil || len(got) != 1 || got[0] != head {
			t.Errorf("%q: %v, %v", p, got, err)
		}
	}
	if _, err := repo.Blame(ctx, base, head, "none.go"); err == nil {
		t.Error("a file that is not there was read")
	}
}

// The repository's settings have no say: a file of revisions to leave out, and a text
// conversion that would run a command.
func TestBlameReadsNoRepositorySettings(t *testing.T) {
	t.Parallel()
	r, repo := touchedRepo(t)
	r.Commits(gitfixture.Change{Msg: "base", Files: []gitfixture.File{{Path: "a.go", Content: "one\n"}}})
	base := r.Head()
	oids := r.Commits(gitfixture.Change{Msg: "next", Files: []gitfixture.File{{Path: "a.go", Content: "two\n"}}})
	ran := filepath.Join(t.TempDir(), "ran")
	ignore := filepath.Join(t.TempDir(), "ignore")
	if err := os.WriteFile(ignore, []byte(oids[0]+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.Git("config", "blame.ignoreRevsFile", ignore)
	r.Git("config", "diff.run.textconv", "touch "+ran+" && cat")
	if err := os.MkdirAll(filepath.Join(r.CommonDir(), "info"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.CommonDir(), "info", "attributes"), []byte("*.go diff=run\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Blame(ctx, base, r.Head(), "a.go")
	if err != nil || len(got) != 1 || got[0] != oids[0] {
		t.Errorf("blame = %v, %v, want %s", got, err, oids[0])
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the repository's text conversion ran")
	}
}

func TestParseBlame(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	out := b + " 1 3 1\nauthor x\nsummary " + a + " 9 9 9\nfilename f\n" + a + " 1 1 2\nboundary\nfilename f\n"
	got, err := parseBlame(out)
	if err != nil || strings.Join(got, ",") != a+","+a+","+b {
		t.Errorf("got %v, %v", got, err)
	}
	for _, bad := range []string{a + " 1 0 1\n", a + " 1 1 0\n", a + " x 1 1\n", a + " 1 1 99999999\n", a + " 1 99999999 1\n",
		a + " 1 -1 5\n"} {
		if got, err := parseBlame(bad); err == nil {
			t.Errorf("%q: read %d lines", bad, len(got))
		}
	}
}
