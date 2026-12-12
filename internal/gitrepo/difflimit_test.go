package gitrepo

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// hunkDiff is a diff of one file whose one hunk adds n lines: n+5 lines in all.
func hunkDiff(n int) string {
	var b strings.Builder
	b.WriteString("diff --git a/x b/x\nnew file mode 100644\n--- /dev/null\n+++ b/x\n@@ -0,0 +1," + strconv.Itoa(n) + " @@\n")
	for range n {
		b.WriteString("+\n")
	}
	return b.String()
}

// A diff of many short lines is refused before it is parsed (#53): every line would be
// an anchor.Line, far more memory than the bytes of the diff.
func TestParseDiffRefusesTooManyLines(t *testing.T) {
	t.Parallel()
	at := hunkDiff(maxDiffLines - 5) // exactly maxDiffLines lines
	files, err := ParseDiff([]byte(at))
	if err != nil || len(files) != 1 || len(files[0].Hunks[0].Lines) != maxDiffLines-5 {
		t.Fatalf("at the limit: err = %v", err)
	}
	if _, err := ParseDiff([]byte(hunkDiff(maxDiffLines - 4))); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("one line over: err = %v, want ErrDiffTooLarge", err)
	}
	// The last line counts even without its line break.
	over := at + "diff --git a/y b/y"
	if _, err := ParseDiff([]byte(over)); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("last line without a break: err = %v, want ErrDiffTooLarge", err)
	}
}

// The limit holds through Diff on a real repository, and the error says what to do.
func TestDiffRefusesTooManyLines(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.txt", "a\n")
	base := r.Commit("base")
	r.Write("a.txt", strings.Repeat("x\n", maxDiffLines))
	head := r.Commit("head")
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Diff(ctx, base, head)
	if !errors.Is(err, ErrDiffTooLarge) {
		t.Fatalf("err = %v, want ErrDiffTooLarge", err)
	}
	if !strings.Contains(err.Error(), "大きすぎる") || !strings.Contains(err.Error(), "git diff") {
		t.Errorf("message = %q", err)
	}
}

// The output limit is a few MiB, not tens (#53).
func TestDiffOutputLimit(t *testing.T) {
	t.Parallel()
	if maxDiffOutput > 16<<20 {
		t.Errorf("maxDiffOutput = %d", maxDiffOutput)
	}
}
