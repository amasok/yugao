package actor

import "github.com/amasok/yugao/internal/i18n"

// The errors of the table of who may do what, in both languages (Issue #46). The entry
// point writes them in its language (i18n.Message).
var (
	tNoSyncFromCLI = i18n.New("CLI からは GitHub を取り込めません (TUI か MCP の sync_reviews を使ってください)",
		"the CLI cannot read GitHub (use the TUI or the MCP tool sync_reviews)")
	tUserOnly     = i18n.New("この操作はユーザーだけができます", "only the user can do this")
	tAgentOnly    = i18n.New("この操作はエージェントだけができます", "only an agent can do this")
	tAutoOnly     = i18n.New("この操作は yugao が設定 [agent] auto_request で行うものだけです", "only yugao itself does this, by the setting [agent] auto_request")
	tTUIOnly      = i18n.New("この操作は TUI だけでできます (ブラウザでできるのは承認だけです)", "this can be done only in the TUI (the browser can only approve)")
	tUnknownActor = i18n.New("書き手が分かりません", "unknown writer")
)
