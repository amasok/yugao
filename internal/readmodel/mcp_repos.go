package readmodel

import "github.com/amasok/yugao/internal/termsafe"

// MCPReposSchemaVersion is the version of list_repos's output.
const MCPReposSchemaVersion = 1

// MCPRepos is list_repos's output (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.1): the
// repositories the user allowed the MCP server, by scope only. No path, no count of the
// registration, nothing about what is not allowed.
type MCPRepos struct {
	SchemaVersion int       `json:"schema_version"`
	Repos         []MCPRepo `json:"repos"`
}

// MCPRepo is one allowed repository: its scope (the registration's owner/name), and
// whether it is not on this computer (Missing) or registered in a bare form (Bare).
type MCPRepo struct {
	Scope   string `json:"scope"`
	Missing bool   `json:"missing,omitempty"`
	Bare    bool   `json:"bare,omitempty"`
}

// MCPRepoOf is the row of scope, made safe.
func MCPRepoOf(scope string, missing, bare bool) MCPRepo {
	return MCPRepo{Scope: termsafe.Visible(scope), Missing: missing, Bare: bare}
}
