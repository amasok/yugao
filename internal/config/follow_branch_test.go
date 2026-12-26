package config

import (
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
)

// [github] follow_branch: the TUI follows "Update branch" unless it says false
// (openspec/changes/archive/2026-12-26-send-all design-follow.md 7 章).
func TestGitHubFollowBranchSetting(t *testing.T) {
	if !settings.Default().GitHub.FollowsBranch() {
		t.Error("off by default")
	}
	for body, want := range map[string]any{
		"":                                   true,
		"[github]\nartifacts = false\n":      true,
		"[github]\nfollow_branch = true\n":   true,
		"[github]\nfollow_branch = false\n":  false,
		"[github]\nfollow_branch = \"no\"\n": "error",
	} {
		writeConfig(t, body)
		cfg, err := Load(env.OS())
		if want == "error" {
			if err == nil {
				t.Errorf("%q: read", body)
			}
			continue
		}
		if err != nil || cfg.GitHub.FollowsBranch() != want {
			t.Errorf("%q = %v, %v", body, cfg.GitHub.FollowsBranch(), err)
		}
	}
}
