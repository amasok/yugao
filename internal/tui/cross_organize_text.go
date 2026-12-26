package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts the cross-repo view's sections add (openspec/changes/archive/2026-12-10-cross-organize/design.md
// 7 章). They are kept apart from the view's older texts, which i18n's step 10 moves.

// The filter's line at the top of R's screen 1 (design.md 2.1).
var (
	tFilterLine = i18n.New("絞り込み: %s    esc で戻す", "Filter: %s    esc to undo")
	tFilterText = i18n.New("文字 \"%s\"", "text \"%s\"")
)

// The viewer's own pull requests not in yugao yet (design.md 4 章, design-read.md 8 章).
var (
	tHdrMine = i18n.New("自分の PR %d", "my PRs %d")

	// The confirmation (design-read.md 8 章 の 1).
	tMineAskTitle  = i18n.New(" %s の PR #%d「%s」のレビューを始めますか", " %s: start the review of PR #%d \"%s\"?")
	tMineAskHead   = i18n.New("   head  %s", "   head  %s")
	tMineAskBase   = i18n.New("   base  %s", "   base  %s")
	tMineAskTitle2 = i18n.New("   題    %s (PR の題)", "   title %s (the PR's title)")
	tMineAskCreate = i18n.New(" %s に yugao のデータを作ります (.git/yugao)", " yugao's data is made in %s (.git/yugao)")
	tMineAskRead   = i18n.New(" GitHub で PR を読み直してから始め、取り込みます。GitHub には書きません。", " The PR is read again on GitHub before starting and syncing. Nothing is written to GitHub.")
	tMineAskKeys   = i18n.New("y で始めて %s の画面に入る ・ n やめる", "y start and go into %s  n cancel")

	tMineNoGitHub = i18n.New("%s の GitHub のリポジトリが分かりません", "%s: the GitHub repository is not known")
	tMineOlder    = i18n.New("%s は古い yugao のデータです。先に enter で移してください", "%s has data of an older yugao; migrate it with enter first")
	tMineReading  = i18n.New("%s を読んでいます", "reading %s")
	tMineCancel   = i18n.New("やめました", "cancelled")
	tMineNoStart  = i18n.New("自分の PR からは始められません", "cannot start from your PR here")

	// The screen gone into, after the way in (design-read.md 8 章 の 3).
	tMineChecking   = i18n.New("PR #%d を確かめています…", "checking PR #%d…")
	tMineExists     = i18n.New("PR #%d の head のレビューは既に始めています", "the review of PR #%d's head is already started")
	tMineLinkedOpen = i18n.New("PR #%d はもう yugao の変更とつながっています", "PR #%d is already connected to a yugao change")
)
