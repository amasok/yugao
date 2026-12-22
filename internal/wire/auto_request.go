package wire

import (
	"path/filepath"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/settings"
)

// The user's setting [agent] auto_request (#257, openspec/changes/pr-followup
// design-respond.md 2 章), read from config.toml at every sync and status, not when the
// process started: a running TUI or MCP server follows the file, and none goes on asking
// after the user turned it off. Settings that cannot be read ask nothing.

// autoRequests is the setting for the syncs, with since when it is on in the state
// folder's auto-request.json (approvalkey.AutoRequestFile), which may not be inside any of
// the repositories in.
type autoRequests struct {
	o  options
	in []approvalkey.Inside
}

func (a autoRequests) Since(now time.Time) (time.Time, bool, error) {
	cfg, err := config.Load(a.o.env)
	if err != nil {
		// Not known: nothing is asked, and since when it is on is kept (a file half written is
		// not the user turning it off).
		return time.Time{}, false, nil
	}
	state, err := stateDirOf(a.o)
	if err != nil {
		return time.Time{}, false, err
	}
	g := approvalkey.NewOthersGate(filepath.Join(state, approvalkey.AutoRequestFile), a.in)
	if cfg.Agent.AutoRequestMode() != settings.AutoRequestReply {
		return time.Time{}, false, approvalkey.ClearAutoRequest(g)
	}
	since, err := approvalkey.AutoRequestSince(g, now)
	return since, err == nil, err
}

var _ app.AutoRequests = autoRequests{}

// autoRequestMode is the setting's value as it is now, only read (settings.AutoRequestOff
// when it cannot be).
func autoRequestMode(o options) func() string {
	return func() string {
		cfg, err := config.Load(o.env)
		if err != nil {
			return settings.AutoRequestOff
		}
		return cfg.Agent.AutoRequestMode()
	}
}

// AutoRequest reports whether yugao asks the watching agent by itself now ([agent]
// auto_request), for the dashboard.
func (c *CrossServices) AutoRequest() bool {
	return c.autoRequest != nil && c.autoRequest() == settings.AutoRequestReply
}
