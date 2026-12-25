package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The MCP server has no tool that migrates a store, nor one that reads or changes the
// settings (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 5.2): an agent migrates
// nothing through it, whatever [store] migrate says. `yugao repos migrate` is the user's
// (a terminal's y, or the settings an agent cannot write).
func TestAttackNoToolMigratesStores(t *testing.T) {
	t.Parallel()
	names := slices.Clone(ToolNamesFor(true))
	names = append(names, toolNamesOf(t, connect(t, &Server{Version: "test", Lang: i18n.En, Tools: mustSet(t, "all")}, "a"))...)
	if len(names) < 2*len(ToolNames) {
		t.Fatalf("%d names of %d tools", len(names), len(ToolNames))
	}
	for _, n := range names {
		for _, word := range []string{"migrat", "upgrade", "config", "setting", "store", "schema", "backup"} {
			if strings.Contains(strings.ToLower(n), word) {
				t.Errorf("tool %s (%s)", n, word)
			}
		}
	}
}
