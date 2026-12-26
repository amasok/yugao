package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The least that git's environment must leave out (openspec/changes/archive/2026-12-14-test-env
// design-process.md 3.4), written out here on its own (the union of the three lists before
// stage 2b, and the history's and diff's variables its review found), so that taking a name out of dropped fails the tests. The names that begin a
// kind (GIT_TRACE*, GIT_CONFIG_KEY_*, GIT_CONFIG_VALUE_*) are given by examples.

// mustDrop are left out by every Policy.
var mustDrop = []string{
	// Another repository, work tree, index or object store.
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_IMPLICIT_WORK_TREE",
	// Another history, the diff's form (GIT_GRAFT_FILE is set by every Policy instead:
	// mustSet).
	"GIT_SHALLOW_FILE", "GIT_DIFF_OPTS",
	// Settings.
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0",
	"GIT_CONFIG_KEY_12", "GIT_CONFIG_VALUE_12",
	// Another program.
	"GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR",
	"GIT_PROXY_COMMAND", "GIT_TEST_FSMONITOR",
	// A file written.
	"GIT_TRACE", "GIT_TRACE_PACKET", "GIT_TRACE_CURL", "GIT_TRACE2", "GIT_TRACE2_EVENT", "GIT_TRACE_SETUP",
	// The standard input and outputs (git for Windows).
	"GIT_REDIRECT_STDIN", "GIT_REDIRECT_STDOUT", "GIT_REDIRECT_STDERR",
	// The protocols allowed.
	"GIT_PROTOCOL_FROM_USER",
}

// mustDropButNet are left out by every Policy but Net, which keeps the user's ssh command
// and askpass.
var mustDropButNet = []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS"}

// mustSet are set by every Policy to these values, whatever the Env held: the history git
// reads is the one it sends (no replace refs, no grafts; sameHistory).
var mustSet = map[string]string{
	"GIT_NO_REPLACE_OBJECTS": "1",
	"GIT_GRAFT_FILE":         noGrafts,
}

// noGrafts is a graft file that cannot exist, written out on its own (noGraftFile).
var noGrafts = filepath.Join(os.DevNull, "yugao-no-grafts")

// checkMustSet reports a name of mustSet that vars do not end up with (the last of a name
// winning) or hold more than once.
func checkMustSet(t *testing.T, what string, vars []string) {
	t.Helper()
	last := lastValues(vars)
	for k, v := range mustSet {
		n := 0
		for _, kv := range vars {
			if name, _, _ := strings.Cut(kv, "="); name == k {
				n++
			}
		}
		if n != 1 || last[k] != v {
			t.Errorf("%s: %s=%q (%d times), want %q once", what, k, last[k], n, v)
		}
	}
}
