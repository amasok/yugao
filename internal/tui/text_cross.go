package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the cross-repository screens (cross.go, cross_keys.go, cross_repo.go,
// cross_render.go, cross_pick.go, cross_planned.go).
var (
	tCrossMigrating     = i18n.New("%s を移しています…", "migrating %s…")
	tCrossOpening       = i18n.New("%s を開いています…", "opening %s…")
	tCrossNoPlanned     = i18n.New("PR 予定からは始められません", "it cannot be started from a planned PR")
	tCrossNoEnter       = i18n.New("リポジトリの画面に入れません", "the repository's screen cannot be entered")
	tCrossAskUnregister = i18n.New("%s の登録を外しますか (データは消えません) y/n", "unregister %s? (its data stays) y/n")
	tCrossUnregistered  = i18n.New("%s の登録を外しました", "%s unregistered")
	tCrossNoGitHub      = i18n.New("%s の GitHub のリポジトリが分かりません", "the GitHub repository of %s is not known")
	tCrossReading       = i18n.New("%s を読んでいます", "reading %s")
	tCrossLeaveSending  = i18n.New("送っています。終わってから戻れます", "sending; you can go back once it is done")
	tCrossLeaveWait     = i18n.New("取り込み・書き込みが終わるのを待っています", "waiting for pulling in and writing to finish")
	tCrossNoReviews     = i18n.New("%s にはまだ yugao のレビューがありません (エージェントが yugao review start で始めます)",
		"%s has no yugao review yet (an agent starts one with yugao review start)")
	tCrossNewer = i18n.New("%s は新しい yugao のデータです。新しい yugao で開いてください", "%s has data from a newer yugao; open it with a newer yugao")
	tCrossUpper = i18n.New(" 上のフォルダ (%s) もリポジトリですが、直下にリポジトリがあるので横断の画面を開きました",
		" the folder above (%s) is a repository too, but there are repositories directly under it, so the cross-repository screen opened")
	tCrossRegErr      = i18n.New(" 登録を読めません: %s", " cannot read the registration: %s")
	tCrossSyncing     = i18n.New("取り込み中 (%d/%d)", "pulling in (%d/%d)")
	tCrossHdrAwaiting = i18n.New("返事がまだ %s", "awaiting your reply %s")
	tCrossHdrHeld     = i18n.New("保留 %d", "held %d")
	tCrossHdrFailed   = i18n.New("失敗 %d", "failed %d")
	tCrossHdrAsked    = i18n.New("あなたに依頼 %d", "asked of you %d")
	tCrossHdrPlanned  = i18n.New("PR 予定 %s", "planned PRs %s")
	tCrossKeysEmpty   = i18n.New("a 登録", "a register")

	// The screen to register repositories directly under the folder (cross_pick.go).
	tPickFilterKeys = i18n.New("文字 絞り込む  space 選ぶ  ↑/↓ 動く  enter 絞り込みを決める  esc 絞り込みを消す",
		"type to filter  space choose  ↑/↓ move  enter set the filter  esc clear the filter")
	tPickKeys        = i18n.New("space 選ぶ  enter 登録する  / 絞り込み  ctrl+f/ctrl+b 1 画面  esc やめる", "space choose  enter register  / filter  ctrl+f/ctrl+b a screen  esc cancel")
	tPickTitle       = i18n.New("リポジトリを登録する (%s の直下)", "Register repositories (under %s)")
	tPickSearching   = i18n.New(" 探しています…", " searching…")
	tPickReadErr     = i18n.New(" 直下を読めません: %s", " cannot read the folder: %s")
	tPickNone        = i18n.New(" 登録できるリポジトリが直下にありません", " no repository to register directly under it")
	tPickExcluded    = i18n.New("   対象外 %d 件 (シンボリックリンク・持ち主が違う・.git がファイル など)", "   %d left out (a symbolic link, another owner, .git a file and so on)")
	tPickTruncated   = i18n.New("   直下が多いので 2,000 件だけ見ました", "   only 2,000 were looked at, as there are many")
	tPickNotGitHub   = i18n.New("(GitHub のリポジトリではありません)", "(not a GitHub repository)")
	tPickHasData     = i18n.New("データあり", "has data")
	tPickRegistered  = i18n.New("登録済み", "registered")
	tPickChooseFirst = i18n.New("space で選んでから enter で登録します", "choose with space, then register with enter")
	tPickRegisteredN = i18n.NewN("%d 件を登録しました", "%d registered", "%d registered")

	// The migration of a store (cross_pick.go).
	tMigNotNeeded = i18n.New("%s は移さずに開けるようになりました", "%s opens now with no migration")
	tMigVersions  = i18n.New("  今の版 %d → この yugao の版 %d", "  version now %d → this yugao's version %d")
	tMigOldCannot = i18n.New("  移すと、古い yugao では %s を開けなくなります。", "  once migrated, an older yugao cannot open %s.")
	tMigSandbox1  = i18n.New("  sandbox の中のエージェントが古い yugao (MCP) を使っているなら、", "  if an agent in a sandbox uses an older yugao (MCP),")
	tMigSandbox2  = i18n.New("  先にそちらを新しくしてください。", "  update that one first.")
	tMigBackup    = i18n.New("  移す前の写しを %s に残します (yugao は消しません)。", "  a copy from before is left in %s (yugao does not delete it).")
	tMigTitle     = i18n.New("%s の store を新しい版に移してから開きます", "Migrate the store of %s to the new version and open it")
	tMigKeys      = i18n.New("y 移して開く   n・esc やめる", "y migrate and open   n/esc cancel")

	// The stores migrated on opening (cross_automig.go, store-auto-migrate design.md 4 章).
	tAutoMigrating     = i18n.New("store を新しい版に移しています (%d/%d)  %s …", "migrating the stores to the new version (%d/%d)  %s …")
	tAutoMigratingStop = i18n.New("store を新しい版に移しています (%d/%d)  %s … これが終わったら終了します", "migrating the stores to the new version (%d/%d)  %s … quitting once this one is done")
	tAutoMoved         = i18n.NewN("%d 個の store を移しました (写しは各リポジトリの .git/yugao/backups/)",
		"%d store was migrated (the copy is in the repository's .git/yugao/backups/)", "%d stores were migrated (the copies are in each repository's .git/yugao/backups/)")
	tAutoMovedSome = i18n.New("%d 個の store を移しました。%d 個は移せませんでした (R で見られます)", "stores migrated: %d; not migrated: %d (R shows why)")
	tAutoMovedNone = i18n.NewN("%d 個の store は自動で移せませんでした (R で見られます)", "%d store could not be migrated by itself (R shows why)", "%d stores could not be migrated by themselves (R shows why)")
	tAutoSkipped   = i18n.NewN("版の古い store が %d 個あります。この起動では自動で移しません (次に yugao tui を開いたときに移します)",
		"%d store is of an older yugao: not migrated in this run (it is the next time yugao tui opens)", "%d stores are of an older yugao: not migrated in this run (they are the next time yugao tui opens)")
	tAutoWhyFailed = i18n.New("自動で移せませんでした: %s", "not migrated by itself: %s")
	tAutoWhyBare   = i18n.New("bare は自動で移しません。enter で worktree を選んで移します", "a bare repository is not migrated by itself: choose a worktree with enter to migrate it")
	tAutoWhyCopy   = i18n.New("前に作った写し (版 %d) があるので、自動では移しません。enter で確かめて移します (戻すときは、いちばん新しい写しを使います)",
		"a copy made before (version %d) is there, so it is not migrated by itself: enter asks and migrates it (to go back, use the newest copy)")
	tAutoRowShort = i18n.New("版が違います。%s", "another version. %s")

	// Planned PRs (cross_planned.go).
	tPlanOlder       = i18n.New("%s は古い yugao のデータです。先に enter で移してください", "%s has data from an older yugao; migrate it with enter first")
	tPlanAsk         = i18n.New(" %s の %s のレビューを始めますか", " start the review of %[2]s in %[1]s?")
	tPlanBaseDefault = i18n.New("リポジトリの既定のブランチ", "the repository's default branch")
	tPlanBaseNote    = i18n.New(" (始めるときに git で決めます)", " (git decides it on starting)")
	tPlanTitleLabel  = i18n.New("   題    ", "   title ")
	tPlanTitleNote   = i18n.New(" (PR を出す確かめの画面で直せます)", " (edited on the screen to open the PR)")
	tPlanCreate      = i18n.New(" %s に yugao のデータを作ります (.git/yugao)", " yugao's data is made in %s (.git/yugao)")
	tPlanNoTouch     = i18n.New(" worktree の中のファイルには触りません。GitHub には問い合わせません。", " the files in the worktree are not touched; GitHub is not asked.")
	tPlanKeys        = i18n.New("y で始めて %s の画面に入る ・ n やめる", "y start and go into %s · n cancel")
	tPlaceAskOff     = i18n.New("PR 予定を出さないようにしますか (worktree には触りません) y/n ・ e で場所を変える",
		"stop showing planned PRs? (worktrees are not touched) y/n · e changes the place")
	tPlaceOff          = i18n.New("PR 予定を出さないようにしました", "planned PRs are not shown now")
	tPlaceEmpty        = i18n.New("場所を入れてください (P で出さないようにできます)", "type a place (P stops showing them)")
	tPlaceSet          = i18n.New("PR 予定の場所を %s にしました", "the place of planned PRs is %s now")
	tPlannedPlaceTitle = i18n.New(" PR 予定の場所: worktree を置くフォルダ (登録したリポジトリの中の相対パス)",
		" the place of planned PRs: the folder of the worktrees (a path relative to the registered repository)")
	tPlaceAll         = i18n.New(" このフォルダ (%s) の登録したリポジトリすべてに使います。", " used for every registered repository of this folder (%s).")
	tPlaceSaved       = i18n.New(" 設定 (%s) に保存し、リポジトリと worktree には何も書きません。", " saved in the settings (%s); nothing is written to the repositories and worktrees.")
	tPlannedPlaceKeys = i18n.New("enter 保存  esc やめる", "enter save  esc cancel")
	tPlanStarting     = i18n.New("%s のレビューを始めています…", "starting the review of %s…")
	tPlanExists       = i18n.New("%s は既に始めています", "%s is started already")
	tPlanStarted      = i18n.New("%s のレビューを始めました", "the review of %s started")
)
