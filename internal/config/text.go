package config

import "github.com/amasok/yugao/internal/i18n"

// The Japanese texts of the settings in both languages (Issue #46). The checks of the
// settings written in English stay as they are (design.md chapter 5). Why a setting is
// not taken (settings.Config's AutoRequestRefused, EditorRefused, WebApprovalRefused) is
// written in i18n.Default() when the file is read.
var (
	tNoHome = i18n.New("ホームフォルダが分かりません。HOME (と XDG_CONFIG_HOME・XDG_DATA_HOME・XDG_CACHE_HOME・XDG_STATE_HOME) は絶対パスにしてください。相対パスは使いません",
		"the home folder is not known: set HOME (and XDG_CONFIG_HOME, XDG_DATA_HOME, XDG_CACHE_HOME, XDG_STATE_HOME) to absolute paths; relative ones are not used")

	// The keys [agent] had for running an agent (#353, goneAgentKeys): no value in it. It is
	// one of the notes the TUI says when it opens, joined by "。" and "; ".
	tAgentKeysUnused = i18n.New("[agent] の command・exchange_dir・timeout はもう使いません (config.toml から消せます)",
		"[agent] command, exchange_dir and timeout are no longer used (you can remove them from config.toml)")

	tAutoRequestRefused = i18n.New("設定ファイルをほかの人が書けるので [agent] auto_request を使いません", "others can write the settings file, so [agent] auto_request is not used")
	tEditorRefused      = i18n.New("設定ファイルをほかの人が書けるので [ui] editor を使いません ($VISUAL・$EDITOR を使います)", "others can write the settings file, so [ui] editor is not used ($VISUAL or $EDITOR is used)")
	// [mcp] repos (openspec/changes/archive/2026-12-15-mcp-repos design.md 1 章, 8 章): no path in them.
	tMCPReposTooMany = i18n.New("[mcp] repos が 100 件を超えています", "[mcp] repos lists more than 100")
	// [mcp] repos and [review] approve_proposal (openspec/changes/archive/2026-12-23-approve-proposal design.md 1
	// 章): why, after the words that name the setting. No path in them.
	tConfigWritable = i18n.New("config.toml をほかの人が書けます", "others can write config.toml")
	tConfigChain    = i18n.New("config.toml までのリンクをたどれません", "the links to config.toml cannot be followed")
	tConfigInvalid  = i18n.New("config.toml に誤りがあります", "config.toml has a mistake")

	tWebApprovalRefused = i18n.New("設定ファイルをほかの人が書けるので [web_approval] enabled を使いません", "others can write the settings file, so [web_approval] enabled is not taken")
)
