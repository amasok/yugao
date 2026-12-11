// Written from asagao's internal/wire/agent.go.

package wire

import (
	"errors"

	"github.com/amasok/yugao/internal/agentask"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/privfile"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/xdg"
)

// ErrNoAgent is a question asked without [agent] in the settings.
var ErrNoAgent = i18n.Errorf(tNoAgent)

// Asker is the agent of [agent] in cfg (Issue #35): its command, run for each question,
// or its shared folder (exchange_dir), checked for each question
// (openspec/changes/archive/2026-12-06-ask-agent design-command.md 5 章). It refuses when there is none, and
// when a command is set in a config.toml someone else can write (cfg.AgentRefused).
//
// The command is looked for in, and run with, the environment of opts (WithEnv), whose
// home folder expands "~/".
func Asker(cfg settings.Config, opts ...Option) (agentask.Asker, error) {
	o := newOptions(opts)
	if cfg.AgentRefused != "" {
		return nil, errors.New(cfg.AgentRefused)
	}
	a := cfg.Agent
	if len(a.Command) > 0 {
		argv := a.ExpandedCommand(o.home)
		if len(argv) == 0 {
			return nil, i18n.Errorf(tCommandNoHome)
		}
		return agentask.NewCommand(argv, a.TimeoutDuration(), o.env), nil
	}
	if a.ExchangeDir != "" {
		dir := a.ExpandedExchangeDir(o.home)
		if dir == "" {
			return nil, i18n.Errorf(tExchangeNoHome)
		}
		own, home := xdg.OwnDirs(o.env), o.home
		// checked for each question: the folder may be changed while yugao runs
		open := func() (*privfile.Dir, error) { return privfile.OpenDirAs(dir, own, exchangeDir, home) }
		return agentask.NewFolder(open, a.TimeoutDuration()), nil
	}
	return nil, ErrNoAgent
}

// exchangeDir is how the errors of the folder's checks call [agent] exchange_dir.
var exchangeDir = privfile.Called{
	Name:   tExchangeName,
	Advice: tExchangeAdvice,
}
