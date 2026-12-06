package main

import (
	"os"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/wire"
	"github.com/spf13/cobra"
)

// mcpCommand is `yugao mcp`: the MCP server on stdio, on the repository of the current
// directory (design.md 6 章).
func mcpCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "エージェント向けの MCP サーバー (stdio) を動かす",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			s, err := wire.OpenMCP(cmd.Context(), dir, sendModeSetting())
			if err != nil {
				return err
			}
			defer s.Close()
			srv := &mcpserver.Server{Review: s.Review, Query: s.Query, Sync: s.Sync, Status: s.Status, Version: versionString()}
			return srv.Run(cmd.Context())
		},
	}
}
