package privfile

import "github.com/amasok/yugao/internal/i18n"

// The errors of the shared folder in both languages (Issue #46). The folder's name and the
// advice are the caller's (Called).
var (
	tNotFound     = i18n.New("%s %s が見つかりません: %w", "%s %s is not found: %w")
	tNotDir       = i18n.New("%s %s はフォルダではありません", "%s %s is not a folder")
	tRoot         = i18n.New("%sに / は使えません。%s", "%s cannot be /. %s")
	tHome         = i18n.New("%sに、ホームフォルダとその上のフォルダは使えません。%s", "%s cannot be the home folder or a folder above it. %s")
	tOwn          = i18n.New("%sに、yugao の設定・データのフォルダ (%s) は使えません", "%s cannot be in yugao's settings or data folder (%s)")
	tHidden       = i18n.New("%sに、. で始まるフォルダ (ほかの道具の設定のフォルダなど) とその中は使えません。%s", "%s cannot be a folder starting with . (such as another tool's settings folder) or in one. %s")
	tLibrary      = i18n.New("%sに、~/Library とその中 (アプリの設定とデータ) は使えません。%s", "%s cannot be ~/Library or in it (the apps' settings and data). %s")
	tOwner        = i18n.New("%s %s: %w", "%s %s: %w")
	tGit          = i18n.New("%sに .git があります (リポジトリの根のようです)。中のファイルを書き換えないよう、%s", "%s has .git in it (it looks like the root of a repository). Not to rewrite the files in it, %s")
	tMoved        = i18n.New("フォルダが、確かめたときのものではありません (動かされたか、置き換えられました)", "the folder is not the one checked (it was moved or replaced)")
	tOwnerUnknown = i18n.New("持ち主が分かりません", "the owner is not known")
	tNotMine      = i18n.New("自分のフォルダではありません", "not a folder of the user's")
	tWritable     = i18n.New("ほかの人も書けるフォルダです (chmod go-w で外してください)", "others can write the folder (remove that with chmod go-w)")
	tUnsupported  = i18n.New("この OS では使えません", "cannot be used on this OS")
)
