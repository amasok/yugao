package main

import (
	"context"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/wire"
)

// newNudge is what puts a line in an agent's terminal ([agent] notify, #433,
// openspec/changes/archive/2026-12-26-agent-nudge), one for every screen of this process: nil when the setting
// is "wait" or is not used, and refused why it is not. stop ends it: nothing is put after.
func newNudge(ctx context.Context, e env.Env, dir string, cfg settings.Config) (n *tui.Nudge, stop func(), refused string) {
	desk, refused := wire.NudgeDesk(ctx, dir, cfg, wire.WithEnv(e))
	if desk == nil {
		return nil, func() {}, refused
	}
	home, _ := env.Home(e) // ("": the folders are shown whole)
	return tui.NewNudge(desk, home), desk.Stop, refused
}

// nudgeRepo is what the screens on s read for it (nil when there is none).
func nudgeRepo(s *wire.Services, theme screenOptions) *tui.NudgeRepo {
	if theme.nudge == nil || s.Query == nil {
		return nil
	}
	e := wire.WithEnv(theme.env)
	return &tui.NudgeRepo{Repo: s.NudgeRepo(), HandOff: s.Query.NudgeHandOff, Request: s.Query.NudgeRequest,
		Latest: s.Query.NudgeLatest, See: s.NudgeSee(e), Worktree: s.NudgeWorktree(e)}
}
