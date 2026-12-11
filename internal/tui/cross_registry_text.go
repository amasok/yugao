package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts added for the global registration, startup routing, and repository forms
// (openspec/changes/ghq-anywhere/design.md 6 章). Kept separate from cross_organize_text.go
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
	tCrossBareEnter    = i18n.New("worktree を選ぶ画面は次の版で入ります。worktree の中で yugao を開いてください", "the screen to choose a worktree comes in the next version; open yugao inside a worktree")
)
