package mcpserver

import "github.com/amasok/yugao/internal/i18n"

// The texts of the other repositories (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 3 章), in
// both languages. None holds the agent's input or a path.
var (
	tRepoRequired = i18n.New("repo を渡してください (このサーバーはリポジトリの外で起動しています。list_repos で選べます)",
		"Pass repo (this server runs outside a repository; see list_repos)")
	tRepoArg = i18n.New("repo は owner/name の形で渡してください", "Pass repo as owner/name")

	// tReposNote is the instructions' paragraph when [mcp] repos is not empty
	// (design-mcp.md 1 章).
	tReposNote = i18n.New("- repo (owner/name) を渡すと、利用者が許したほかのリポジトリを扱えます。許したものは list_repos で見ます。同じ変更には、いつも同じ repo を渡してください。list_repos で bare: true のリポジトリは、head (start_review) か change・thread で枝を渡してください。その枝を checkout している worktree で開きます。",
		"- Passing repo (owner/name) lets you work on another repository the user allowed. list_repos shows the ones allowed. Always pass the same repo for the same change. For a repository with bare: true in list_repos, pass the branch with head (start_review), change or thread. It is opened in the worktree that has that branch checked out.")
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

// The texts of --tool-prefix (openspec/changes/archive/2026-12-15-mcp-tool-prefix design.md 1 章). The value
// is put through termsafe before it is quoted.
var (
	tBadToolPrefix = i18n.New("--tool-prefix %q: 使えるのは a-z・0-9・_ だけで、16 文字までです",
		"--tool-prefix %q: use only a-z, 0-9 and _, at most 16 characters")
	// tToolPrefixCollides takes P (quoted), P, the name and P + the name.
	tToolPrefixCollides = i18n.New("--tool-prefix %[1]q: %[2]s + %[3]s が別の道具の名前 (%[4]s) になります。別の接頭辞にしてください",
		"--tool-prefix %[1]q: %[4]s would also be the name of %[2]s + %[3]s; choose another prefix")
	// tToolPrefixNotice is the line on standard error when the server starts with P.
	tToolPrefixNotice = i18n.New("yugao mcp: 道具名は %[1]s<道具> です (例: %[1]sstart_review)。許可 (allow・deny・ask) とフックの matcher を、この名前に書き直してください。",
		"yugao mcp: tool names are %[1]s<tool> (e.g. %[1]sstart_review). Rewrite the permission rules (allow, deny, ask) and the hooks' matchers for them.")
)

// The texts of the groups (openspec/changes/archive/2026-12-21-mcp-tool-groups design.md 2.4・2.7・3.1).
// The names quoted are put through termsafe first; a tool's or a group's name is one
// yugao knows.
var (
	// tToolsUnknown takes the name (quoted) and the groups' names.
	tToolsUnknown = i18n.New("--tools の %q を知りません。組: %s。all で全部、default で既定",
		`--tools: %q is not known. Groups: %s. all for every tool, default for the default`)
	// tToolsPrefixed takes the name without the prefix.
	tToolsPrefixed = i18n.New("--tools には接頭辞を付けない名前を書きます: %s",
		"--tools takes the name without --tool-prefix: %s")
	tToolsEmpty       = i18n.New("--tools に組の名前を書いてください", "--tools: write the name of a group")
	tConfigToolsEmpty = i18n.New("[mcp] tools が空です", "[mcp] tools is empty")
	tTooManyToolNames = i18n.New("--tools に書けるのは %d 個までです", "--tools takes at most %d names")
	// tToolsNotice is the line on standard error when the tools listed are not the
	// default's: the names (groups whole, then tools) and how many are listed.
	tToolsNotice = i18n.New("yugao mcp: tools: %s (%d)", "yugao mcp: tools: %s (%d)")
	// tToolNotListed is a call of a tool registered but not listed: the tool's public name
	// and its group (twice, then again in the example).
	tToolNotListed = i18n.New(`%[1]s はこのサーバーにありません (組 "%[2]s" を出していません)。何もしていません。必要なら、yugao mcp --tools (か config.toml の [mcp] tools) に "%[2]s" を足して (例: --tools default,%[2]s) サーバーを起動し直すよう、利用者に頼んでください。設定を自分で変えないでください。`,
		`%[1]s is not on this server: its group "%[2]s" is not enabled. Nothing was done. If the user needs it, ask the user to add "%[2]s" to yugao mcp --tools (or [mcp] tools in config.toml; for example --tools default,%[2]s) and restart the server; do not change the settings yourself.`)
)
