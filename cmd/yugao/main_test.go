package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// Every git of the tests runs with gitfixture's environment, the process's, set before any
// test runs (openspec/changes/archive/2026-12-14-test-env design-tests.md 6 章).
func init() {
	fakeherdr.Run() // (the test's binary is also the fake herdr: tui_nudge_test.go)
	if err := gitfixture.ProcessEnv(); err != nil {
		panic(err)
	}
}

func run(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), errOut.String(), err
}

func setVersion(t *testing.T, v, c, d string) {
	t.Helper()
	oldV, oldC, oldD := version, commit, date
	version, commit, date = v, c, d
	t.Cleanup(func() { version, commit, date = oldV, oldC, oldD })
	setBuildInfo(t, nil)
}

// setBuildInfo makes readBuildInfo return info (nil: no build info).
func setBuildInfo(t *testing.T, info *debug.BuildInfo) {
	t.Helper()
	old := readBuildInfo
	readBuildInfo = func() (*debug.BuildInfo, bool) { return info, info != nil }
	t.Cleanup(func() { readBuildInfo = old })
}

// A build without -ldflags (`go install …@v1.2.3`) takes the version, commit and date
// from the build info; -X flags win over it, and "(devel)" stays "dev".
func TestVersionFromBuildInfo(t *testing.T) {
	vcs := []debug.BuildSetting{{Key: "vcs.revision", Value: "0123456789abcdef0123"}, {Key: "vcs.time", Value: "2026-12-01T00:00:00Z"}}
	for _, tc := range []struct {
		name    string
		v, c, d string
		info    *debug.BuildInfo
		want    string
	}{
		{"go install", "dev", "", "", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, "yugao version 1.2.3\n"},
		{"checkout", "dev", "", "", &debug.BuildInfo{Main: debug.Module{Version: "v0.1.1-0.20261201000000-0123456789ab"}, Settings: vcs},
			"yugao version 0.1.1-0.20261201000000-0123456789ab (commit 0123456789ab, 2026-12-01T00:00:00Z)\n"},
		{"devel", "dev", "", "", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "yugao version dev\n"},
		{"ldflags win", "9.8.7", "", "", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Settings: vcs}, "yugao version 9.8.7\n"},
		{"ldflags commit wins", "dev", "fedcba987654", "", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}, Settings: vcs},
			"yugao version 1.2.3 (commit fedcba987654, 2026-12-01T00:00:00Z)\n"},
		{"control characters", "dev", "", "", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3\x1b[31m"}}, "yugao version 1.2.3[31m\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setVersion(t, tc.v, tc.c, tc.d)
			setBuildInfo(t, tc.info)
			out, _, err := run(t, "version")
			if err != nil || out != tc.want {
				t.Errorf("yugao version = %q, %v; want %q", out, err, tc.want)
			}
		})
	}
}

// `yugao version` and `yugao --version` print the same line.
func TestVersion(t *testing.T) {
	for _, tc := range []struct{ v, c, d, want string }{
		{"dev", "", "", "yugao version dev\n"},
		{"1.2.3", "fedcba9876543210fedcba9876543210fedcba98", "2026-12-04T01:02:03Z", "yugao version 1.2.3 (commit fedcba987654, 2026-12-04T01:02:03Z)\n"},
		{"1.2.3", "abc", "", "yugao version 1.2.3 (commit abc)\n"},
	} {
		setVersion(t, tc.v, tc.c, tc.d)
		for _, args := range [][]string{{"version"}, {"--version"}} {
			out, _, err := run(t, args...)
			if err != nil || out != tc.want {
				t.Errorf("yugao %v = %q, %v; want %q", args, out, err, tc.want)
			}
		}
	}
}

// version takes no arguments, and an unknown command is an error.
func TestBadArguments(t *testing.T) {
	if _, _, err := run(t, "version", "extra"); err == nil {
		t.Error("version extra: no error")
	}
	if _, _, err := run(t, "no-such-command"); err == nil {
		t.Error("an unknown command: no error")
	}
}

// The -X flags of a release build reach the variables: the linker ignores a -X for a
// symbol that is not there, so a renamed variable would quietly give released binaries
// "dev". The built binary writes nothing to the data folders.
func TestLdflagsSetTheVersion(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	bin := filepath.Join(t.TempDir(), "yugao")
	ldflags := "-X main.version=9.8.7 -X main.commit=fedcba9876543210 -X main.date=2026-12-04T01:02:03Z"
	if out, err := exec.Command("go", "build", "-ldflags", ldflags, "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	home := t.TempDir()
	cmd := exec.Command(bin, "version")
	cmd.Env = append(os.Environ(), "HOME="+home,
		"XDG_DATA_HOME="+home, "XDG_CONFIG_HOME="+home, "XDG_CACHE_HOME="+home, "XDG_STATE_HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("yugao version: %v\n%s", err, out)
	}
	if got, want := string(out), "yugao version 9.8.7 (commit fedcba987654, 2026-12-04T01:02:03Z)\n"; got != want {
		t.Errorf("yugao version = %q, want %q", got, want)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("version wrote to the data folders: %v", entries)
	}
}
