package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts the cross-repo view's sections add (openspec/changes/cross-organize/design.md
// 7 章). They are kept apart from the view's older texts, which i18n's step 10 moves.

// The sections' headings, chosen by the section's id (design.md 1.1).
var (
	tSecChanges = i18n.New("自分の変更", "My changes")
	tSecRepos   = i18n.New("リポジトリの状態", "Repositories")
	tSecPlanned = i18n.New("PR 予定", "Planned PRs")
	tSecOthers  = i18n.New("ほかの人の PR", "Others' PRs")
	tSecDirect  = i18n.New("あなたに依頼", "Asked of you")
	tSecTeam    = i18n.New("チームに依頼", "Asked of your team")
	tSecNone    = i18n.New("指定なし・見るだけ", "No one asked")
)

// sectionTitles are the headings by section id.
var sectionTitles = map[string]i18n.Text{
	secChanges: tSecChanges,
	secRepos:   tSecRepos,
	secPlanned: tSecPlanned,
	secOthers:  tSecOthers,
	secDirect:  tSecDirect,
	secTeam:    tSecTeam,
	secNone:    tSecNone,
}

var (
	// tCrossKeys is the view's keys (design.md 3 章; r and u come with the filters).
	tCrossKeys = i18n.New(
		"enter 入る/畳む  z・Z 畳む  / 絞り込み  g GitHub  ? ヘルプ  q 終わる",
		"enter open/fold  z/Z fold  / filter  g GitHub  ? help  q quit")
	// tCrossHelpFold is the help's line of the sections.
	tCrossHelpFold = i18n.New(
		"             見出しで enter・z その段を畳む・開く  行で z 入っている段を畳む  Z 全部を畳む・全部を開く",
		"             on a heading enter/z fold or open its section  on a row z fold its section  Z fold all/open all")
	// tXOnHeading is x on a heading.
	tXOnHeading = i18n.New("リポジトリの行で押してください", "Press it on a repository's row")
)
