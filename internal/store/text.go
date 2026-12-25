package store

import "github.com/amasok/yugao/internal/i18n"

// The errors of the store in both languages (Issue #46). The checks of the files and folders
// of a store tell their reason by a value (placeReason), not by their text.
var (
	tNotNew      = i18n.New("データが既にあります", "there is data already")
	tSendLocked  = i18n.New("別のプロセスが送っています", "another process is sending")
	tWebLocked   = i18n.New("このリポジトリの yugao web はもう動いています", "yugao web is already running for this repository")
	tNewerSchema = i18n.New("ローカルのストアが、この yugao より新しい版で作られています。yugao を最新の版に更新してください",
		"the local store was made by a newer version of yugao; update yugao to the latest version")
	tTooManyHeads = i18n.New("読む head が多すぎます", "too many heads to read")

	// existing.go
	tNoData          = i18n.New("データなし", "no data")
	tBackupDir       = i18n.New("写しのフォルダ (yugao/backups) を読めません", "the folder of the copies (yugao/backups) cannot be read")
	tTooLarge        = i18n.New("大きすぎます", "too large")
	tTooBigValue     = i18n.New("大きすぎる値があります", "a value is too large")
	tShape           = i18n.New("形が違います", "not of yugao's form")
	tSwapped         = i18n.New("開く間にすり替わりました", "swapped while it was opened")
	tTimeout         = i18n.New("時間切れ", "timed out")
	tBusy            = i18n.New("ほかの yugao が使っています", "another yugao is using it")
	tVersionChanged  = i18n.New("版が変わりました", "the version changed")
	tVersion         = i18n.New("版が違います", "another version")
	tVersionOlder    = i18n.New("版が違います (古い yugao のデータ: 版 %d、この yugao は版 %d)", "another version (data of an older yugao: version %d; this yugao is version %d)")
	tVersionNewer    = i18n.New("版が違います (新しい yugao のデータ: 版 %d、この yugao は版 %d)", "another version (data of a newer yugao: version %d; this yugao is version %d)")
	tMigrateFailed   = i18n.New("移行 %d で失敗しました (%s)", "migration %d failed (%s)")
	tPlace           = i18n.New("%s が%s", "%s %s")
	tWhyMissing      = i18n.New("ありません", "is missing")
	tWhyCommondir    = i18n.New("あります (共通ディレクトリが別の場所です)", "is there (the common directory is elsewhere)")
	tWhyOpen         = i18n.New("グループかほかの人に開いています (直しません)", "is open to the group or others (not mended)")
	tWhySymlink      = i18n.New("シンボリックリンクです", "is a symbolic link")
	tWhyNotDir       = i18n.New("ディレクトリではありません", "is not a directory")
	tWhyNotRegular   = i18n.New("普通のファイルではありません", "is not a regular file")
	tWhyHardLink     = i18n.New("ハードリンクです", "is a hard link")
	tWhyNotMine      = i18n.New("今の利用者のものではありません", "is not the current user's")
	tWhyGroupWrite   = i18n.New("グループかほかの人が書けます", "is writable by the group or others")
	tWhyUnusable     = i18n.New("使えません", "cannot be used")
	tCommonNotDir    = i18n.New("%s がディレクトリではないので開きません", "%s is not a directory; not opened")
	tCommonNotMine   = i18n.New("%s の持ち主が今の利用者ではないので開きません", "%s is not owned by the current user; not opened")
	tCommonShared    = i18n.New("%s をグループかほかの人が書けるので開きません (core.sharedRepository などの設定のリポジトリでは使えません)", "%s is writable by the group or others; not opened (a repository set up with core.sharedRepository or the like cannot be used)")
	tOpenSwapped     = i18n.New("%s が開く間にすり替わったので開きません", "%s was swapped while it was opened; not opened")
	tFileSymlink     = i18n.New("%s がシンボリックリンクなので開きません", "%s is a symbolic link; not opened")
	tFileNotDir      = i18n.New("%s がディレクトリではないので開きません", "%s is not a directory; not opened")
	tFileNotRegular  = i18n.New("%s が普通のファイルではないので開きません", "%s is not a regular file; not opened")
	tFileNotMine     = i18n.New("%s の持ち主が今の利用者ではないので開きません", "%s is not owned by the current user; not opened")
	tFileHardLink    = i18n.New("%s がハードリンクなので開きません", "%s is a hard link; not opened")
	tFileTooOpenDir  = i18n.New("%s の権限が広すぎます (0700 にしてください)", "%s is open to others (make it 0700)")
	tFileUnknownWhat = i18n.New("%s は使えません", "%s cannot be used")
)
