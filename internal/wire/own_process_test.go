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
	out, err := runAlone(t, t.Name())
	switch ownResult(t.Name(), out, err) {
	case ownFailed:
		t.Fatalf("%s in its own process: %v\n%s", t.Name(), err, out)
	case ownSkipped:
		t.Skipf("%s in its own process: skipped\n%s", t.Name(), out)
	case ownNotRun:
		// (-test.run matched no test: nothing was checked)
		t.Fatalf("%s in its own process: it did not pass\n%s", t.Name(), out)
	}
	return false
}

// runAlone runs the test name of this package alone in a new process of the test binary,
// within t's deadline, and returns what it wrote.
func runAlone(t *testing.T, name string) ([]byte, error) {
	t.Helper()
	ctx := t.Context()
	args := []string{"-test.run=^" + regexp.QuoteMeta(name) + "$", "-test.count=1", "-test.v=true"}
	if d, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, d)
		defer cancel()
		// (at least a second: -test.timeout=0s would be no bound)
		args = append(args, "-test.timeout="+max(time.Until(d).Round(time.Second), time.Second).String())
	}
	if testing.Short() {
		args = append(args, "-test.short")
	}
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	// The environment testguard set (HOME and the XDG folders in its private directory,
	// YUGAO_LANG=ja), which the new process keeps (testguard's inherited).
	cmd.Env = append(os.Environ(), ownProcessVar+"="+name)
	return cmd.CombinedOutput()
}

// The results of a test run alone (ownResult).
const (
	ownPassed = iota
	ownFailed
	ownSkipped
	ownNotRun
)

// ownResult is the result of the test name, from what its process wrote (with -test.v)
// and how it ended.
func ownResult(name string, out []byte, err error) int {
	switch {
	case err != nil:
		return ownFailed
	case strings.Contains(string(out), "--- SKIP: "+name+" "):
		return ownSkipped
	case !strings.Contains(string(out), "--- PASS: "+name+" "):
		return ownNotRun
	}
	return ownPassed
}

// A test that fails, or that is not there, in a process of its own is not taken as passed.
func TestOwnProcessReportsFailures(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{
		"TestOwnProcessFailsAlone": ownFailed,
		"TestOwnProcessNoSuchTest": ownNotRun,
		"TestOwnProcessRunsAlone":  ownPassed,
	} {
		out, err := runAlone(t, name)
		if got := ownResult(name, out, err); got != want {
			t.Errorf("%s: result %d, want %d (err %v)\n%s", name, got, want, err, out)
		}
	}
}

// TestOwnProcessFailsAlone fails when it runs alone in a process of its own
// (TestOwnProcessReportsFailures).
func TestOwnProcessFailsAlone(t *testing.T) {
	t.Parallel()
	if os.Getenv(ownProcessVar) == t.Name() {
		t.Fatal("failing in its own process, as TestOwnProcessReportsFailures wants")
	}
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
