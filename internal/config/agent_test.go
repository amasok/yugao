package config

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
)

// A config.toml that still has the lines for running an agent (#353) is read, whatever is
// in them (what used to be refused too): the rest of the settings are taken, and one line,
// without the values, says the lines are not used.
func TestGoneAgentKeysAreReadOver(t *testing.T) {
	const rest = "auto_request = \"reply\"\n[ui]\ntheme = \"dark\"\n"
	for _, lines := range []string{
		"[agent]\ncommand = [\"SECRET\", \"-p\"]\ntimeout = \"2m\"\n",
		"[agent]\nexchange_dir = \"~/SECRET\"\n",
		"[agent]\ntimeout = \"SECRET\"\n",
		"[agent]\ncommand = [\"SECRET\"]\nexchange_dir = \"SECRET\"\n",
		"[agent]\ncommand = \"SECRET\"\ntimeout = 5\nexchange_dir = [1]\n",
		"[agent]\ncommand = []\n",
		"[agent]\ncommand = [\"sbx\", \"exec\", \"-t\", \"SECRET\\u001b\\u0000\"]\n",
		"[agent]\nCommand = [\"SECRET\"]\n",
		"[agent]\ncommand.x = \"SECRET\"\n",
	} {
		writeConfig(t, lines+rest)
		cfg, err := Load(env.OS())
		if err != nil {
			t.Errorf("%q: %v", lines, err)
			continue
		}
		if cfg.UI.Theme != "dark" || cfg.Agent.AutoRequestMode() != settings.AutoRequestReply {
			t.Errorf("%q: the rest was not taken: %+v", lines, cfg)
		}
		if n := cfg.AgentKeysUnused; n != tAgentKeysUnused.In(i18n.Default()) || strings.Contains(n, "\n") || strings.Contains(n, "SECRET") {
			t.Errorf("%q: note %q", lines, n)
		}
	}
}

// Nothing is said without those lines, nor for the same names elsewhere or an unknown name.
func TestGoneAgentKeysSaysNothingOtherwise(t *testing.T) {
	for _, body := range []string{
		"",
		"[agent]\n",
		"[agent]\nauto_request = \"reply\"\n",
		"# [agent]\n# command = [\"claude\"]\n",
		"[agent]\nother = 1\n",
		"[other]\ncommand = [\"claude\"]\ntimeout = \"5m\"\n",
		"command = [\"claude\"]\n",
	} {
		writeConfig(t, body)
		if cfg, err := Load(env.OS()); err != nil || cfg.AgentKeysUnused != "" {
			t.Errorf("%q: note %q, %v", body, cfg.AgentKeysUnused, err)
		}
	}
}
