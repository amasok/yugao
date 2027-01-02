package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the review screen's tabs (tabs.go), of the overview's columns (overview.go),
// of the diff's file tree and lines of comments (diff_tree.go), and of m (markdown.go).
var (
	tTabOverview = i18n.New("概要", "Overview")
	tTabComments = i18n.New("コメント", "Comments")
	tTabDiff     = i18n.New("差分", "Diff")
	tTabSpec     = i18n.New("openspec", "openspec")
	tTabAgent    = i18n.New("agent", "agent")
	// The short headings, for a width under 100.
	tTabOverviewShort = i18n.New("概要", "Ovw")
	tTabCommentsShort = i18n.New("コメ", "Com")
	tTabDiffShort     = i18n.New("差分", "Diff")
	tTabSpecShort     = i18n.New("spec", "spec")
	tTabAgentShort    = i18n.New("agent", "agent")

	tTabsHint     = i18n.New("1-5・gt/gT ・ esc 一覧へ", "1-5, gt/gT, esc to the list")
	tTabsHintTiny = i18n.New("gt/gT", "gt/gT")
	tTabLater     = i18n.New("このタブはまだありません", "this tab is not there yet")
	tTabsHelp     = i18n.New(" タブ       1 概要  2 コメント  3 差分  4 openspec  5 agent  gt/gT 次・前のタブ (灰色のタブはまだ開けません)  esc 一覧へ",
		" tabs       1 overview  2 comments  3 diff  4 openspec  5 agent  gt/gT next/previous tab (a grey tab cannot be opened yet)  esc to the list")
	tTabsHelpCopy = i18n.New("            y この変更の PR を写す (acme/api#52)  Y その URL を写す",
		"            y copy the change's PR (acme/api#52)  Y copy its URL")
	// tTabsHelpStack: J and K of a layer of a stack (stacked-prs design-tui.md 1 章).
	tTabsHelpStack = i18n.New("            J/K 重なりの下・上の段へ (同じタブのまま。H で戻る)",
		"            J/K layer below/above in the stack (same tab; H goes back)")

	tOvDescription = i18n.New("PR の説明", "The PR's description")
	tOvDescOf      = i18n.New("PR の説明 (%s が書いた)", "The PR's description (written by %s)")
	tOvChangeBody  = i18n.New("変更の説明", "The change's description")
	tOvNotRead     = i18n.New("   まだ読んでいません (ctrl+r で取り込む)", "   not read yet (ctrl+r syncs it)")
	tOvNoBody      = i18n.New("   (説明はありません)", "   (no description)")
	tOvRawHint     = i18n.New(" ・ 原文 (m で整えた表示)", " - raw (m to draw it)")
	tOvDrawnHint   = i18n.New(" ・ 整えた表示 (m で原文)", " - drawn (m for the raw text)")
	tOvFilesTab    = i18n.New("ファイル (%d) → 3", "Files (%d) → 3")

	tTreeTitle  = i18n.New("ファイル (%d)", "Files (%d)")
	tTreeWide   = i18n.New("幅 100 以上では、ファイルの木をいつも出します", "the file tree is always shown from a width of 100")
	tTreeShown  = i18n.New("ファイルの木を出します (t で隠す)", "the file tree is shown (t hides it)")
	tTreeNarrow = i18n.New("幅が足りないので、ファイルの木は広げると出ます (f でファイル一覧)", "too narrow: the file tree is shown once widened (f lists the files)")
	tTreeHidden = i18n.New("ファイルの木を隠しました (t で出す)", "the file tree is hidden (t shows it)")
	tUnsent     = i18n.New("未送信", "not sent")

	// The keys on the file tree (#205).
	tTreeFocused  = i18n.New("▸ ファイル (%d)", "▸ Files (%d)")
	tTreeNotShown = i18n.New("ファイルの木が出ていません (t で出す・f でファイル一覧)", "the file tree is not shown (t shows it, f lists the files)")
	tKeyTreeBack  = i18n.New("l/esc 差分へ", "l/esc to the diff")

	tRoleAuthor = i18n.New("作成者", "author")
	tRoleYou    = i18n.New("あなた", "you")
	// tRoleYouChrome is the user in the Chrome extension (openspec/changes/archive/2026-12-24-chrome-ask
	// design.md 3.5).
	tRoleYouChrome = i18n.New("あなた (Chrome)", "you (Chrome)")
	tRoleReviewer  = i18n.New("レビュアー", "reviewer")
	tRoleBot       = i18n.New("bot", "bot")
	tRoleAgent     = i18n.New("agent", "agent")

	// The first line of a Markdown drawn without its HTML comments (mdLines).
	tMDHidden = i18n.NewN("隠れたコメント %d 件。m で原文", "%d hidden comment; m: raw text", "%d hidden comments; m: raw text")

	tRawOn  = i18n.New("原文で出します (m で整えた表示に戻る)", "the raw Markdown is shown (m draws it again)")
	tRawOff = i18n.New("Markdown を整えて出します (m で原文に戻る)", "the Markdown is drawn (m shows the raw text)")
)
