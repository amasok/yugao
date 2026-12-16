package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the openspec tab (openspec.go).
var (
	tSpecTitle     = i18n.New("openspec (見つけた変更 %d)", "openspec (%d changes found)")
	tSpecTitleBare = i18n.New("openspec", "openspec")
	tSpecKeys      = i18n.New("j/k 動く  enter 開く  tab 木・中身  m 原文  d 差分へ  esc 戻る", "j/k move  enter open  tab tree/file  m raw  d to the diff  esc back")
	tSpecKeysShort = i18n.New("enter 開く tab 木・中身 m 原文 d 差分", "enter open tab tree/file m raw d diff")
	tSpecHelp      = i18n.New(" openspec   j/k ファイルを選ぶ (中身では送る)  enter 開く  tab 木と中身  m 原文・整えた表示  d 差分のタブのそのファイルへ (差分にあるものだけ)",
		" openspec   j/k pick a file (scroll in the file)  enter open  tab tree and file  m raw/drawn  d that file on the diff tab (files in the diff only)")
	tSpecNone = i18n.New("openspec の変更は見つかりません (PR の説明とコメントに openspec/changes/<名前>/ がありません)",
		"no openspec change found (the PR's description and comments have no openspec/changes/<name>/)")
	tSpecNotInTree    = i18n.New("見つかりません", "not found")
	tSpecTruncated    = i18n.New("(64 ファイルまで)", "(up to 64 files)")
	tSpecMore         = i18n.New("ほかに %d 件 (8 件まで)", "%d more (up to 8)")
	tSpecNoDefault    = i18n.New("既定のブランチが手元にないので、差分にあるファイルだけ", "no default branch here: only the files in the diff")
	tSpecHeadGone     = i18n.New("head のコミットが手元にありません", "the head's commit is not here")
	tSpecSymlink      = i18n.New("リンク", "link")
	tSpecSubmodule    = i18n.New("submodule", "submodule")
	tSpecDeleted      = i18n.New("この PR で消した", "deleted here")
	tSpecInDiff       = i18n.New("差分にあり", "in the diff")
	tSpecNotInDiff    = i18n.New("差分になし", "not in the diff")
	tSpecPlaces       = i18n.New("見つけた所", "Found in")
	tSpecPlaceDesc    = i18n.New("PR の説明 の %d 行目", "the PR's description, line %d")
	tSpecPlaceComment = i18n.New("%s のコメントの %d 行目 (%s)", "%s's comment, line %d (%s)")
	tSpecHiddenPlaces = i18n.New("ほか %d か所", "%d more places")
	tSpecPick         = i18n.New("ファイルを選んで enter で開きます", "pick a file and open it with enter")
	tSpecOpenHint     = i18n.New("enter で開きます", "enter opens it")
	tSpecNotRead      = i18n.New("読めない種類のファイルです (シンボリックリンクか submodule)", "a kind of file that is not read (a symbolic link or a submodule)")
	tSpecFromHead     = i18n.New("この PR で直している ・ head %s", "changed in this PR - head %s")
	tSpecFromHeadOnly = i18n.New("差分になし ・ head %s", "not in the diff - head %s")
	tSpecFromBase     = i18n.New("この PR で消しています ・ merge-base %s", "this PR deletes it - merge-base %s")
	tSpecFromDefault  = i18n.New("差分になし ・ %s %s", "not in the diff - %s %s")
	tSpecProgress     = i18n.New("進み具合 %s %d/%d ・ この PR で %d つ付けた", "progress %s %d/%d - %d ticked in this PR")
	tSpecCut          = i18n.New("64 KiB までを出しています (全体は yugao openspec show で)", "showing up to 64 KiB (yugao openspec show prints it all)")

	tSpecNotInDiffStatus = i18n.New("差分にないファイルです", "the file is not in the diff")
)
