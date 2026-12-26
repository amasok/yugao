package gitrepo

import "github.com/amasok/yugao/internal/i18n"

// The errors of running git in both languages (Issue #46). What git itself prints (its
// stderr, run with LC_ALL=C) is not translated. The value of a hook or a file that runs on
// push ("sha256:…, N バイト") is part of the approval's fingerprint, so it is the same in
// every language and is not a pair.
var (
	tTooLarge   = i18n.New("git の出力が大きすぎます", "git's output is too large")
	tTimedOut   = i18n.New("git %s: %s で打ち切りました", "git %s: stopped after %s")
	tNotFetched = i18n.New("部分クローンで手元にないオブジェクトを読もうとしました。yugao は読むときに取得しません。git で取ってきてから (例: 同じ差分を git diff で、同じファイルを git show <コミット>:<パス> で一度表示する)、やり直してください",
		"tried to read an object a partial clone does not have here; yugao does not fetch while reading. Fetch it with git first (for one, show the same diff once with git diff, or the same file with git show <commit>:<path>), then try again")

	// objcheck.go
	tObjectMismatch = i18n.New("リポジトリのオブジェクトの中身が、その id と合いません (.git の中のオブジェクトが書き換えられています)。表示も送り出しもしません",
		"an object of the repository does not match its id (the objects in .git were changed); it is neither shown nor sent")
	tCheckTooLarge = i18n.New("オブジェクトが多すぎて、中身が id と合うかを確かめられません (%d 個・%d MiB まで)。表示も送り出しもしません",
		"too many objects to check that their content matches their ids (at most %d objects, %d MiB); nothing is shown or sent")
	tObjectMissing = i18n.New("オブジェクトがありません", "the object is missing")
	tDiffTreeLine  = i18n.New("git diff-tree の出力を読めません", "cannot read the output of git diff-tree")
	tCatFileLine   = i18n.New("git cat-file --batch の出力を読めません", "cannot read the output of git cat-file --batch")
	tNotAFile      = i18n.New("ファイルではありません", "it is not a file")
	tNoSuchPath    = i18n.New("そのパスはありません", "there is no such path")

	// file.go
	tFileTooLarge = i18n.New("ファイルが大きすぎます", "the file is too large")
	tBadOID       = i18n.New("oid が正しくありません", "the oid is not valid")
	tBadPath      = i18n.New("パスが正しくありません", "the path is not valid")
	tCatFileSize  = i18n.New("git cat-file -s の出力を読めません", "cannot read the output of git cat-file -s")
	tBlameLine    = i18n.New("git blame の出力を読めません", "cannot read the output of git blame")

	// repo.go
	tBare          = i18n.New("bare のリポジトリです。worktree の中で開いてください", "this is a bare repository; open it inside a worktree")
	tBareRefused   = i18n.New("git の safe.bareRepository が bare の中を断りました。worktree の中で開くか、横断の画面から入ってください", "git's safe.bareRepository refused the bare repository; open yugao inside a worktree, or go in from the cross-repo view")
	tNotRepo       = i18n.New("git のリポジトリの中で実行してください", "run it inside a git repository")
	tBadBranch     = i18n.New("このブランチの名前は使えません", "this branch name cannot be used")
	tDetached      = i18n.New("今のブランチがありません (detached HEAD)。ブランチを指定してください", "there is no current branch (detached HEAD); name a branch")
	tOldGit        = i18n.New("git 2.31 以上が要ります", "git 2.31 or later is needed")
	tWithCause     = i18n.New("%w (%v)", "%w (%v)")
	tNoBranch      = i18n.New("ブランチ %s がありません", "there is no branch %s")
	tRevParseOID   = i18n.New("git rev-parse の答えが oid ではありません", "git rev-parse did not answer an oid")
	tBadHeadOID    = i18n.New("head の oid が正しくありません", "the head's oid is not valid")
	tNoBaseBranch  = i18n.New("base のブランチ %s がありません", "there is no base branch %s")
	tNoCommonBase  = i18n.New("base のブランチ %s と head に共通の祖先がありません", "the base branch %s and the head have no common ancestor")
	tMergeBaseOID  = i18n.New("git merge-base の答えが oid ではありません", "git merge-base did not answer an oid")
	tNoCommonAnc   = i18n.New("base と head に共通の祖先がありません", "the base and the head have no common ancestor")
	tRevListOID    = i18n.New("git rev-list の答えが oid ではありません", "git rev-list did not answer an oid")
	tNoCommit      = i18n.New("コミット %s がありません (短いときは、ほかのものと区別できる長さにしてください)", "there is no commit %s (if it is short, make it long enough to tell it from others)")
	tUnreadableLog = i18n.New("コミットのメッセージを読めません (NUL を含むコミットがあります)", "cannot read the commit messages (a commit has a NUL)")

	// repo.go, CheckBase. When only the folder differs, the list's spelling may be that of
	// another branch's folder, so it is not said to be the name.
	tBaseCase       = i18n.New("base のブランチ %s がありません。大文字と小文字だけが違う %s があります。その名前で指定してください", "there is no base branch %s, but there is %s, which differs only in case: name that one")
	tBaseFolderCase = i18n.New("base のブランチ %s がありません。手元の git の一覧では %s です (フォルダの大文字と小文字だけが違います)。リモートの名前がこれと違うときは、git pack-refs --all のあとに git fetch --prune をすると、一覧がリモートの名前になります", "there is no base branch %s: git lists it here as %s, its folder in another case. If the remote's name is not that one, git pack-refs --all and then git fetch --prune make the list the remote's")

	// diff.go
	tDiffNoPath     = i18n.New("差分を読めません: ファイルのパスが分かりません", "cannot read the diff: a file's path is not known")
	tDiffHunkLine   = i18n.New("差分を読めません: hunk の中の行 %q", "cannot read the diff: the line %q in a hunk")
	tDiffLine       = i18n.New("差分を読めません: %q", "cannot read the diff: %q")
	tDiffHunkEnded  = i18n.New("差分を読めません: hunk が途中で終わっています", "cannot read the diff: a hunk ends too early")
	tDiffOpenQuote  = i18n.New("差分を読めません: 閉じていない引用 %q", "cannot read the diff: the quote %q is not closed")
	tDiffQuote      = i18n.New("差分を読めません: 引用 %q", "cannot read the diff: the quote %q")
	tDiffHunkHeader = i18n.New("差分を読めません: hunk の見出し %q", "cannot read the diff: the hunk header %q")

	// pushruns.go, fastforward.go
	tHookNotRegular = i18n.New("フック %s が普通のファイルではありません", "the hook %s is not a regular file")
	tHookUnreadable = i18n.New("フック %s を読めません: %w", "cannot read the hook %s: %w")
	tNotRegular     = i18n.New("普通のファイルではありません", "not a regular file")
	tLargerThan     = i18n.New("%d バイトより大きい", "larger than %d bytes")
	tConfigOutput   = i18n.New("git config の出力を読めません", "cannot read the output of git config")
	tFileUnreadable = i18n.New("%s を読めません: %w", "cannot read %s: %w")
	tTempInRepo     = i18n.New("一時のフォルダ %s がリポジトリの中にあります", "the temporary folder %s is inside the repository")

	// taskfile.go: why a .asana.json is not read (outbox.TaskUnreadable takes it).
	tTaskUnreadable = i18n.New("読めません", "cannot be read")
	tTaskSymlink    = i18n.New("シンボリックリンクです", "is a symbolic link")
	tTaskNotRegular = i18n.New("普通のファイルではありません", "is not a regular file")
	tTaskNotMine    = i18n.New("持ち主が違います", "has another owner")
	tTaskTooLarge   = i18n.New("大きすぎます", "is too large")
	tTaskChanged    = i18n.New("読む間に変わりました", "changed while it was read")
)
