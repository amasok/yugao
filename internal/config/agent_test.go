package config

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

// agentConfig reads body as config.toml's text and checks it as LoadFile does.
func agentConfig(t *testing.T, body string) error {
	t.Helper()
	cfg := settings.Default()
	if err := toml.Unmarshal([]byte(body), &cfg); err != nil {
		return err
	}
	return validate(cfg)
}

// [agent] is refused when it is written wrong (Issue #35, design.md 2 章; the same set as
// asagao's).
func TestAgentConfigRefused(t *testing.T) {
	for _, tc := range []struct{ toml, want string }{
		{"[agent]\ncommand = [\"claude\"]\nexchange_dir = \"/tmp/x\"", "どちらか 1 つ"},
		{"[agent]\ncommand = []", "空です"},
		{"[agent]\ncommand = [\"\"]", "先頭"},
		{"[agent]\ncommand = [\"claude\", \"a\\u0000b\"]", "NUL"},
		{"[agent]\ncommand = [\"./bin/claude\"]", "名前だけ"},
		{"[agent]\ncommand = [\"bin/claude\"]", "名前だけ"},
		{"[agent]\ncommand = [\"claude\"]\ntimeout = \"5s\"", "agent.timeout"},
		{"[agent]\ncommand = [\"claude\"]\ntimeout = \"31m\"", "agent.timeout"},
		{"[agent]\ncommand = [\"claude\"]\ntimeout = \"soon\"", "agent.timeout"},
		{"[agent]\nexchange_dir = \"share/ask\"", "agent.exchange_dir"},
		{"[agent]\nexchange_dir = \"/a\\u0000b\"", "NUL"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"box\", \"claude\", \"-p\"]", "-i が要ります"},
		{"[agent]\ncommand = [\"sbx\", \"--no-input\", \"exec\", \"-it\", \"box\", \"claude\", \"-p\"]", "-t は使えません"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"-ti\", \"box\"]", "-t は使えません"},
		{"[agent]\ncommand = [\"/usr/local/bin/sbx\", \"exec\", \"-i\", \"--tty\", \"box\", \"claude\"]", "-t は使えません"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"--interactive=false\", \"box\", \"claude\"]", "-i が要ります"},
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"-e\", \"-i\", \"box\", \"claude\"]", "-i が要ります"}, // -i is -e's value
		{"[agent]\ncommand = [\"sbx\", \"exec\", \"--workdir\", \"-i\", \"box\", \"x\"]", "-i が要ります"},
	} {
		err := agentConfig(t, tc.toml)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.toml, err, tc.want)
		}
	}
}

func TestAgentConfigAccepted(t *testing.T) {
	for _, body := range []string{
		"",
		"[agent]\ncommand = [\"claude\", \"-p\", \"--tools\", \"\", \"--strict-mcp-config\"]\ntimeout = \"10s\"",
		"[agent]\ncommand = [\"~/bin/claude\"]\ntimeout = \"30m\"",
		"[agent]\ncommand = [\"/opt/claude\"]",
		"[agent]\nexchange_dir = \"~/share/ask\"",
		"[agent]\ncommand = [\"sbx\", \"--no-input\", \"exec\", \"-i\", \"box\", \"claude\", \"-p\", \"--tools\", \"\", \"--strict-mcp-config\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"--interactive\", \"box\", \"claude\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"-e\", \"X=1\", \"-i\", \"box\", \"claude\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"--env=X\", \"-w\", \"/w\", \"-i\", \"box\", \"tool\", \"-t\"]",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"-i\", \"box\", \"tool\", \"-t\"]",
		"[agent]\ncommand = [\"sbx\", \"ls\"]",
	} {
		if err := agentConfig(t, body); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// LoadFile keeps a good [agent], and a refused one does not leave a command to run.
func TestLoadAgent(t *testing.T) {
	writeConfig(t, "[agent]\ncommand = [\"claude\", \"-p\"]\ntimeout = \"2m\"\n")
	cfg, err := Load(env.OS())
	if err != nil || len(cfg.Agent.Command) != 2 || cfg.AgentRefused != "" || cfg.Agent.TimeoutDuration() != 2*time.Minute {
		t.Fatalf("Load = %+v %q, %v", cfg.Agent, cfg.AgentRefused, err)
	}
	writeConfig(t, "[agent]\ncommand = [\"claude\"]\ntimeout = \"1s\"\n")
	cfg, err = Load(env.OS())
	if err == nil || len(cfg.Agent.Command) != 0 {
		t.Fatalf("refused [agent]: %+v, %v", cfg.Agent, err)
	}
}

// A config.toml that the group or anyone can write does not have its command run
// (design.md 2 章); the rest of the settings are still read.
func TestAgentCommandOfWritableConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix only")
	}
	path := writeConfig(t, "[ui]\ntheme = \"dark\"\n[agent]\ncommand = [\"claude\"]\n")
	for _, mode := range []os.FileMode{0o620, 0o602} {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(env.OS())
		if err != nil || len(cfg.Agent.Command) != 0 || !strings.Contains(cfg.AgentRefused, "ほかの人が書ける") || cfg.UI.Theme != "dark" {
			t.Fatalf("%o: %v %+v %q %q", mode, err, cfg.Agent, cfg.AgentRefused, cfg.UI.Theme)
		}
	}
	// exchange_dir alone is not refused for the file's mode (it runs nothing).
	if err := os.WriteFile(path, []byte("[agent]\nexchange_dir = \"/tmp/x\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o620); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(env.OS()); err != nil || cfg.AgentRefused != "" || cfg.Agent.ExchangeDir != "/tmp/x" {
		t.Fatalf("exchange_dir: %v %+v %q", err, cfg.Agent, cfg.AgentRefused)
	}
}

func TestAgentTimeoutAndExpansion(t *testing.T) {
	for in, want := range map[string]time.Duration{"": settings.DefaultAgentTimeout, "10s": 10 * time.Second, "30m": 30 * time.Minute, "x": settings.DefaultAgentTimeout, "1h": settings.DefaultAgentTimeout} {
		if got := (settings.AgentConfig{Timeout: in}).TimeoutDuration(); got != want {
			t.Errorf("TimeoutDuration(%q) = %v, want %v", in, got, want)
		}
	}
	home := t.TempDir()
	a := settings.AgentConfig{Command: []string{"~/bin/claude", "~/x"}, ExchangeDir: "~/share/ask/"}
	if got := a.ExpandedCommand(home); got[0] != home+"/bin/claude" || got[1] != "~/x" {
		t.Errorf("ExpandedCommand = %q", got)
	}
	if a.Command[0] != "~/bin/claude" {
		t.Errorf("ExpandedCommand changed the settings: %q", a.Command)
	}
	if got := a.ExpandedExchangeDir(home); got != home+"/share/ask" {
		t.Errorf("ExpandedExchangeDir = %q", got)
	}
	if (settings.AgentConfig{}).ExpandedCommand(home) != nil || (settings.AgentConfig{}).ExpandedExchangeDir(home) != "" {
		t.Error("an empty [agent] expanded to something")
	}
	// No home folder (""): a "~/" is not expanded, whatever the process's HOME is.
	if a.ExpandedCommand("") != nil || a.ExpandedExchangeDir("") != "" {
		t.Error("expanded without a home folder")
	}
	if got := (settings.AgentConfig{Command: []string{"/bin/agent"}, ExchangeDir: "/x/y/"}); got.ExpandedExchangeDir("") != "/x/y" || got.ExpandedCommand("")[0] != "/bin/agent" {
		t.Error("an absolute [agent] needs no home folder")
	}
}
