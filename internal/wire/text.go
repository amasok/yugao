package wire

import "github.com/amasok/yugao/internal/i18n"

// The texts of wiring in both languages (Issue #46). The reasons put in a read model's
// field (CrossRepo.Reason, StoreStateError.Reason) and the words of EnterError and
// PlannedError are written in i18n.Default(); errors are pairs, written by whoever shows
// them.
var (
	// wire.go, registered.go
	tOtherCommonDir = i18n.New("git が見つけた .git が、横断の画面で読んだものと違います", "the .git git found differs from the one read in the cross-repo view")
	tForeignGitDir  = i18n.New("この作業ツリーの .git が、git の見つけたリポジトリのものと確かめられないため、レビューの記録 (store) を開きません。.git がシンボリックリンク・ほかのリポジトリを指す gitfile・git の記録が指し返さない worktree のときは開けません。リポジトリの作業ツリーか、git worktree add で作った worktree か、submodule で動かしてください",
		"the .git of this work tree cannot be confirmed to be the repository's git found, so the review records (store) are not opened. It cannot be opened when .git is a symbolic link, a gitfile pointing at another repository, or a worktree git's records do not point back to. Run it in the repository's work tree, a worktree made with git worktree add, or a submodule")

	// wire.go: a bare repository whose remote has no fetch refspec (openspec/changes/
	// ghq-anywhere design-bare.md 4.4).
	tLocalBase = i18n.New("この bare には remote-tracking の ref がありません。base は手元のブランチで読みます (base を出した worktree で git pull --ff-only、出していなければ git fetch %[1]s <base>:<base> で進めます)",
		"this bare repository has no remote-tracking refs; the base is read from the local branch (move it with git pull --ff-only in the worktree that has it checked out, or else git fetch %[1]s <base>:<base>)")
	tLocalBaseMark = i18n.New("手元のブランチ", "local branch")

	// web.go, approval.go
	tWebCross        = i18n.New("リポジトリの外です (横断の yugao web で開きます)", "outside a repository (the cross-repo yugao web opens it)")
	tWebRunning      = i18n.New("ほかの yugao web (リポジトリの外で起動したものを含む) が、このリポジトリを開いています。その yugao web の画面で承認してください (yugao web open で開けます)", "another yugao web (one started outside a repository included) has this repository open; approve in that yugao web's page (yugao web open opens it)")
	tNoKeyYet        = i18n.New("%w。TUI で一度承認すると作られます", "%w; it is made when you approve once in the TUI")
	tKeyUnusable     = i18n.New("承認の鍵を使えません: %w", "cannot use the approval key: %w")
	tApprovalOutside = i18n.New("リポジトリの中で動かしてください", "run it inside a repository")
	tStoreTooBig     = i18n.New("store の値が大きすぎます", "a value in the store is too large")
	tOlderOpenYugao  = i18n.New("版が違います (古い yugao のデータ)。yugao で開くと移せます", "another version (data of an older yugao); opening it in yugao migrates it")
	tNewer           = i18n.New("版が違います (新しい yugao のデータ)", "another version (data of a newer yugao)")

	// web.go (the cross-repo view's key screen)
	tCrossKeysPlace = i18n.New("承認の鍵のフォルダがリポジトリの外にあると確かめられないので使いません。XDG_CONFIG_HOME をリポジトリの外にしてください", "the approval key's folder is not known to be outside the repositories, so it is not used; set XDG_CONFIG_HOME outside them")
	tCrossKeysWhy   = i18n.New("%w (%s)", "%w (%s)")

	// web_cross.go (openspec/changes/archive/2026-12-15-web-anywhere design.md 2・3 章)
	tCrossWebRunning = i18n.New("ほかの yugao web (リポジトリの外で起動したもの) が動いています。その画面を使ってください", "another yugao web (one started outside a repository) is running; use its page")
	tNoRunDir        = i18n.New("yugao web のロックを置くフォルダがありません (XDG_STATE_HOME か XDG_RUNTIME_DIR を確かめてください)", "there is no folder for yugao web's lock (check XDG_STATE_HOME or XDG_RUNTIME_DIR)")
	tRunDirUnsafe    = i18n.New("yugao web のロックを置くフォルダを使えません (シンボリックリンク・ほかの利用者のもの・0700 でない): %s", "cannot use the folder for yugao web's lock (a symbolic link, another user's, or not 0700): %s")
	tKeyInRegistered = i18n.New("承認の鍵か yugao web のフォルダが、登録したリポジトリの中にあります。リポジトリの外 (XDG_CONFIG_HOME・XDG_STATE_HOME) に置いてください", "the approval key or yugao web's folder is inside a registered repository; keep them outside (XDG_CONFIG_HOME, XDG_STATE_HOME)")
	tWebNotListed    = i18n.New("登録にないか、承認待ちを読めないリポジトリです", "a repository not registered, or whose approvals cannot be read")
	tWebOlder        = i18n.New("store の版が古いです。TUI で開いて移してください", "the store is of an older version; open it in the TUI to migrate it")
	tWebNewer        = i18n.New("この yugao より新しい store です。yugao web を止めて、新しい yugao で起動し直してください", "the store is newer than this yugao; stop yugao web and start it again with the newer yugao")
	tWebNoMeta       = i18n.New("GitHub の名前がまだありません。TUI で開いてください", "it has no GitHub name yet; open it in the TUI")
	tWebBare         = i18n.New("bare の形は、まだ web で開けません。TUI で開いてください", "the bare forms cannot be opened in the web yet; open it in the TUI")
	tWebHeld         = i18n.New("ほかの yugao web が開いています", "another yugao web has it open")
	tWebLimit        = i18n.New("同時に開けるのは %d リポジトリまでです", "at most %d repositories can be open at once")
	tWebKeyInside    = i18n.New("承認の鍵か yugao web のフォルダが、このリポジトリの中にあります", "the approval key or yugao web's folder is inside this repository")
	tWebCannotOpen   = i18n.New("開けません", "cannot be opened")

	// cross.go
	tMissing       = i18n.New("見つかりません", "not found")
	tMissingLocal  = i18n.New("手元にありません", "not found locally")
	tDuplicateRepo = i18n.New("同じリポジトリが 2 つ登録されています (repos.toml を確認してください)", "the same repository is registered twice (check repos.toml)")
	tUnreadable    = i18n.New("読めません: %s", "cannot read: %s")
	tNoData        = i18n.New("データなし", "no data")
	tOlderEnter    = i18n.New("版が違います (古い yugao のデータ)。enter で移して開けます", "another version (data of an older yugao); enter migrates and opens it")
	tNewerOpenNew  = i18n.New("版が違います (新しい yugao のデータ)。新しい yugao で開いてください", "another version (data of a newer yugao); open it with a newer yugao")

	// enter.go (EnterError)
	tMigrateFailed       = i18n.New("%s を移せませんでした: 移行 %d で失敗しました (%s)。版 %d のままで、何も移していません", "could not migrate %s: migration %d failed (%s); it stays at version %d and nothing was migrated")
	tMigrateFailedBackup = i18n.New("%s を移せませんでした: 移行 %d で失敗しました (%s)。版 %d のままで、何も移していません。移す前の写しは backups/%s です", "could not migrate %s: migration %d failed (%s); it stays at version %d and nothing was migrated. The copy before migrating is backups/%s")
	tEnterBusy           = i18n.New("%s はほかの yugao が使っています。しばらくしてからもう一度", "another yugao is using %s; try again in a while")
	tEnterVersionChanged = i18n.New("%s の版が変わりました。何も変えていません", "the version of %s changed; nothing was changed")
	tEnterNoBackup       = i18n.New("%s を移せませんでした: 写しを作れません (%s)。何も変えていません", "could not migrate %s: cannot make the copy (%s); nothing was changed")
	tEnterMigrateFailed  = i18n.New("%s を移せませんでした: %s。何も変えていません", "could not migrate %s: %s; nothing was changed")
	tEnterNoData         = i18n.New("%s を開けませんでした: データがありません (作りません)", "could not open %s: there is no data (none is made)")
	tEnterOlder          = i18n.New("%s を開けませんでした: 版が違います (古い yugao のデータ)。enter で移して開けます", "could not open %s: another version (data of an older yugao); enter migrates and opens it")
	tEnterNewer          = i18n.New("%s を開けませんでした: 版が違います (新しい yugao のデータ)。新しい yugao で開いてください", "could not open %s: another version (data of a newer yugao); open it with a newer yugao")
	tEnterFailed         = i18n.New("%s を開けませんでした: %s", "could not open %s: %s")

	// planned_start.go (PlannedError)
	tPlannedBranchChanged = i18n.New("%s: ブランチが変わりました。読み直します", "%s: the branch changed; reading again")
	tPlannedDataMade      = i18n.New("%s にデータができました。読み直します", "%s has data now; reading again")
	tPlannedNoData        = i18n.New("%s のデータがありません。読み直します", "%s has no data; reading again")
	tPlannedOlder         = i18n.New("%s は古い yugao のデータです。先に enter で移してください", "%s has data of an older yugao; migrate it with enter first")
	tPlannedCannot        = i18n.New("%s で始められません: %s", "cannot start in %s: %s")

	// bare_enter.go (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 3 章)
	tNotBare        = i18n.New("bare のリポジトリではありません", "not a bare repository")
	tBareUnknown    = i18n.New("bare のリポジトリの形が分かりません (.git・.bare・name.git のどれでもありません)", "the form of the bare repository is not known (none of .git, .bare, name.git)")
	tBareNoPlace    = i18n.New("登録してから、横断の画面の p で worktree の場所を決めてください", "register it, then set the place of its worktrees with p in the cross-repo view")
	tBareNoPlaceSet = i18n.New("worktree の場所が決まっていません (p で決めてください)", "the place of the worktrees is not set (set it with p)")
	tWorktreeGone   = i18n.New("その worktree はもうありません (動いたか、確かめに通りません)", "that worktree is gone (moved, or it does not check out)")

	// here.go (openspec/changes/archive/2026-12-15-cross-repo-first design-inrepo.md)
	tHereUnknown = i18n.New("このリポジトリのフォルダが分かりません", "the folder of this repository is not known")
	tHereChanged = i18n.New("このリポジトリのフォルダが開いたときと変わりました", "the folder of this repository changed since it was opened")
)

// approval_list.go, approval.go (the list of approvals): the reasons of fixed words only
// (openspec/changes/archive/2026-12-14-approval-list design-output.md 3 章). No path, no error text.
var (
	tListTooBig       = i18n.New("データが大きすぎて読めません。TUI で開いてください", "the data is too large to read; open it in the TUI")
	tListBusy         = i18n.New("ほかの yugao が書いています。少し待って読み直してください", "another yugao is writing; wait a little and read again")
	tListUnreadable   = i18n.New("読めませんでした。TUI で開いてください", "could not be read; open it in the TUI")
	tListMismatch     = i18n.New("GitHub の名前が登録と違います。TUI で開いて確かめてください", "the GitHub name differs from the registration; open it in the TUI to check")
	tListDuplicate    = i18n.New("登録が重なっています", "the registration is duplicated")
	tListUnregistered = i18n.New("登録していないリポジトリです。登録すると web_path が付きます", "not a registered repository; registering it adds web_path")
)

// events.go (#197 design.md 3.1): the lines about the registrations whose events are not read.
var (
	tEventsUnregistered  = i18n.New("このリポジトリは登録していないので、出来事を読みません (yugao repos で登録してください)", "this repository is not registered: its events are not read (register it with yugao repos)")
	tEventsDuplicateHere = i18n.New("このリポジトリは登録が重なっているので、出来事を読みません", "this repository is registered twice: its events are not read")
	tEventsDuplicate     = i18n.New("%s: 登録が重なっているので、出来事を読みません", "%s: registered twice, its events are not read")
	tEventsUnscoped      = i18n.NewN("owner/name のない登録 %d 件の出来事は読みません", "the events of %d registration without owner/name are not read", "the events of %d registrations without owner/name are not read")
)

// mcp_repos.go (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 3 章): the agent's words, with
// neither its input nor a path.
var (
	tRepoArg         = i18n.New("repo は owner/name の形で渡してください", "Pass repo as owner/name")
	tRepoNotAllowed  = i18n.New("このリポジトリは MCP で使えません。使えるものは list_repos で見られます (許すのは利用者です)", "This repository is not available over MCP. See list_repos for the ones that are (the user allows them)")
	tRepoMissing     = i18n.New("このリポジトリは手元にありません。取ってくるのは利用者です", "This repository is not on this machine. The user fetches it")
	tRepoOldStore    = i18n.New("このリポジトリのデータは古い版の yugao のものです。利用者が TUI で開いて移すまで使えません", "This repository's data is from an older yugao. It can be used after the user opens it in the TUI and migrates it")
	tRepoNewStore    = i18n.New("このリポジトリのデータは新しい版の yugao のものです", "This repository's data is from a newer yugao")
	tRepoNoData      = i18n.New("このリポジトリにはまだ yugao の変更がありません。start_review で始めます", "This repository has no yugao changes yet. Start one with start_review")
	tRepoUnavailable = i18n.New("このリポジトリは今使えません。利用者が TUI で開いて確かめてください", "This repository cannot be used now. The user can open it in the TUI to check")
)

// approve_proposal.go: why [review] approve_proposal is not used, after the words that name
// it (internal/config has the others). No path.
var (
	tApproveNoWay      = i18n.New("config.toml までの道筋を確かめられません", "the way to config.toml cannot be checked")
	tApproveNoRegistry = i18n.New("リポジトリの登録を読めません", "the registration of the repositories cannot be read")
	tApproveNoPlaces   = i18n.New("リポジトリの worktree の場所を確かめられません", "the places of the repositories' worktrees cannot be checked")
	tApproveInRepo     = i18n.New("config.toml がリポジトリの中にあります", "config.toml is inside a repository")
)

// open_command.go (#395): why [open] command is not used (the reasons above and
// internal/config's, and the registered repository a place of which could not be checked).
var (
	tOpenCommandUnused    = i18n.New("[open] command を使いません: %s", "[open] command is not used: %s")
	tOpenCommandUnusedFor = i18n.New("[open] command を使いません: %s (%s)", "[open] command is not used: %s (%s)")
)

// agent_notify.go (#433): why [agent] notify is not used (the reasons above and
// internal/config's), and herdr's failures that have no words of its own.
var (
	tNotifyUnused    = i18n.New("[agent] notify を使いません: %s", "[agent] notify is not used: %s")
	tNotifyUnusedFor = i18n.New("[agent] notify を使いません: %s (%s)", "[agent] notify is not used: %s (%s)")
	tNotifyNoHome    = i18n.New("ホームのフォルダが分かりません", "the home folder is not known")
	tHerdrStopped    = i18n.New("herdr が時間内に答えません", "herdr did not answer in time")
	tHerdrAnswer     = i18n.New("herdr の答えの形が分かりません", "herdr's answer is not of a known form")
	tHerdrRefused    = i18n.New("herdr に渡せない画面か文です", "a screen or a text that cannot be given to herdr")
	tRexStopped      = i18n.New("rex が時間内に答えません", "rex did not answer in time")
	tRexAnswer       = i18n.New("rex の答えの形が分かりません", "rex's answer is not of a known form")
	tRexRefused      = i18n.New("rex に渡せない画面か文です", "a screen or a text that cannot be given to rex")
	tRexFar          = i18n.New("rex のサーバーがこの機械のものではありません (REX_SERVER)", "the rex server is not on this computer (REX_SERVER)")
	tRexOld          = i18n.New("この版の rex では Enter まで押せません。rex を新しくするか、notify を \"paste\" にしてください", "this version of rex cannot press Enter too: update rex, or set notify to \"paste\"")
)

// store_migrate.go (#377): why [store] migrate = "auto" is not used (the reasons above and
// internal/config's, and the registered repository a place of which could not be checked),
// and why a store was not migrated, without the repository's name. No path.
var (
	tStoreMigrateUnused    = i18n.New("[store] migrate を使いません: %s", "[store] migrate is not used: %s")
	tStoreMigrateUnusedFor = i18n.New("[store] migrate を使いません: %s (%s)", "[store] migrate is not used: %s (%s)")
	tStoreMigrateDev       = i18n.New("リリース版でないビルドです", "this build is not a release")
	tMigrateBare           = i18n.New("bare は worktree を選んで TUI から移します", "a bare repository is migrated from the TUI, by one of its worktrees")
	tMigrateNewer          = i18n.New("新しい yugao のデータです", "data of a newer yugao")
	tMigratePathHidden     = i18n.New("読めません (わけに手元のパスがあるので出しません。yugao tui の横断の画面で見られます)", "cannot be read (why is not shown: it holds a path of this computer; the cross-repo view of yugao tui shows it)")
	tMigrateBackupExists   = i18n.New("前に作った写し (版 %d) があります。TUI の enter で確かめて移します。戻すときは、いちばん新しい写しを使います",
		"a copy made before (version %d) is there: migrate it from the TUI with enter. To go back, use the newest copy")
	tMigrateStep       = i18n.New("移行 %d で失敗しました (%s)。版 %d のままで、何も移していません", "migration %d failed (%s); it stays at version %d and nothing was migrated")
	tMigrateStepBackup = i18n.New("移行 %d で失敗しました (%s)。版 %d のままで、何も移していません。移す前の写しは backups/%s です",
		"migration %d failed (%s); it stays at version %d and nothing was migrated. The copy before migrating is backups/%s")
	tMigrateNoBackup = i18n.New("写しを作れません (%s)。何も変えていません", "cannot make the copy (%s); nothing was changed")
)

// mcp_repos.go: the lines for the user in the MCP client's log (design.md 8 章). No path.
var (
	tMCPLogUnregistered = i18n.New("yugao mcp: [mcp] repos: 登録が無いので使いません: %s", "yugao mcp: [mcp] repos: not registered, so not used: %s")
	tMCPLogDuplicated   = i18n.New("yugao mcp: [mcp] repos: 登録が重なっているので使いません: %s", "yugao mcp: [mcp] repos: registered twice, so not used: %s")
	tMCPLogConfigInRepo = i18n.New("yugao mcp: [mcp] repos を使いません: config.toml が登録したリポジトリの中にあります", "yugao mcp: [mcp] repos is not used: config.toml is inside a registered repository")
	tMCPLogStateInRepo  = i18n.New("yugao mcp: [mcp] repos を使いません: 設定か state のフォルダが、許したリポジトリの中にあります", "yugao mcp: [mcp] repos is not used: the settings' or the state's folder is inside an allowed repository")
	tMCPLogNoHome       = i18n.New("yugao mcp: [mcp] repos を使いません: 登録の worktrees が ~/ で始まりますが、ホームのフォルダが分かりません (HOME を確かめてください)", "yugao mcp: [mcp] repos is not used: a registration's worktrees begins with ~/ but the home folder is not known (check HOME)")
	tMCPLogNoDirs       = i18n.New("yugao mcp: [mcp] repos を使いません: yugao のフォルダが分かりません (HOME を絶対パスにしてください)", "yugao mcp: [mcp] repos is not used: yugao's folders are not known (make HOME an absolute path)")
	tMCPLogRefused      = i18n.New("yugao mcp: [mcp] repos を使いません: %s", "yugao mcp: [mcp] repos is not used: %s")
	tMCPLogBadName      = i18n.New("yugao mcp: [mcp] repos を使いません: 名前の形が違います (%d つ目)", "yugao mcp: [mcp] repos is not used: a name is not of the form owner/name (number %d)")
	tMCPLogUnreadable   = i18n.New("yugao mcp: [mcp] repos を使いません: config.toml を読めません", "yugao mcp: [mcp] repos is not used: config.toml cannot be read")
	tMCPLogNoRegistry   = i18n.New("yugao mcp: [mcp] repos を使いません: 登録を読めません", "yugao mcp: [mcp] repos is not used: the registration cannot be read")
	tMCPLogOpen         = i18n.New("yugao mcp: %s を開けません: %s", "yugao mcp: cannot open %s: %s")
)

// chrome.go
var tChromeRegistration = i18n.New("リポジトリの登録を読めないので、置く場所が登録したリポジトリの外にあるか確かめられません (yugao repos で確かめてください)",
	"the registration of the repositories cannot be read, so no place can be checked to be outside them (see yugao repos)")

// mcp_repos.go: a repository registered in bare form, opened in the worktree of the
// branch a tool names (openspec/changes/archive/2026-12-15-mcp-repos-bare design-mcp.md 2 章). Neither the
// agent's input nor a path nor a worktree's name.
var (
	tRepoNeedsBranch = i18n.New("bare の形で登録したリポジトリでは、head (start_review) か change・thread を渡してください。その枝を checkout している worktree で開きます",
		"For a repository registered in bare form, pass head (start_review), change or thread. It is opened in the worktree that has that branch checked out")
	tRepoBranchArg  = i18n.New("head はブランチの名前で渡してください", "Pass head as a branch name")
	tRepoNoWorktree = i18n.New("この枝を checkout している worktree が、登録した置き場所にありません。登録した置き場所に worktree を作ってから呼び直してください (置き場所は利用者に聞きます。足すのは利用者で、yugao repos set-worktrees・横断の画面の p)",
		"No worktree in the registered places has this branch checked out. Make the worktree in a registered place and call again (ask the user where; the user adds places with yugao repos set-worktrees or p in the cross-repo view)")
	tRepoWorktreeTwice = i18n.New("この枝を checkout している worktree が 2 つあり、どちらで開くか決められません。利用者が片方を外します",
		"Two worktrees have this branch checked out, so yugao cannot choose one. The user removes one of them")
	tRepoNoPlace = i18n.New("このリポジトリは worktree の置き場所が決まっていません。決めるのは利用者です (yugao repos set-worktrees・横断の画面の p)",
		"No place is set for this repository's worktrees. The user sets one (yugao repos set-worktrees, p in the cross-repo view)")
	// tMCPLogWorktreesMore is the user's line when the worktrees could not all be looked
	// at (their limit or time) and none of the branch was found.
	tMCPLogWorktreesMore = i18n.New("yugao mcp: %s: worktree を探しきれませんでした (上限か時間)", "yugao mcp: %s: not every worktree could be looked at (the limit or the time)")
)
