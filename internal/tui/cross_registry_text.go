package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts added for the global registration, startup routing, and repository forms
// (openspec/changes/archive/2026-12-14-ghq-anywhere/design.md 6 章). Kept separate from cross_organize_text.go
// and i18n stage 10.
var (
	// Header and top-of-screen notices (design.md 1.3, 2.2).
	tRegHeaderWithCount  = i18n.NewN("yugao ─ 横断  登録 %d 件 (%s)", "yugao ─ Cross  %d repo (%s)", "yugao ─ Cross  %d repos (%s)")
	tRegHeaderNoFile     = i18n.NewN("yugao ─ 横断  登録 %d 件", "yugao ─ Cross  %d repo", "yugao ─ Cross  %d repos")
	tRegHeaderEmpty      = i18n.New("yugao ─ 横断 (%s)", "yugao ─ Cross (%s)")
	tRegHeaderEmptyNoDir = i18n.New("yugao ─ 横断", "yugao ─ Cross")

	tRegFromFolders      = i18n.NewN("folders.toml の登録 %d 件を使っています (まだ repos.toml はありません)", "Using %d registration from folders.toml (no repos.toml yet)", "Using %d registrations from folders.toml (no repos.toml yet)")
	tRegFoldersUnusable  = i18n.New("folders.toml を使えません (%s)", "Cannot use folders.toml (%s)")
	tRegFoldersUnmovable = i18n.NewN("folders.toml の %d 件を移せません", "%d entry in folders.toml cannot be moved", "%d entries in folders.toml cannot be moved")
	tRegSkipped          = i18n.NewN("登録の %d 件を読めませんでした (%s)", "Could not read %d entry in registration (%s)", "Could not read %d entries in registration (%s)")

	tRegEmpty1 = i18n.New("  まだ登録したリポジトリがありません。", "  No repositories are registered yet.")
	tRegEmpty2 = i18n.New("  a でリポジトリを登録します。", "  Press a to register repositories.")
	tRegEmpty3 = i18n.New("  登録はこの PC の設定 (%s) に保存し、フォルダとリポジトリには何も書きません。", "  The registration is saved in this machine's settings (%s); nothing is written to folders or repositories.")

	// Repository status rows and stage 3 guidance on enter (design.md 2.2, design-tui.md 2).
	tCrossMissing      = i18n.New("手元にありません", "not found locally")
	tCrossMissingEnter = i18n.New("%s は手元にありません。ghq get で取ってくる機能は次の版で入ります", "%s is not found locally; fetching with ghq get comes in the next version")
	tBareWorktrees     = i18n.NewN("bare・worktree %d", "bare · %d worktree", "bare · %d worktrees")
	tBareTag           = i18n.New("bare", "bare")
	tBareNote          = i18n.New("bare (%s)", "bare (%s)")
)

// The registration screen's GitHub tab, the fetch with ghq get and the enter on a status
// row (openspec/changes/archive/2026-12-14-ghq-anywhere design-tui.md 1・2 章, design-github.md 3 章).
var (
	tGhTabs       = i18n.New("リポジトリを登録する   [GitHub]  フォルダ", "Register repositories   [GitHub]  Folder")
	tFolderTabs   = i18n.New("リポジトリを登録する   GitHub  [フォルダ] (%s の直下)", "Register repositories   GitHub  [Folder] (under %s)")
	tFolderTabKey = i18n.New("tab GitHub のタブ", "tab GitHub tab")
	tGhChosen     = i18n.New("選んだもの %d", "chosen %d")
	tGhOwner      = i18n.New(" owner: %s", " owner: %s")
	tGhReadNow    = i18n.New("今読みました", "read just now")
	tGhReadAgo    = i18n.NewN("%d 分前に読みました", "read %d minute ago", "read %d minutes ago")
	tGhHint       = i18n.New("   (owner か owner/name を打って enter で GitHub から読みます)", "   (type an owner or owner/name and press enter to read it from GitHub)")
	tGhReading    = i18n.New("   %s を読んでいます…", "   reading %s…")
	tGhNoGitHub   = i18n.New("GitHub から読めません (gh auth login)", "cannot read GitHub (gh auth login)")
	tGhNoRows     = i18n.New("   リポジトリがありません", "   no repositories")
	tGhTotal      = i18n.New("   %[1]s の %[2]d 件 (更新の新しい順)", "   %[2]d of %[1]s (most recently pushed first)")
	tGhHidden     = i18n.NewN("archived %d 件を隠しています (. で出す)", "%d archived hidden (. shows it)", "%d archived hidden (. shows them)")
	tGhMore       = i18n.NewN("ほか %d 件 (owner/name で読んでください)", "%d more (read it by owner/name)", "%d more (read them by owner/name)")
	tGhInputKeys  = i18n.New("enter 読む  tab フォルダのタブ  esc やめる", "enter read  tab folder tab  esc cancel")
	// The list's keys (openspec key-hints design-screens.md 2.10): tab and i are on the
	// heading's line (tGhTabsKeys), ? does not open the key list here.
	tGhListKeys    = i18n.New("space 選ぶ  enter 登録する  / 絞る  . archived  g 読み直す  esc やめる", "space choose  enter register  / filter  . archived  g read again  esc cancel")
	tGhTabsKeys    = i18n.New("tab フォルダ ・ i owner を打ち直す", "tab folder, i type the owner again")
	tGhFilterKeys  = i18n.New("文字 絞り込む  space 選ぶ  ↑/↓ 動く  enter 絞り込みを決める  esc 絞り込みを消す", "type to filter  space choose  ↑/↓ move  enter keep the filter  esc clear the filter")
	tGhLocalHere   = i18n.New("手元", "here")
	tGhLocalBare   = i18n.New("手元 (bare)", "here (bare)")
	tGhLocalTwo    = i18n.New("手元 %d か所", "here, %d places")
	tGhLocalBad    = i18n.New("読めません", "unreadable")
	tGhRegistered  = i18n.New("登録済み", "registered")
	tGhSizeUnknown = i18n.New("不明", "unknown")
	tSearchWhatTUI = i18n.New("owner か owner/name を打ってください", "type an owner or an owner/name")
	tGhChooseFirst = i18n.New("space で選んでから enter で登録します", "choose with space, then register with enter")
	tGhAllHave     = i18n.New("選んだものは登録済みです", "what was chosen is registered already")
	tGhCancel      = i18n.New("やめました", "cancelled")
	tGhUnreadable  = i18n.New("%s の手元の場所を使えません: %s", "cannot use the local folder of %s: %s")
	tGhRegisteredN = i18n.NewN("%d 件を登録しました", "%d repository registered", "%d repositories registered")
	tGhUnmovable   = i18n.New("%s。移せないものを folders.toml に残して登録を書きますか y/n", "%s. Write the registration, leaving what cannot be moved in folders.toml? y/n")

	// Choosing one of two places (design-tui.md 1.3).
	tPlaceTitle = i18n.New("%s は手元の %d か所にあります。登録する場所を選んでください", "%s is in %d places here; choose the one to register")
	tPlaceKeys  = i18n.New("enter 選ぶ  esc やめる", "enter choose  esc cancel")

	// The confirmation before ghq get (design-github.md 3 章).
	tGetTitle    = i18n.New("リポジトリを登録する", "Register repositories")
	tGetTitleRow = i18n.New("リポジトリを取ってくる", "Fetch a repository")
	tGetHere     = i18n.New("手元にあります", "here")
	tGetMissing  = i18n.New("手元にありません  %s  → 取ってきます", "not here  %s  → fetched")
	tGetCannot   = i18n.New("取ってこられません: %s", "cannot fetch: %s")
	tGetFork     = i18n.New("fork", "fork")
	tGetArchived = i18n.New("archived", "archived")
	tGetDest     = i18n.New(" 取ってくる先:  %s", " fetched to:  %s")
	tGetCommand  = i18n.New(" コマンド:      %s", " command:     %s")
	tGetLFS      = i18n.New(" LFS のファイルは大きさに入っていません", " LFS files are not counted in the size")
	tGetTerminal = i18n.New(" 端末を ghq に渡します。やめるときは Ctrl-C", " the terminal is handed to ghq; Ctrl-C stops it")
	tGetKeys     = i18n.New("y 登録して取ってくる   r 登録だけ   n やめる", "y register and fetch   r register only   n cancel")
	tGetKeysRow  = i18n.New("y 取ってくる   n やめる", "y fetch   n cancel")
	tGetRefused  = i18n.New("取ってこられないものがあります (r で登録だけにできます)", "some cannot be fetched (r registers only)")
	tGetRefusedR = i18n.New("取ってこられません", "it cannot be fetched")
	tGetBig      = i18n.New("%s は %s です。取ってきますか y/n", "%s is %s. Fetch it? y/n")
	tGetRunning  = i18n.New("%s を取ってきています…", "fetching %s…")
	tGetDone     = i18n.New("%s を取ってきました", "%s was fetched")
	tGetFailed   = i18n.New("ghq get が失敗しました (終了コード %d)。登録はそのままです。行の enter でもう一度", "ghq get failed (exit code %d); the registration is kept, enter on the row tries again")
	tGetNoRun    = i18n.New("この画面からは取ってこられません", "cannot fetch from this screen")

	// The enter on a status row (design-tui.md 2 章).
	tRowFound    = i18n.New("%s で見つかりました。登録に場所を書きますか y/n", "found in %s; write the place into the registration? y/n")
	tRowPlaced   = i18n.New("%s の場所を登録しました", "the place of %s was registered")
	tRowNoData   = i18n.New("%s に yugao のデータを作って開きますか (.git/yugao を作ります) y/n", "make yugao's data in %s and open it (makes .git/yugao)? y/n")
	tRowNoCreate = i18n.New("リポジトリの画面に入れません", "cannot open the repository's screen")
	tRowLooking  = i18n.New("%s を探しています…", "looking for %s…")
)
