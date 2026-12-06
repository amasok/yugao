package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/settings"
)

// wire.Asker's refusals (Issue #35 stage 1, design.md 1・2 章).
func TestAskerRefusals(t *testing.T) {
	if _, err := Asker(settings.Config{}); !errors.Is(err, ErrNoAgent) {
		t.Errorf("no [agent]: %v", err)
	}
	// Written by someone else: the reason is the settings', whatever is left.
	refused := settings.Config{
		AgentRefused: "設定ファイルをほかの人が書けるので [agent] command を使いません",
		Agent:        settings.AgentConfig{Command: []string{"claude"}},
	}
	if a, err := Asker(refused); a != nil || err == nil || !strings.Contains(err.Error(), "ほかの人が書ける") {
		t.Errorf("refused: %v %v", a, err)
	}
	// Only the shared folder: not yet in stage 1.
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: "/tmp/x"}}); a != nil || !errors.Is(err, ErrNoExchangeDir) {
		t.Errorf("exchange_dir only: %v %v", a, err)
	}
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"claude", "-p"}, Timeout: "1m"}}); err != nil || a == nil {
		t.Errorf("command: %v %v", a, err)
	}
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{}}}); a != nil || !errors.Is(err, ErrNoAgent) {
		t.Errorf("empty command: %v %v", a, err)
	}
}

func TestAskerNoHomeForTilde(t *testing.T) {
	t.Setenv("HOME", "")
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"~/bin/claude"}}})
	if a != nil || err == nil || !strings.Contains(err.Error(), "展開できません") {
		t.Errorf("%v %v", a, err)
	}
}
