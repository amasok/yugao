package gitfixture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A commit in the tests' environment starts no git maintenance or gc (they would hold
// objects/maintenance.lock while a test reads .git, and are more gits): git's trace of the
// commit shows no such command.
func TestCommitStartsNoMaintenance(t *testing.T) {
	t.Parallel()
	r := New(t)
	r.Write("a", "a\n")
	r.Git("add", "-A")
	trace := filepath.Join(t.TempDir(), "trace")
	c := r.cmd("commit", "-q", "-m", "a")
	c.Env = append(os.Environ(), "GIT_TRACE="+trace)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "run_command:") && (strings.Contains(line, "maintenance") || strings.Contains(line, " gc")) {
			t.Errorf("the commit started %q", line)
		}
	}
	if !strings.Contains(string(b), "commit") {
		t.Fatalf("no trace of the commit: %q", b)
	}
}
