// Written from asagao's internal/agentask/command_other.go.

//go:build !unix

package agentask

import (
	"context"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
)

// NewCommand: running the agent's command is unix only (its process group is stopped as a
// whole there).
func NewCommand([]string, time.Duration, env.Env) Asker { return unsupported{} }

type unsupported struct{}

func (unsupported) Ask(context.Context, string) (Answer, error) {
	return Answer{}, i18n.Errorf(tUnsupported)
}
