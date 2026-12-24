package chromeinstall

import "github.com/amasok/yugao/internal/i18n"

// The refusals, in both languages. The paths in them have passed termsafe (shown).
var (
	tUnsupported = i18n.New("yugao chrome install が使えるのは macOS と Linux だけです", "yugao chrome install works only on macOS and Linux")
	tNoHome      = i18n.New("ホームフォルダかデータのフォルダが分かりません", "the home folder or the data folder is not known")
	tNoGit       = i18n.New("PATH に git がありません", "git is not found in PATH")
	tControl     = i18n.New("%s に改行か制御文字があるので使いません", "%s has a newline or a control character, so it is not used")
	tGitColon    = i18n.New("git のフォルダの名前に : があるので使いません: %s", "the folder of git has a : in its name, so it is not used: %s")
	tTemporary   = i18n.New("yugao が一時のフォルダにあるので使いません (go run ではなく、インストールした yugao で動かしてください): %s", "yugao is in a temporary folder, so it is not used (run an installed yugao, not go run): %s")

	tLinks      = i18n.New("シンボリックリンクが多すぎるので使いません: %s", "too many symbolic links, so it is not used: %s")
	tCannotLook = i18n.New("%s を確かめられません", "%s cannot be checked")
	tNotFile    = i18n.New("通常のファイルではないので使いません: %s", "not a regular file, so it is not used: %s")
	tOwner      = i18n.New("持ち主があなたでも root でもないので使いません: %s", "it belongs neither to you nor to root, so it is not used: %s")
	tAnyone     = i18n.New("だれでも書けるので使いません: %s", "anyone may write it, so it is not used: %s")
	tInRepo     = i18n.New("登録したリポジトリの中にあるので使いません: %s", "it is inside a registered repository, so it is not used: %s")

	tPlaceLink   = i18n.New("置く先がシンボリックリンクなので置きません: %s", "the place is a symbolic link, so nothing is put there: %s")
	tPlaceOwner  = i18n.New("置く先の持ち主があなたではないので置きません: %s", "the place is not yours, so nothing is put there: %s")
	tPlaceOthers = i18n.New("置く先にグループかほかの人が書けるので置きません: %s", "the group or others may write the place, so nothing is put there: %s")
	tPlaceForm   = i18n.New("yugao が置いた形ではないものがあるので上書きしません: %s", "something not put there by yugao is in the way, so it is not overwritten: %s")
	tWrite       = i18n.New("%s に書けませんでした", "%s could not be written")
	tRemoveForm  = i18n.New("yugao が置いた形ではないものがあるので、何も消しません (中を見て、要らなければ自分で消してください): %s", "something not put there by yugao is in the way, so nothing is removed (look at it, and remove it yourself if you do not need it): %s")
	tRemove      = i18n.New("%s を消せませんでした", "%s could not be removed")
)
