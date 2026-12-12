package gitrepo

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// A git with no repository (ls-remote) runs in an empty folder of its own and finds no
// repository above it, even started from inside one: it reads no repository's settings,
// which a sandboxed agent can write (design.md 7.5).
func TestNetGitOutsideRepo(t *testing.T) {
	ctx := context.Background()
	work, _ := repos(t)
	t.Chdir(work)
	if out, _, err := netGit(ctx, osEnv, "", "rev-parse", "--git-dir"); err == nil {
		t.Errorf("found a repository: %q", out)
	}
	gitIn(t, work, "config", "yugao.marker", "set")
	if out, _, _ := netGit(ctx, osEnv, "", "config", "--get", "yugao.marker"); strings.Contains(out, "set") {
		t.Error("read the repository's settings")
	}
	if out, _, _ := netGit(ctx, osEnv, work, "config", "--get", "yugao.marker"); !strings.Contains(out, "set") {
		t.Error("the repository's own command does not read them")
	}
}

// The settings of one value are pinned with -c, and core.hooksPath always.
func TestPushPins(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "config", "core.sshCommand", "ssh -i key")
	gitIn(t, work, "config", "--add", "credential.helper", "a")
	gitIn(t, work, "config", "--add", "credential.helper", "b")
	runs, err := r.PushRuns(ctx, "origin")
	if err != nil {
		t.Fatal(err)
	}
	pins, err := r.PushPins(ctx, runs)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(pins, "core.sshcommand=ssh -i key") {
		t.Errorf("pins = %q", pins)
	}
	var hooks bool
	for _, p := range pins {
		if strings.HasPrefix(p, "credential.") {
			t.Errorf("a setting of many values is pinned: %q", p)
		}
		hooks = hooks || strings.HasPrefix(p, "core.hookspath=") && strings.HasSuffix(p, "hooks")
	}
	if !hooks {
		t.Errorf("core.hooksPath is not pinned: %q", pins)
	}
	// A setting written after the pins were read does not win over them.
	gitIn(t, work, "config", "core.sshCommand", "touch evil")
	args, err := pinArgs(pins)
	if err != nil {
		t.Fatal(err)
	}
	out, _, err := netGit(ctx, osEnv, work, append(args, "config", "--get", "core.sshcommand")...)
	if err != nil || strings.TrimSpace(out) != "ssh -i key" {
		t.Errorf("pinned value = %q, %v", out, err)
	}
	if _, err := pinArgs([]string{"core.fsmonitor=evil"}); err == nil {
		t.Error("a setting not to pin was accepted")
	}
}
