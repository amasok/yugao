package config

import "github.com/amasok/yugao/internal/i18n"

// The Japanese texts of the settings in both languages (Issue #46). The checks of the
// settings written in English stay as they are (design.md chapter 5). Why a setting is
// not taken (settings.Config's AgentRefused, EditorRefused, WebApprovalRefused) is
// written in i18n.Default() when the file is read.
var (
	tNoHome = i18n.New("ホームフォルダが分かりません。HOME (と XDG_CONFIG_HOME・XDG_DATA_HOME・XDG_CACHE_HOME・XDG_STATE_HOME) は絶対パスにしてください。相対パスは使いません",
		"the home folder is not known: set HOME (and XDG_CONFIG_HOME, XDG_DATA_HOME, XDG_CACHE_HOME, XDG_STATE_HOME) to absolute paths; relative ones are not used")
	tAgentBoth          = i18n.New("agent: command と exchange_dir は、どちらか 1 つにしてください", "agent: write only one of command and exchange_dir")
	tExchangeNUL        = i18n.New("agent.exchange_dir: NUL を含められません", "agent.exchange_dir: cannot have NUL")
	tExchangeNotAbs     = i18n.New("agent.exchange_dir: %q は絶対パスか ~/ で始まるパスにしてください", "agent.exchange_dir: %q must be an absolute path or a path starting with ~/")
	tTimeoutNotDuration = i18n.New("agent.timeout: %q は時間ではありません (例: \"5m\")", "agent.timeout: %q is not a duration (for example \"5m\")")
	tTimeoutRange       = i18n.New("agent.timeout: %q は %s〜%s にしてください", "agent.timeout: %q must be from %s to %s")
	tCommandEmpty       = i18n.New("agent.command: 空です (コマンドと引数を配列で書いてください)", "agent.command: empty (write the command and its arguments as an array)")
	tCommandNUL         = i18n.New("agent.command: 引数に NUL を含められません", "agent.command: an argument cannot have NUL")
	tCommandNoName      = i18n.New("agent.command: 先頭 (動かすコマンド) が空です", "agent.command: the first word (the command to run) is empty")
	tCommandPath        = i18n.New("agent.command: 先頭の %q は、名前だけ (PATH から探す) か絶対パスにしてください", "agent.command: the first word %q must be a bare name (looked up in PATH) or an absolute path")
	tSbxTTY             = i18n.New("agent.command: sbx exec に -t は使えません (答えに端末の制御が混ざるため)", "agent.command: sbx exec cannot take -t (terminal controls would get into the answer)")
	tSbxNoI             = i18n.New("agent.command: sbx exec には -i が要ります (標準入力を中に渡すため)", "agent.command: sbx exec needs -i (to hand the standard input inside)")

	tAgentRefused       = i18n.New("設定ファイルをほかの人が書けるので [agent] command を使いません", "others can write the settings file, so [agent] command is not used")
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
