// Written from asagao's internal/wire/agent.go.

package wire

import (
	"errors"

	"github.com/amasok/yugao/internal/agentask"
	"github.com/amasok/yugao/internal/privfile"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/xdg"
)

// ErrNoAgent is a question asked without [agent] in the settings.
var ErrNoAgent = errors.New("[agent] がありません。設定ファイルに command を書いてください (docs/agents.md)")

// Asker is the agent of [agent] in cfg (Issue #35): its command, run for each question,
// or its shared folder (exchange_dir), checked for each question
// (openspec/changes/archive/2026-12-06-ask-agent design-command.md 5 章). It refuses when there is none, and
// when a command is set in a config.toml someone else can write (cfg.AgentRefused).
func Asker(cfg settings.Config) (agentask.Asker, error) {
	if cfg.AgentRefused != "" {
		return nil, errors.New(cfg.AgentRefused)
	}
	a := cfg.Agent
	if len(a.Command) > 0 {
		argv := a.ExpandedCommand()
		if len(argv) == 0 {
			return nil, errors.New("[agent] command の ~/ を展開できません (ホームフォルダが分かりません)")
		}
		return agentask.NewCommand(argv, a.TimeoutDuration()), nil
	}
	if a.ExchangeDir != "" {
		dir := a.ExpandedExchangeDir()
		if dir == "" {
			return nil, errors.New("[agent] exchange_dir の ~/ を展開できません (ホームフォルダが分かりません)")
		}
		// checked for each question: the folder may be changed while yugao runs
		open := func() (*privfile.Dir, error) { return privfile.OpenDirAs(dir, xdg.OwnDirs(), exchangeDir) }
		return agentask.NewFolder(open, a.TimeoutDuration()), nil
	}
	return nil, ErrNoAgent
}

// exchangeDir is how the errors of the folder's checks call [agent] exchange_dir.
var exchangeDir = privfile.Called{
	Name:   "[agent] exchange_dir のフォルダ",
	Advice: "受け渡し専用のフォルダを作って exchange_dir に書いてください",
}
