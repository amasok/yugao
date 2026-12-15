package workspace

import "github.com/amasok/yugao/internal/i18n"

// The texts of the registration in both languages (Issue #46). What is kept in a value
// (Registration.Refused, the header of folders.toml) is written in i18n.Default() when it
// is made.
var (
	// folders.go
	tFoldersHeader     = i18n.New("# yugao が横断の画面の a / x で書き換える。手で直してもよい (書き換えるとコメントは消える)。\n", "# yugao rewrites this with a / x in the cross-repo view. It may be edited by hand (a rewrite drops the comments).\n")
	tSettingsInside    = i18n.New("設定のフォルダ (XDG_CONFIG_HOME の yugao) がこのフォルダの中にあるので、登録を使えません", "the settings folder (yugao in XDG_CONFIG_HOME) is inside this folder, so the registration cannot be used")
	tFoldersUnreadable = i18n.New("folders.toml を読めません: %s", "cannot read folders.toml: %s")
	tDirSymlink        = i18n.New("設定のフォルダがシンボリックリンクです", "the settings folder is a symbolic link")
	tDirNotDir         = i18n.New("設定のフォルダがフォルダではありません", "the settings folder is not a folder")
	tDirNotMine        = i18n.New("設定のフォルダの持ち主が今の利用者ではありません", "the settings folder is not owned by the current user")
	tDirWritable       = i18n.New("設定のフォルダをグループかほかの人が書けます", "the group or others can write the settings folder")
	tSwapped           = i18n.New("読む間にすり替わりました", "swapped while it was read")
	tFileSymlink       = i18n.New("シンボリックリンクです", "a symbolic link")
	tFileNotRegular    = i18n.New("普通のファイルではありません", "not a regular file")
	tFileNotMine       = i18n.New("持ち主が今の利用者ではありません", "not owned by the current user")
	tFileWritable      = i18n.New("グループかほかの人が書けます", "the group or others can write it")
	tFileOver          = i18n.New("1 MiB を超えています", "larger than 1 MiB")
	tBadName           = i18n.New("登録できない名前です: %q", "a name that cannot be registered: %q")
	tBadGitHub         = i18n.New("GitHub の owner/name の形ではありません: %q", "not of the form of a GitHub owner/name: %q")
	tTooManyRepos      = i18n.New("1 つのフォルダに登録できるのは %d までです", "up to %d can be registered in one folder")
	tBadWorktrees      = i18n.New("PR 予定の場所に使えません: %q (リポジトリの中の相対パス、1〜3 個の名前、.git でないもの)", "cannot be the place of planned PRs: %q (a relative path in the repository, 1 to 3 names, not .git)")
	tTooManyFolders    = i18n.New("登録できるフォルダは %d までです", "up to %d folders can be registered")
	tFoldersOver       = i18n.New("folders.toml が 1 MiB を超えます", "folders.toml would be larger than 1 MiB")
	tFoldersBusy       = i18n.New("folders.toml を、ほかの yugao が書き換えています。しばらくしてからもう一度", "another yugao is rewriting folders.toml; try again in a while")

	// scan.go, worktrees.go: why a registered repository is not read (RepoError).
	tMissing           = i18n.New("見つかりません", "not found")
	tRepoBadName       = i18n.New("名前が使えません", "the name cannot be used")
	tRepoSymlink       = i18n.New("シンボリックリンクです", "a symbolic link")
	tRepoNotDir        = i18n.New("フォルダではありません", "not a folder")
	tRepoNotMine       = i18n.New("持ち主が違います", "another owner")
	tRepoNotGit        = i18n.New("git のリポジトリではありません", "not a git repository")
	tGitSymlink        = i18n.New(".git がシンボリックリンクです", ".git is a symbolic link")
	tGitFile           = i18n.New(".git がファイルです (worktree・submodule)", ".git is a file (a worktree or submodule)")
	tGitNotMine        = i18n.New(".git の持ち主が違います", ".git has another owner")
	tGitWritable       = i18n.New(".git をグループかほかの人が書けます", "the group or others can write .git")
	tGitCommondir      = i18n.New(".git/commondir があります", ".git/commondir is there")
	tNoPermission      = i18n.New("読む権限がありません", "no permission to read")
	tDirUnreadable     = i18n.New("フォルダを読めません", "cannot read the folder")
	tWorktreesUnusable = i18n.New("PR 予定の場所が使えません", "the place of planned PRs cannot be used")
	tNoBranch          = i18n.New("ブランチなし", "no branch")
	tNotWorktree       = i18n.New("対象外", "not a worktree of it")

	// forms.go, worktrees.go (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 1・2 章).
	tCoreWorktree = i18n.New("core.worktree を使うリポジトリは扱いません", "a repository that uses core.worktree is not handled")
	tRepoBare     = i18n.New("bare のリポジトリです", "a bare repository")
	tGitConfig    = i18n.New("git の config を読めません (シンボリックリンク・普通のファイルでない・64 KiB を超える・core.bare の値)", "cannot read the git config (a symbolic link, not a regular file, over 64 KiB, or the value of core.bare)")
	tPlaceMany    = i18n.New("worktree の置き場所は %d か所までです", "up to %d places of worktrees")
	tPlaceForm    = i18n.New("この形のリポジトリには使えない置き場所です", "a place this form of repository cannot take")
	tNoPlace      = i18n.New("worktree の場所が決まっていません (p で決めてください)", "the place of the worktrees is not set (set it with p)")

	// registry.go (design.md 1 章).
	tReposHeader     = i18n.New("# yugao が横断の画面の a / x / p と yugao repos で書き換える。手で直してもよい (書き換えるとコメントは消える)。\n", "# yugao rewrites this with a / x / p in the cross-repo view and with yugao repos. It may be edited by hand (a rewrite drops the comments).\n")
	tReposUnreadable = i18n.New("repos.toml を読めません: %s", "cannot read repos.toml: %s")
	tSettingsInRepo  = i18n.New("設定のフォルダ (XDG_CONFIG_HOME の yugao) が登録したリポジトリの中にあるので、登録を使えません", "the settings folder (yugao in XDG_CONFIG_HOME) is inside a registered repository, so the registration cannot be used")
	tFoldersUnusable = i18n.New("folders.toml を使えません (%s)", "cannot use folders.toml (%s)")
	tUnmovable       = i18n.NewN("folders.toml の %d 件を移せません (上限を超える %d 件・決まりに合わない %d 件・同じ場所 %d 件)", "cannot move %d entry of folders.toml (%d beyond the bound, %d of the wrong form, %d at the same path)", "cannot move %d entries of folders.toml (%d beyond the bound, %d of the wrong form, %d at the same path)")
	tBadEntry        = i18n.New("登録できません: %q", "cannot be registered: %q")
	tSameRepo        = i18n.New("同じリポジトリが登録されています: %s", "the same repository is registered: %s")
	tTooManyEntries  = i18n.New("登録できるのは %d 件までです", "up to %d can be registered")
)
