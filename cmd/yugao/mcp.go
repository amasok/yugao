package main

import (
	"os"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/wire"
	"github.com/spf13/cobra"
)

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
			return srv.Run(cmd.Context())
		},
	}
}
