package wire

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// ownProcessVar names, in the environment of a process of this test binary, the one test
// it runs (inOwnProcess).
const ownProcessVar = "YUGAO_WIRE_OWN_PROCESS"

// inOwnProcess lets a test change what the process shares (the default language,
// i18n.SetDefaultForTests: app writes its texts in i18n.Default()) without being serial
// (#149). It is the test's first statement, as
//
//	if !inOwnProcess(t) {
//		return
//	}
//
// Called by the test binary that runs the package's tests, it makes the test parallel, runs
// it again alone in a new process of the same binary (-test.run of its name only), reports
// that process's result as the test's, and returns false. Called in that process, it returns
// true and the test goes on there, where no other test runs beside it.
// internal/archtest (TestParallelPackages) takes this form in place of t.Parallel().
func inOwnProcess(t *testing.T) bool {
	t.Helper()
	if os.Getenv(ownProcessVar) == t.Name() {
		return true
	}
	t.Parallel()
	ctx := t.Context()
	args := []string{"-test.run=^" + regexp.QuoteMeta(t.Name()) + "$", "-test.count=1", "-test.v=true"}
	if d, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, d)
		defer cancel()
		args = append(args, "-test.timeout="+time.Until(d).Round(time.Second).String())
	}
	if testing.Short() {
		args = append(args, "-test.short")
	}
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	// The environment testguard set (HOME and the XDG folders in its private directory,
	// YUGAO_LANG=ja), which the new process keeps (testguard's inherited).
	cmd.Env = append(os.Environ(), ownProcessVar+"="+t.Name())
	out, err := cmd.CombinedOutput()
	switch {
	case err != nil:
		t.Fatalf("%s in its own process: %v\n%s", t.Name(), err, out)
	case strings.Contains(string(out), "--- SKIP: "+t.Name()+" "):
		t.Skipf("%s in its own process: skipped\n%s", t.Name(), out)
	case !strings.Contains(string(out), "--- PASS: "+t.Name()+" "):
		// (-test.run matched no test: nothing was checked)
		t.Fatalf("%s in its own process: it did not pass\n%s", t.Name(), out)
	}
	return false
}

// The test goes on only in the process of its own, where the default language it changes
// is not the one of the parallel tests.
func TestOwnProcessRunsAlone(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	if os.Getenv(ownProcessVar) != t.Name() {
		t.Fatal("the test went on outside its own process")
	}
	i18n.SetDefaultForTests(t, i18n.En)
	if i18n.Default() != i18n.En {
		t.Fatal("the default did not change")
	}
}
