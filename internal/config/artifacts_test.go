package config

import (
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

// [github] artifacts: the sync reads a pull request's artifacts unless it says false
// (openspec/changes/archive/2026-12-25-pr-artifacts design.md 2 章).
func TestGitHubArtifactsSetting(t *testing.T) {
	if !settings.Default().GitHub.ReadsArtifacts() {
		t.Error("off by default")
	}
	for body, want := range map[string]any{
		"":                               true,
		"[github]\n":                     true,
		"[github]\nartifacts = true\n":   true,
		"[github]\nartifacts = false\n":  false,
		"[github]\nartifacts = \"no\"\n": "error",
		"[github]\nartifacts = 0\n":      "error",
	} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if want == "error" {
			if err == nil {
				t.Errorf("%q: read", body)
			}
			continue
		}
		if err != nil || cfg.GitHub.ReadsArtifacts() != want {
			t.Errorf("%q = %v, %v", body, cfg.GitHub.ReadsArtifacts(), err)
		}
	}
}
