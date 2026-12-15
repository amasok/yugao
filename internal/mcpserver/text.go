package mcpserver

import "github.com/amasok/yugao/internal/i18n"

// The texts of the other repositories (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 3 章), in
// both languages. The server's other errors are still Japanese only (errors.New); only
// these new ones are pairs. None holds the agent's input or a path.
var (
	tRepoRequired = i18n.New("repo を渡してください (このサーバーはリポジトリの外で起動しています。list_repos で選べます)",
		"Pass repo (this server runs outside a repository; see list_repos)")
	tRepoArg = i18n.New("repo は owner/name の形で渡してください", "Pass repo as owner/name")

	// tReposNote is the instructions' paragraph when [mcp] repos is not empty
	// (design-mcp.md 1 章).
	tReposNote = i18n.New("- repo (owner/name) を渡すと、利用者が許したほかのリポジトリを扱えます。許したものは list_repos で見ます。同じ変更には、いつも同じ repo を渡してください。",
		"- Passing repo (owner/name) lets you work on another repository the user allowed. list_repos shows the ones allowed. Always pass the same repo for the same change.")
)

// The errors of repo.
var (
	// ErrRepoRequired is a tool called without repo on a server that runs outside a
	// repository.
	ErrRepoRequired = i18n.Errorf(tRepoRequired)
	// ErrRepoArg is repo passed to a server whose tools do not take it ([mcp] repos is
	// empty): the schema refuses it first, this is the second guard.
	ErrRepoArg = i18n.Errorf(tRepoArg)
)
