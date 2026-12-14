package main

import (
	"context"
	"errors"
	"os"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
	"github.com/spf13/cobra"
)

// errWebNotRunning is open_approval_page's words when no cross-repo web runs: it does not
// start one (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 5 章).
var errWebNotRunning = errors.New("yugao web が動いていません。利用者に yugao web を起動してもらってください")

// mcpOpenPage is open_approval_page's way to the running cross-repo web: its socket's open
// only (the web's process opens the browser, no URL comes back). nil when the settings'
// [web_approval] is not enabled.
func mcpOpenPage(e env.Env) func(ctx context.Context, webPath string) error {
	cfg, err := config.Load(e)
	if err != nil || !cfg.WebApproval.Enabled {
		return nil
	}
	return func(ctx context.Context, webPath string) error {
		err := webui.RequestOpen(ctx, e, webPath)
		if webui.ErrorCode(err) == webui.CodeNotRunning {
			return errWebNotRunning
		}
		return err
	}
}

// mcpCommand is `yugao mcp`: the MCP server on stdio, on the repository of the current
// directory (design.md 6 章).
func mcpCommand(e env.Env) *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server for agents (stdio)",
		Long: `Run the MCP server on stdin and stdout, on the repository of the current directory.
Its tools do what the CLI does (start_review, get_review, list_threads, get_diff,
add_comment, reply, mark_addressed, request_review, wait_for_review, ...) and return
the same JSON shapes; it writes as agent:mcp:<client name>. Like the CLI, it never
sends anything to GitHub without the user's approval in the TUI.

Register it with the agent's MCP client; it is not meant to be run by hand.`,
		Example: `  claude mcp add yugao -- yugao mcp`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			s, err := wire.OpenMCP(cmd.Context(), dir, wire.WithEnv(e), sendModeSetting(e))
			if err != nil {
				return err
			}
			defer s.Close()
			srv := &mcpserver.Server{Agent: s.Agent(), Status: s.Status, Approval: s.Approval,
				ApprovalList: s.ApprovalList,
				Version:      versionString(), Lang: cli.Lang(cmd)} // (decided once, at the start: design.md 4.2)
			srv.OpenPage = mcpOpenPage(e)
			return srv.Run(cmd.Context())
		},
	}
}
