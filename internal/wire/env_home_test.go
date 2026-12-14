package wire

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// noHomeEnv is an Env without HOME (its folders under the test's own), while the process
// has a HOME of its own (testguard's private folder): what is read must come from the Env
// (openspec/changes/archive/2026-12-14-test-env design.md 2.1).
func noHomeEnv(t *testing.T) env.Env {
	t.Helper()
	base := t.TempDir()
	return env.Map(map[string]string{
		"XDG_CONFIG_HOME": filepath.Join(base, "config"),
		"XDG_DATA_HOME":   filepath.Join(base, "data"),
		"XDG_CACHE_HOME":  filepath.Join(base, "cache"),
		"XDG_STATE_HOME":  filepath.Join(base, "state"),
		"PATH":            tget(t, "PATH"),
	})
}

// The home is decided once, from the Env given: none without HOME there, whatever the
// process's HOME is.
func TestOptionsHomeFromTheEnv(t *testing.T) {
	t.Parallel()
	e := noHomeEnv(t)
	if h := newOptions([]Option{WithEnv(e)}).home; h != "" {
		t.Errorf("no HOME in the Env: home %q (the process's HOME was read)", h)
	}
	mine := t.TempDir()
	if h := newOptions([]Option{WithEnv(env.Map(map[string]string{"HOME": mine}))}).home; h != mine {
		t.Errorf("the Env's HOME: home %q, want %q", h, mine)
	}
}

// Without a home, [agent]'s ~/ is not expanded (to the process's home or any): the asker
// is refused, as before when the home was not known.
func TestAskerNoHomeInTheEnv(t *testing.T) {
	t.Parallel()
	e := noHomeEnv(t)
	for name, a := range map[string]settings.AgentConfig{
		"command":      {Command: []string{"~/bin/agent"}},
		"exchange_dir": {ExchangeDir: "~/exchange"},
	} {
		_, err := Asker(settings.Config{Agent: a}, WithEnv(e))
		if err == nil || !strings.Contains(err.Error(), "ホームフォルダが分かりません") {
			t.Errorf("%s: %v, want the no-home error", name, err)
		}
	}
}

// The cross-repo view's home (what the TUI writes ~ with) is the Env's: none here.
func TestOpenCrossNoHomeInTheEnv(t *testing.T) {
	t.Parallel()
	e := noHomeEnv(t)
	cs, err := OpenCross(context.Background(), t.TempDir(), WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	if cs.Home != "" {
		t.Errorf("CrossServices.Home = %q, want none", cs.Home)
	}
	mine := t.TempDir()
	e = env.Map(map[string]string{"HOME": mine, "XDG_CONFIG_HOME": filepath.Join(t.TempDir(), "c")})
	cs, err = OpenCross(context.Background(), t.TempDir(), WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	if cs.Home != mine {
		t.Errorf("CrossServices.Home = %q, want the Env's %q", cs.Home, mine)
	}
}

// Without WithGitHubClient, the client's token comes from the gh found in the Env's PATH,
// run with the Env's variables: not the process's gh.
func TestNewClientRunsTheEnvsGH(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	mark := filepath.Join(t.TempDir(), "ran")
	script := "#!/bin/sh\necho \"$YUGAO_TEST_MARK\" > " + mark + "\necho gho_fromtheenv\n"
	testenv.WriteScript(t, filepath.Join(bin, "gh"), script)
	// The process has no YUGAO_TEST_MARK (a gh of its PATH, run by mistake, would find no
	// token either: its HOME and XDG folders are testguard's).
	e := env.Map(map[string]string{"PATH": bin, "YUGAO_TEST_MARK": "env"})
	c, err := newOptions([]Option{WithEnv(e)}).newClient()(context.Background())
	if err != nil || c == nil {
		t.Fatalf("client: %v", err)
	}
	b, err := os.ReadFile(mark)
	if err != nil {
		t.Fatalf("the Env's gh did not run: %v", err)
	}
	if got := strings.TrimSpace(string(b)); got != "env" {
		t.Errorf("gh ran with %q, want the Env's variables", got)
	}
}
