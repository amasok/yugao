package approvalkey

import "github.com/amasok/yugao/internal/i18n"

// The errors of the approval key and the files of the state folder in both languages
// (Issue #46).
var (
	// The files, as the messages call them (checkDirAs, checkFileAs).
	tKeyWhat      = i18n.New("承認の鍵", "the approval key")
	tWebCredsWhat = i18n.New("本人確認の鍵のファイル", "the file of the identity check keys")
	tOthersWhat   = i18n.New("読んだ時刻のファイル", "the file of the reading times")
	tLayoutWhat   = i18n.New("画面の並べ方を残すファイル", "the file of the screens' layout")
	tCountWhat    = i18n.New("回数のファイル", "the file of the counts")

	// approvalkey.go
	tNoKey          = i18n.New("承認の鍵がありません", "there is no approval key")
	tKeyNotMade     = i18n.New("承認の鍵を作れません: %w", "cannot make the approval key: %w")
	tKeyInRepo      = i18n.New("承認の鍵 (%s) がリポジトリの中にあるので使いません。XDG_CONFIG_HOME をリポジトリの外にしてください", "the approval key (%s) is inside the repository, so it is not used; set XDG_CONFIG_HOME outside the repository")
	tBadID          = i18n.New("承認の id の形ではありません", "not of the form of an approval id")
	tFileTooLarge   = i18n.New("%s が大きすぎます", "%s is too large")
	tKeySwapped     = i18n.New("承認の鍵 (%s) が読む間にすり替わったので使いません", "the approval key (%s) was swapped while it was read, so it is not used")
	tKeySize        = i18n.New("承認の鍵 (%s) の大きさが違うので使いません", "the approval key (%s) is not of the right size, so it is not used")
	tNoHardLink     = i18n.New("%w (承認の鍵のフォルダのファイルシステムがハードリンクを作れないかもしれません)", "%w (the file system of the approval key's folder may not make hard links)")
	tDirSymlink     = i18n.New("%sのフォルダ (%s) がシンボリックリンクなので使いません", "the folder of %s (%s) is a symbolic link, so it is not used")
	tDirNotDir      = i18n.New("%sのフォルダ (%s) がフォルダではないので使いません", "the folder of %s (%s) is not a folder, so it is not used")
	tDirNotMine     = i18n.New("%sのフォルダ (%s) の持ち主が今の利用者ではないので使いません", "the folder of %s (%s) is not owned by the current user, so it is not used")
	tDirWritable    = i18n.New("%sのフォルダ (%s) をほかの利用者が書けるので使いません", "the folder of %s (%s) can be written by other users, so it is not used")
	tFileSymlink    = i18n.New("%s (%s) がシンボリックリンクなので使いません", "%s (%s) is a symbolic link, so it is not used")
	tFileNotRegular = i18n.New("%s (%s) が普通のファイルではないので使いません", "%s (%s) is not a regular file, so it is not used")
	tFileNotMine    = i18n.New("%s (%s) の持ち主が今の利用者ではないので使いません", "%s (%s) is not owned by the current user, so it is not used")
	tFilePerm       = i18n.New("%s (%s) の権限が 0600 ではないので使いません", "the permissions of %s (%s) are not 0600, so it is not used")
	tFileSwapped    = i18n.New("%s (%s) が読む間にすり替わったので使いません", "%s (%s) was swapped while it was read, so it is not used")

	// agentsync.go
	tSyncLimit    = i18n.NewN("取り込みの上限です。%d 分後に", "the limit of syncs; try in %d minute", "the limit of syncs; try in %d minutes")
	tFileUnread   = i18n.New("%s を読めません: %w", "cannot read %s: %w")
	tSyncFileBusy = i18n.New("取り込みの回数のファイルを、ほかのプロセスが使っています", "another process is using the file of the sync counts")

	// chromewrites.go
	tChromeWriteLimit = i18n.New("Chrome からの書き込みの上限です。少し待ってから送ってください", "the limit of writes from Chrome; wait a little and send again")

	tWebCredsBusy = i18n.New("本人確認の鍵のファイルを、ほかのプロセスが使っています", "another process is using the file of the identity check keys")
	tOthersBusy   = i18n.New("読んだ時刻のファイルを、ほかのプロセスが使っています", "another process is using the file of the reading times")
	tOthersInRepo = i18n.New("%s がリポジトリの中にあるので使いません。XDG_STATE_HOME をリポジトリの外にしてください", "%s is inside the repository, so it is not used; set XDG_STATE_HOME outside the repository")
	tWatchWhat    = i18n.New("見張りの記録のファイル", "the file of the agents' waits")
	tWatchBusy    = i18n.New("見張りの記録のファイルを、ほかのプロセスが使っています", "another process is using the file of the agents' waits")
	// (tTargetsWhat: agenttargets.go)
	tTargetsInRepo = i18n.New("貼る先のファイル (%s) がリポジトリの中にあるので使いません。XDG_STATE_HOME をリポジトリの外にしてください", "the file of the chosen screens (%s) is inside the repository, so it is not used; set XDG_STATE_HOME outside the repository")
	tTargetsWhat   = i18n.New("貼る先のファイル", "the file of the chosen screens")
	tTargetsBusy   = i18n.New("貼る先のファイルを、ほかのプロセスが使っています", "another process is using the file of the chosen screens")
	tTargetsBroken = i18n.New("貼る先のファイルが読めません。貼る先を選び直すと、作り直します", "the file of the chosen screens cannot be read; choose the screen again to write it anew")
	tOthersBroken  = i18n.New("読んだ時刻のファイルが壊れていたので、空にしました。次から読めます", "the file of the reading times was broken, so it was emptied; it can be read from the next time")

	// webcreds.go
	tWebCredsSignature = i18n.New("本人確認の鍵のファイルの署名が合わないので使いません。TUI の W で登録し直してください", "the signature of the file of the identity check keys does not match, so it is not used; register again with W in the TUI")
	tWebCredsBroken    = i18n.New("本人確認の鍵のファイルを読めないので使いません。TUI の W で登録し直してください", "the file of the identity check keys cannot be read, so it is not used; register again with W in the TUI")
	tWebCredGone       = i18n.New("この鍵は登録から消されています", "this key was removed from the registered ones")
	tWebCredExists     = i18n.New("この鍵はもう登録されています", "this key is registered already")
	tTooManyWebCreds   = i18n.New("本人確認の鍵は %d 個までです。使わない鍵を消してください", "up to %d identity check keys; remove the keys not used")
	tBadCredential     = i18n.New("登録できない鍵です", "this key cannot be registered")
	tWebCredsTooLarge  = i18n.New("%s (%s) が大きすぎます: %w", "%s (%s) is too large: %w")
	tWebCredsIn        = i18n.New("%s (%s): %w", "%s (%s): %w")
	tWebCredsField     = i18n.New("%s (%s) の%s: %w", "%s (%s), bad %s: %w")
	tWebCredsTwice     = i18n.New("%s (%s) に同じ鍵が 2 つあります: %w", "%s (%s) has the same key twice: %w")
	tFieldID           = i18n.New("鍵の id", "key id")
	tFieldPublicKey    = i18n.New("公開鍵", "public key")
	tFieldAlg          = i18n.New("鍵の種類", "key type")
	tFieldAAGUID       = i18n.New("認証器の種類", "authenticator type")
)
