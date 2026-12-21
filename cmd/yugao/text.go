package main

import "github.com/amasok/yugao/internal/i18n"

// The texts the entry points (tui, mcp, web, web open) print and their errors (Issue #46
// 段 12, #182). main is not imported by archtest, so this package checks its own pairs
// (text_test.go).
var (
	// tMCPToolsNoConfig is the line when yugao mcp starts with the default groups because
	// config.toml could not be read (openspec/changes/mcp-tool-groups design.md 2.5): the
	// reason.
	tMCPToolsNoConfig = i18n.New("yugao mcp: config.toml を読めないので、既定の組で起動します: %s",
		"yugao mcp: config.toml could not be read; starting with the default groups: %s")
	tTUINoTerminal = i18n.New("TUI は端末で開いてください。エージェントからは yugao review・yugao thread・yugao diff (または yugao mcp) を使います",
		"open the TUI in a terminal; agents use yugao review, yugao thread and yugao diff (or yugao mcp)")
	tEditorNotFound = i18n.New("エディター (%s) が見つかりません", "the editor (%s) is not found")
	tWebNotRunning  = i18n.New("yugao web が動いていません。利用者に yugao web を起動してもらってください",
		"yugao web is not running; ask the user to start yugao web")
	tWebDisabled = i18n.New("ブラウザの承認は無効です。config.toml に [web_approval] enabled = true を書いてください",
		"approval in the browser is off; write [web_approval] enabled = true in config.toml")
	tWebDisabledWhy = i18n.New("ブラウザの承認は無効です。config.toml に [web_approval] enabled = true を書いてください (%s)",
		"approval in the browser is off; write [web_approval] enabled = true in config.toml (%s)")
	tWebPrintURL = i18n.New("yugao web: この URL をブラウザで開いてください (15 分なにもしなければ止まります。ctrl+c で止める)",
		"yugao web: open this URL in a browser (it stops after 15 minutes of nothing; ctrl+c stops it)")
	tWebOpened = i18n.New("yugao web: ブラウザで開きました (15 分なにもしなければ止まります。ctrl+c で止める)",
		"yugao web: opened in the browser (it stops after 15 minutes of nothing; ctrl+c stops it)")
	tWebStopped   = i18n.New("yugao web: 止まりました", "yugao web: stopped")
	tWebNoBrowser = i18n.New("yugao web: ブラウザを開けません (%s)。yugao web --print-url で URL を出して開いてください",
		"yugao web: cannot open the browser (%s); print the URL with yugao web --print-url and open it")
	tWebNoSocket       = i18n.New("yugao web: %s (yugao web open は使えません)", "yugao web: %s (yugao web open cannot be used)")
	tCrossPrintURL     = i18n.New("yugao web: この URL をブラウザで開いてください。登録した %d のリポジトリのうち、承認待ちは %d つです", "yugao web: open this URL in a browser. Of the %d registered repositories, %d have approvals waiting")
	tCrossOpened       = i18n.New("yugao web: ブラウザで開きました。登録した %d のリポジトリのうち、承認待ちは %d つです", "yugao web: opened in the browser. Of the %d registered repositories, %d have approvals waiting")
	tCrossStops        = i18n.New("           (15 分なにもしなければ止まります。ctrl+c で止める)", "           (it stops after 15 minutes of nothing; ctrl+c stops it)")
	tWebOpenStarted    = i18n.New("yugao web: 動いている yugao web で開きました", "yugao web: opened in the running yugao web")
	tWebUnsupported    = i18n.New("Windows では使えません。yugao web --print-url を使ってください", "not available on Windows; use yugao web --print-url")
	tWebCannotStart    = i18n.New("yugao web を起動できません (web.log を見てください)", "cannot start yugao web (see web.log)")
	tWebCannotStartWhy = i18n.New("yugao web を起動できません (web.log を見てください): %s", "cannot start yugao web (see web.log): %s")
	tWebNoSocketWait   = i18n.New("yugao web が動いていますが、頼む口 (ソケット) で待っていません。止めてから、もう一度試してください",
		"yugao web runs but does not listen on its socket; stop it and try again")
	tWebCanceled      = i18n.New("中止しました", "canceled")
	tWebServeEarly    = i18n.New("yugao web が起動の前に止まりました", "yugao web stopped before it started")
	tWebLogNotOwn     = i18n.New("web.log が自分の通常のファイルではありません", "web.log is not a file of the user's own")
	tWebLogNotPrivate = i18n.New("web.log が自分だけの通常のファイルではありません", "web.log is not a private file of the user's own")
	tMCPNoRepo        = i18n.New("yugao mcp: リポジトリの中ではありません", "yugao mcp: not in a repository")
	tWebServeStart    = i18n.New("yugao web: 起動しました (yugao web open から。15 分なにもしなければ止まります)", "yugao web: started (from yugao web open; it stops after 15 minutes of nothing)")
)
