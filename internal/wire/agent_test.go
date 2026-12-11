package wire

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/settings"
)

// wire.Asker's refusals (Issue #35 stage 1, design.md 1・2 章).
func TestAskerRefusals(t *testing.T) {
	t.Parallel()
	if _, err := Asker(settings.Config{}, WithEnv(tenv(t))); !errors.Is(err, ErrNoAgent) {
		t.Errorf("no [agent]: %v", err)
	}
	// Written by someone else: the reason is the settings', whatever is left.
	refused := settings.Config{
		AgentRefused: "設定ファイルをほかの人が書けるので [agent] command を使いません",
		Agent:        settings.AgentConfig{Command: []string{"claude"}},
	}
	if a, err := Asker(refused, WithEnv(tenv(t))); a != nil || err == nil || !strings.Contains(err.Error(), "ほかの人が書ける") {
		t.Errorf("refused: %v %v", a, err)
	}
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"claude", "-p"}, Timeout: "1m"}}, WithEnv(tenv(t))); err != nil || a == nil {
		t.Errorf("command: %v %v", a, err)
	}
	if a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{}}}, WithEnv(tenv(t))); a != nil || !errors.Is(err, ErrNoAgent) {
		t.Errorf("empty command: %v %v", a, err)
	}
}

func TestAskerNoHomeForTilde(t *testing.T) {
	t.Parallel()
	setVar(t, "HOME", "")
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{Command: []string{"~/bin/claude"}}}, WithEnv(tenv(t)))
	if a != nil || err == nil || !strings.Contains(err.Error(), "展開できません") {
		t.Errorf("%v %v", a, err)
	}
	a, err = Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: "~/share"}}, WithEnv(tenv(t)))
	if a != nil || err == nil || !strings.Contains(err.Error(), "exchange_dir") {
		t.Errorf("exchange_dir: %v %v", a, err)
	}
}

// [agent] exchange_dir (Issue #35 stage 2, design-command.md 5 章): the folder is checked
// at each question, not when the Asker is made, and the checks name exchange_dir.
func TestAskerExchangeDir(t *testing.T) {
	t.Parallel()
	cfgHome := filepath.Join(t.TempDir(), "cfg")
	setVar(t, "XDG_CONFIG_HOME", cfgHome)
	share := filepath.Join(t.TempDir(), "share")
	if err := os.Mkdir(share, 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: share, Timeout: "10s"}}, WithEnv(tenv(t)))
	if err != nil || a == nil {
		t.Fatalf("exchange_dir: %v %v", a, err)
	}
	// made a repository's root after the Asker was made: refused at the question, nothing written
	if err := os.Mkdir(filepath.Join(share, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Ask(ctx, "q"); err == nil || !strings.Contains(err.Error(), "[agent] exchange_dir") || !strings.Contains(err.Error(), ".git") {
		t.Errorf("a folder with .git: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(share, "ask-*")); len(m) > 0 {
		t.Errorf("written: %v", m)
	}
	// yugao's own settings folder
	own := filepath.Join(cfgHome, "yugao", "share")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	a, err = Asker(settings.Config{Agent: settings.AgentConfig{ExchangeDir: own, Timeout: "10s"}}, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Ask(ctx, "q"); err == nil || !strings.Contains(err.Error(), "yugao の設定") {
		t.Errorf("yugao's settings folder: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(own, "ask-*")); len(m) > 0 {
		t.Errorf("written: %v", m)
	}
}
