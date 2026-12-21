package app

import "github.com/amasok/yugao/internal/i18n"

// The texts of an agent's groups of approvals (#213, openspec/changes/archive/2026-12-19-approval-groups).
var (
	tGroupItemClosed = i18n.New("%d 件目 (%s) の画面が開きません: %w", "item %d (%s): its screen does not open: %w")
	tGroupItemAt     = i18n.New("%w (%d 件目)", "%w (item %d)")
	tGroupNoItem     = i18n.New("組に %d 件目はありません", "the group has no item %d")
	tGroupNotFound   = i18n.New("組がありません", "there is no such group")
	tGroupNext       = i18n.New(
		"人が TUI のダッシュボードか yugao web で組を見て承認します。open_in_tui を web: true で呼ぶと web に開けます。状態は get_approval で読めます。",
		"The user sees the group in the TUI's dashboard or in yugao web and approves it. open_in_tui with web: true opens it in the browser; get_approval reads its state.")
	tGroupLabelHeld = i18n.New("group %s の件が変わったか開かないので、一緒の件も入れません", "an item of group %s changed or does not open: the items with it are left out too")
)

// ErrGroupNotFound is a group that is not there (or whose row is not of its form).
var ErrGroupNotFound = i18n.Errorf(tGroupNotFound)
