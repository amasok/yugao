package main

import (
	"runtime/debug"
	"strings"
	"testing"
)

// [store] migrate (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 2 章) at the entry
// point: a release's build is the one whose -ldflags set the version, and a value that is
// neither "ask" nor "auto" stops the TUI before it opens.

func TestReleaseBuildIsTheLdflagsVersion(t *testing.T) {
	for _, tc := range []struct {
		name string
		v    string
		info *debug.BuildInfo
		want bool
	}{
		{"go build", "dev", nil, false},
		// The build info has a version (`go install …@v1.2.3`, a checkout of a branch): not
		// taken for a release's.
		{"go install", "dev", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, false},
		{"checkout", "dev", &debug.BuildInfo{Main: debug.Module{Version: "v0.1.1-0.20261201000000-0123456789ab"}}, false},
		{"release", "1.2.3", nil, true},
	} {
		setVersion(t, tc.v, "", "")
		setBuildInfo(t, tc.info)
		if got := releaseBuild(); got != tc.want {
			t.Errorf("%s: releaseBuild() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTUIStopsOnStoreMigrateMistake(t *testing.T) {
	keysRepo(t, "[store]\nmigrate = \"always\"\n")
	_, _, err := run(t, "tui")
	if err == nil || !strings.Contains(err.Error(), `store.migrate: unknown value "always"`) || strings.Contains(err.Error(), "端末で開いて") {
		t.Fatalf("yugao tui: %v, want the setting's mistake", err)
	}
	// The other entry points, which do not migrate, are stopped as by any mistake of the
	// settings or not at all: the TUI is the one that must not open.
	keysRepo(t, "[store]\nmigrate = \"auto\"\n")
	if _, _, err := run(t, "tui"); err == nil || !strings.Contains(err.Error(), "端末で開いて") {
		t.Errorf("yugao tui with auto: %v, want only the refusal without a terminal", err)
	}
}
