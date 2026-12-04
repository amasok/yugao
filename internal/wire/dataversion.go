package wire

import "context"

// DataVersion changes when another process (the MCP server, the CLI) writes the store:
// the TUI reads it every second to show those writes (design.md 3.6).
func (s *Services) DataVersion(ctx context.Context) (int64, error) {
	return s.store.DataVersion(ctx)
}
