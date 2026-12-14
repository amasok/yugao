//go:build !windows

package ghq

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// The least ghq's (and its git's) environment must leave out (openspec/changes/archive/2026-12-14-test-env
// design-process.md 3.4, Policy Ghq), written out here on its own: ghq root and git config
// do not go to the network, so the user's ssh command and askpass are left out too.
var mustDrop = []string{
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_IMPLICIT_WORK_TREE",
	"GIT_SHALLOW_FILE", "GIT_DIFF_OPTS",
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0",
	"GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_EDITOR",
	"GIT_TRACE", "GIT_TRACE_PACKET", "GIT_TRACE2_EVENT",
	"GIT_PROTOCOL_FROM_USER",
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS",
}

// ghq is given none of mustDrop: a GIT_SSH_COMMAND or GIT_EXEC_PATH of the Env would make
// the git that ghq runs run another program.
func TestRootsGivesGhqGitsRule(t *testing.T) {
	out := filepath.Join(realDir(t, "out"), "seen")
	m := map[string]string{
		"PATH":                fakePath(t, "env > "+out+"\n"),
		"GIT_CONFIG_GLOBAL":   os.DevNull,
		"GIT_TERMINAL_PROMPT": "1",
		"YUGAO_MINE":          "mine",
	}
	for _, k := range mustDrop {
		m[k] = "/evil"
	}
	m["GIT_GRAFT_FILE"] = "/evil"
	m["GIT_NO_REPLACE_OBJECTS"] = "0"
	Roots(context.Background(), env.Map(m))
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, kv := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		k, v, _ := strings.Cut(kv, "=")
		seen[k] = v
	}
	for _, k := range mustDrop {
		if _, ok := seen[k]; ok {
			t.Errorf("%s is given to ghq", k)
		}
	}
	// The history ghq's git would read is the one yugao's gits read: no replace refs, no
	// grafts.
	if seen["GIT_NO_REPLACE_OBJECTS"] != "1" || seen["GIT_GRAFT_FILE"] != filepath.Join(os.DevNull, "yugao-no-grafts") {
		t.Errorf("ghq saw GIT_NO_REPLACE_OBJECTS=%q GIT_GRAFT_FILE=%q", seen["GIT_NO_REPLACE_OBJECTS"], seen["GIT_GRAFT_FILE"])
	}
	if seen["GIT_TERMINAL_PROMPT"] != "0" || seen["YUGAO_MINE"] != "mine" || seen["GIT_CONFIG_GLOBAL"] != os.DevNull {
		t.Errorf("ghq saw %q", seen)
	}
}
