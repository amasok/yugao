// Written from asagao's internal/wire/agent.go (stage 1 of openspec/changes/ask-agent:
// the shared folder comes in stage 2).

package wire

import (
	"errors"

	"github.com/amasok/yugao/internal/agentask"
	"github.com/amasok/yugao/internal/settings"
)

// ErrNoAgent is a question asked without [agent] in the settings.
var ErrNoAgent = errors.New("[agent] がありません。設定ファイルに command を書いてください (docs/agents.md)")

// ErrNoExchangeDir is a question asked with only [agent] exchange_dir, before the shared
// folder can be used (design.md 1 章: the settings are still read).
var ErrNoExchangeDir = errors.New("共有フォルダでの受け渡しは、まだ使えません ([agent] command を使ってください)")

// Asker is the agent of [agent] in cfg (Issue #35): its command, run for each question.
// It refuses when there is none, when a command is set in a config.toml someone else can
// write (cfg.AgentRefused), and for exchange_dir (not yet).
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
		return nil, ErrNoExchangeDir
	}
	return nil, ErrNoAgent
}
