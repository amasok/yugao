package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the comments' tab (comments.go) and of the thread opened (response.go,
// openspec/changes/archive/2026-12-17-tui-redesign design-review.md 4・5 章).
var (
	tComTitle      = i18n.New("スレッド (%d)", "Threads (%d)")
	tComTitleBare  = i18n.New("スレッド", "Threads")
	tComFilter     = i18n.New("絞る", "Filter")
	tComAll        = i18n.New("全部 %d", "all %d")
	tComSortState  = i18n.New("s 並び: 状態ごと", "s order: by state")
	tComSortTime   = i18n.New("s 並び: 時刻の順", "s order: by time")
	tComNoThreads  = i18n.New(" コメントはありません (差分の行で c、全体には C でコメントできます)", " no comments (c on a line of the diff, C for the whole change)")
	tComMovedWhole = i18n.New("全体のコメントは C です", "C comments on the whole change")
	tComNoneFilter = i18n.New(" この札のスレッドはありません (F で外す)", " no thread has this mark (F takes the filter off)")
	tComNoLine     = i18n.New("行に付かないコメント", "Comments on no line")
	tComRest       = i18n.New("そのほか", "Others")
	tComSelected   = i18n.New("選んでいるスレッド", "The thread selected")
	tComPeople     = i18n.New("この PR の人", "People on this PR")
	tComCount      = i18n.NewN("%d 件", "%d comment", "%d comments")
	// The items of the keys' line (openspec key-hints design-screens.md 1.5).
	tKeyOpenThread = i18n.New("enter 開く", "enter open")
	tKeyReplyIt    = i18n.New("r 返事", "r reply")
	tKeyResolveIt  = i18n.New("X 解決", "X resolve")
	tKeyToDiff     = i18n.New("d 差分へ", "d to the diff")
	tKeyFilter     = i18n.New("f 絞る", "f filter")
	tKeyUnfilter   = i18n.New("F 絞りを外す", "F clear the filter")
	tComHelp       = i18n.New(" コメント   enter 開く  n/p 次・前のコメント (長いコメントは半画面ずつ送る)  d 差分のその行へ  r 返事  X 解決にする  C 全体のコメント  f 状態の札で絞る  F 外す  s 状態ごと / 時刻の順\n"+
		"            m 整形 / 生  印: ●新しい返事  !自分の返事待ち  …相手の返事待ち  ✓解決  +修正が入った",
		" Comments   enter open  n/p next/previous comment (a long one half a screen at a time)  d to its line in the diff  r reply  X resolve  C whole comment  f filter by a mark  F clear  s by state / by time\n"+
			"            m drawn / raw  Marks: ●new reply  !awaiting you  …awaiting them  ✓resolved  +fixed")
	tComFiltered    = i18n.New("絞り込み: %s", "filter: %s")
	tComUnfiltered  = i18n.New("絞り込みを外しました", "the filter is off")
	tComNoNext      = i18n.New("この先にはありません", "none further")
	tComNoLineDiff  = i18n.New("このスレッドは行に付いていません", "this thread is on no line")
	tComReplyTitle  = i18n.New("返信 (%s)", "reply (%s)")
	tComNoDraftHere = i18n.New("下書きだけのスレッドは、渡してから解決できます", "a thread of drafts only is resolved after it is handed")

	// The marks' names, in review.StatusMarks' order.
	tMarkNew       = i18n.New("●新しい返事", "●new reply")
	tMarkUnreplied = i18n.New("!自分の返事待ち", "!awaiting you")
	tMarkWaiting   = i18n.New("…相手の返事待ち", "…awaiting them")
	tMarkFixed     = i18n.New("+修正", "+fixed")
	tMarkResolved  = i18n.New("✓解決", "✓resolved")
	tMarkOthers    = i18n.New("ほかの人", "others'")

	// The thread opened (response.go).
	tFixPaneTouched  = i18n.New("修正 [この行を変えたコミット] / コメントから今  v", "Fix [commit that changed it] / since comment  v")
	tFixPaneSince    = i18n.New("修正 この行を変えたコミット / [コメントから今]  v", "Fix commit that changed it / [since comment]  v")
	tFixNoTouched    = i18n.New("   (この行を変えたコミットはありません。v でコメントのときから今まで)", "   (no commit changed these lines; v shows what changed since the comment)")
	tFixTouchedAfter = i18n.NewN("   あとのコミット %d 個のうち、この行を変えたいちばん新しいもの", "   the newest of the %d commit after it that changed these lines", "   the newest of the %d commits after it that changed these lines")
	tFixMore         = i18n.New("   … (64 KiB まで。F で全部)", "   … (up to 64 KiB; F shows it all)")
	tFixLoading      = i18n.New("   読み込み中…", "   reading…")
	tBodyCut         = i18n.New("   … (64 KiB で切りました。続きは o でブラウザで)", "   … (cut at 64 KiB; o shows the rest in the browser)")
	tSeenBefore      = i18n.New("前に見た: %s", "seen last: %s")
)
