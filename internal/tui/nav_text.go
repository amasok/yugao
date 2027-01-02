package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the history (nav.go, history.go) and of the keys that move (motion.go).
var (
	tNavGone   = i18n.New("この変更はもう開けません", "this change cannot be opened any more")
	tNavFirst  = i18n.New("これより前の場所はありません", "there is no place before this one")
	tNavLatest = i18n.New("これより先の場所はありません", "there is no place after this one")

	tPlaceList     = i18n.New("一覧", "list")
	tPlaceDash     = i18n.New("ダッシュボード", "dashboard")
	tPlaceOverview = i18n.New("概要", "overview")
	tPlaceThreads  = i18n.New("コメント", "comments")
	tPlaceThread   = i18n.New("スレッド", "thread")
	tPlaceDiff     = i18n.New("差分", "diff")
	tPlaceBody     = i18n.New("題と本文", "title and body")
	tPlacePreview  = i18n.New("プレビュー", "preview")
	tPlaceSend     = i18n.New("送るもの", "to send")

	tHistoryTitle = i18n.New("移動の履歴 (%d)", "history (%d)")
	tHistoryKeys  = i18n.New("enter 移る", "enter go")
	tHistoryHelp  = i18n.New(" 移動の履歴 j/k 動く  enter その場所へ  ● 今の場所  灰色はもう開けない変更",
		" history   j/k move  enter go there  ● the place on show  grey: a change that cannot be opened any more")
	tHistoryEmpty = i18n.New(" まだ移動していません", " no moves yet")
	tHistoryGone  = i18n.New("  (もう開けません)", "  (cannot be opened any more)")

	tHintG       = i18n.New("gg 先頭  gh 移動の履歴  gt/gT 次・前のタブ", "gg first  gh history  gt/gT next/previous tab")
	tHintBracket = i18n.New("]u 次の新しい返事  ]r 次の自分の返事待ち  ]p 次の提案", "]u next new reply  ]r next awaiting you  ]p next proposal")
	tHintBack    = i18n.New("[u 前の新しい返事  [r 前の自分の返事待ち  [p 前の提案", "[u previous new reply  [r previous awaiting you  [p previous proposal")
	// The same on the diff: ]v first, all in 80 cells.
	tHintBracketDiff = i18n.New("]v 次の見ていないファイル  ]u 新しい返事  ]r 自分の返事待ち  ]p 提案", "]v next file not seen  ]u new reply  ]r awaiting you  ]p proposal")
	tHintBackDiff    = i18n.New("[v 前の見ていないファイル  [u 新しい返事  [r 自分の返事待ち  [p 提案", "[v previous file not seen  [u new reply  [r awaiting you  [p proposal")
	tHintCtrlW       = i18n.New("ctrl+w h ファイルの木へ  ctrl+w l 差分へ", "ctrl+w h to the file tree  ctrl+w l to the diff")
	// The same with the diff side by side.
	tHintCtrlWSides = i18n.New("ctrl+w h 左へ (後 → 前 → 木)  ctrl+w l 右へ (木 → 前 → 後)", "ctrl+w h left (after, before, tree)  ctrl+w l right (tree, before, after)")
	tHintColon      = i18n.New("  (enter で差分のその行へ・esc でやめる)", "  (enter goes to the diff's line, esc stops)")

	tErrLinkUnverified = i18n.New("どの PR の変更かを確かめられません。概要の B でつなぎ直してください", "cannot tell which PR this change belongs to; connect it again with B on the overview")
	tErrLinkAwaiting   = i18n.New("取り込みの承認待ちです。概要の B か yugao web で承認してください", "connecting the PR awaits approval; approve it with B on the overview or in yugao web")
	tErrLinkHeadLinked = i18n.New("この head は PR とつながっています。つなぎ直すのは概要の B です", "this head is connected to a PR; connect it again with B on the overview")

	tLineNone = i18n.New("このファイルの差分には右の行がありません", "this file's diff has no line on the right")
	tLineNear = i18n.New("%d 行は差分にないので、近い %d 行にしました", "line %d is not in the diff: on the nearest, line %d")
)
