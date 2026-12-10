package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts the cross-repo view's sections add (openspec/changes/cross-organize/design.md
// 7 章). They are kept apart from the view's older texts, which i18n's step 10 moves.

// The sections' headings, chosen by the section's id (design.md 1.1).
var (
	tSecChanges     = i18n.New("自分の変更", "My changes")
	tSecRepos       = i18n.New("リポジトリの状態", "Repositories")
	tSecPlanned     = i18n.New("PR 予定", "Planned PRs")
	tSecOthers      = i18n.New("ほかの人の PR", "Others' PRs")
	tSecDirect      = i18n.New("あなたに依頼", "Asked of you")
	tSecTeam        = i18n.New("チームに依頼", "Asked of your team")
	tSecTeamUnknown = i18n.New("どのチームか分かりません", "team unknown")
	tSecNone        = i18n.New("指定なし・見るだけ", "No one asked")
)

// sectionTitles are the headings by section id.
var sectionTitles = map[string]i18n.Text{
	secChanges:     tSecChanges,
	secRepos:       tSecRepos,
	secPlanned:     tSecPlanned,
	secOthers:      tSecOthers,
	secDirect:      tSecDirect,
	secTeam:        tSecTeam,
	secTeamUnknown: tSecTeamUnknown,
	secNone:        tSecNone,
}

var (
	// tCrossKeys is the view's keys (design.md 3 章).
	tCrossKeys = i18n.New(
		"enter 入る/畳む  z・Z 畳む  r リポジトリ  u 作者  / 絞り込み  g GitHub  ? ヘルプ  q 終わる",
		"enter open/fold  z/Z fold  r repository  u author  / filter  g GitHub  ? help  q quit")
	// tCrossHelpFilter is the help's line of the filters (design.md 2 章).
	tCrossHelpFilter = i18n.New(
		"             r 行のリポジトリで絞る・戻す  u 行の作者で絞る・戻す (自分の行は「自分」)  /@login 作者の login の始まり  esc 絞り込みを全部外す",
		"             r filter by the row's repository/undo  u filter by the row's author/undo (your rows: you)  /@login the start of the author's login  esc clear all filters")

	// The filters' line at the top (design.md 2.1).
	tFilterLine     = i18n.New("絞り込み: %s    r・u・esc で戻す", "Filter: %s    r/u/esc to undo")
	tFilterSep      = i18n.New(" ・ ", ", ")
	tFilterRepo     = i18n.New("リポジトリ %s", "repository %s")
	tFilterRepoGH   = i18n.New("リポジトリ %s (%s)", "repository %s (%s)")
	tFilterAuthor   = i18n.New("作者 @%s", "author @%s")
	tFilterAuthorMe = i18n.New("作者 自分", "author you")
	tFilterText     = i18n.New("文字 \"%s\"", "text \"%s\"")
	tFilterNone     = i18n.New(" 絞り込みに合う行はありません (esc で戻す)", " No row matches the filter (esc to clear)")

	// What r and u say when they cannot filter (design.md 2.1, 2.3).
	tFilterOnRow    = i18n.New("行の上で押してください", "Press it on a row")
	tAuthorUnknown  = i18n.New("作者の分からない PR です", "The PR's author is not known")
	tAuthorNone     = i18n.New("この行には作者がありません", "This row has no author")
	tRepoFilterGone = i18n.New("%s の登録がなくなったので、絞り込みを戻しました", "%s is no longer registered: its filter was cleared")
	// tCrossHelpFold is the help's line of the sections.
	tCrossHelpFold = i18n.New(
		"             見出しで enter・z その段を畳む・開く  行で z 入っている段を畳む  Z 全部を畳む・全部を開く",
		"             on a heading enter/z fold or open its section  on a row z fold its section  Z fold all/open all")
	// tXOnHeading is x on a heading.
	tXOnHeading = i18n.New("リポジトリの行で押してください", "Press it on a repository's row")

	// Notes on the team section's heading (design.md 5 章).
	tTeamCannotConfirm  = i18n.New("確かめられません", "cannot confirm")
	tTeamAllShown       = i18n.New("入っているチームを確かめられないので、依頼されたチームをすべて出しています", "cannot confirm your teams, so showing all requested teams")
	tTeamAllShownOwners = i18n.New("入っているチームを確かめられないので、依頼されたチームをすべて出しています (owner: %s)", "cannot confirm your teams, so showing all requested teams (owner: %s)")
)
