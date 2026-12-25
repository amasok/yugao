package wire

import (
	"context"
	"slices"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
)

// OpenCommand is cfg's [open] command as a yugao started in dir may run it (#395,
// openspec/changes/archive/2026-12-25-open-command design.md 5.1): argv (nil when it is not used, or not set),
// and why it is not used (refused: a whole line to show, "" when it is used or just not
// set). It is used only when internal/config took it (of the form, from a config.toml that
// is the user's, no one else can write, and whose links can be followed), and the way to
// config.toml passes no registered repository, none of their worktrees, nor the repository
// dir is in (settingsOutside, as StoreAutoMigrate): a sandbox working in one of them cannot
// have written the command. The build is not looked at. git runs in dir only.
//
// Only `yugao tui` reads the setting: the MCP server and the CLI have no way to it.
func OpenCommand(ctx context.Context, dir string, cfg settings.Config, opts ...Option) (argv []string, refused string) {
	l := i18n.Default()
	no := func(why string) ([]string, string) { return nil, tOpenCommandUnused.F(l, why) }
	switch {
	case cfg.OpenCommandRefused != "":
		return no(termsafe.Visible(cfg.OpenCommandRefused))
	case len(cfg.Open.Command) == 0:
		return nil, ""
	}
	o := newOptions(opts)
	reg, err := o.registry()
	if err != nil {
		return no(tApproveNoRegistry.In(l))
	}
	here, err := placesOf(ctx, o, dir)
	if err != nil {
		return no(tApproveNoPlaces.In(l))
	}
	switch bad := settingsOutside(cfg.ReadChain, reg, here, o.home); {
	case bad == nil:
		return slices.Clone(cfg.Open.Command), ""
	case bad.entry != "":
		return nil, tOpenCommandUnusedFor.F(l, bad.why.In(l), bad.entry)
	default:
		return no(bad.why.In(l))
	}
}
