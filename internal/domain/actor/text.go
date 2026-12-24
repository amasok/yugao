package actor

import "github.com/amasok/yugao/internal/i18n"

// The errors of the table of who may do what, in both languages (Issue #46). The entry
// point writes them in its language (i18n.Message).
var (
	tNoSyncFromCLI = i18n.New("CLI からは GitHub を取り込めません (TUI か MCP の sync_reviews を使ってください)",
		"the CLI cannot read GitHub (use the TUI or the MCP tool sync_reviews)")
	tUserOnly  = i18n.New("この操作はユーザーだけができます", "only the user can do this")
	tAgentOnly = i18n.New("この操作はエージェントだけができます", "only an agent can do this")
	tAutoOnly  = i18n.New("この操作は yugao が設定 [agent] auto_request で行うものだけです", "only yugao itself does this, by the setting [agent] auto_request")
	tTUIOnly   = i18n.New("この操作は TUI だけでできます (ブラウザでできるのは承認だけです)", "this can be done only in the TUI (the browser can only approve)")
	// The browser's approval goes through its passkey's check (ADR 0112).
	tWebApproveNeedsProof = i18n.New("ブラウザの承認は本人確認を通してだけできます", "the browser approves only through the passkey check")
	// The Chrome extension only asks the agent (openspec/changes/archive/2026-12-24-chrome-ask design.md 3.4).
	tNotFromChrome = i18n.New("この操作は Chrome の拡張からはできません (TUI でしてください)", "this cannot be done from the Chrome extension (do it in the TUI)")
	tUnknownActor  = i18n.New("書き手が分かりません", "unknown writer")
)
