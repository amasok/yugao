package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of telling an agent in its terminal (nudge.go, nudge_view.go; #433,
// openspec/changes/archive/2026-12-26-agent-nudge design.md 6 章, design-agents.md).
var (
	// The heads of the line below: with room, with less.
	tNudgeHanded      = i18n.New("エージェントに渡しました", "handed to the agent")
	tNudgeHandedShort = i18n.New("渡しました", "handed over")
	tNudgeAsked       = i18n.New("頼みました", "asked")

	// Its middles: what became of it. %s is the screen ("claude (w3:p1)").
	tNudgeHeld       = i18n.New("待っている %s が受け取ります", "%s is waiting and takes it")
	tNudgeHeldNoName = i18n.New("待っているエージェントが受け取ります", "the agent waiting takes it")
	tNudgeSoon       = i18n.New("また待ちに来なければ %s以内に貼ります", "pasted within %s unless it waits again")
	tNudgePasted     = i18n.New("%s に貼りました。その画面で Enter を押してください", "pasted into %s; press Enter on that screen")
	tNudgeSent       = i18n.New("%s に一言を送りました", "a line was sent to %s")
	tNudgeMaybe      = i18n.New("貼れたか分かりません。%s の画面を見てください", "it may or may not be pasted; look at %s")
	tNudgeByHand     = i18n.New("%s に貼れます", "it can be pasted into %s")
	tNudgeManyTab    = i18n.New("貼っていません: 同じタブに %d 人います", "not pasted: %d agents are in this tab")
	tNudgeManyWs     = i18n.New("貼っていません: 同じ workspace に %d 人います", "not pasted: %d agents are in this workspace")
	tNudgeNobody     = i18n.New("貼っていません: 近くにエージェントがいません", "not pasted: no agent is near")
	tNudgeUnread     = i18n.New("貼っていません: 近くのエージェントのフォルダが分かりません", "not pasted: the folder of an agent near is not known")
	tNudgeNotWhole   = i18n.New("貼っていません: エージェントの一覧を全部は読めません", "not pasted: the list of agents is not whole")
	tNudgeUnpicked   = i18n.New("貼っていません: %s の外なので、貼る先を選んでください", "not pasted: outside %s, choose where to paste")
	tNudgeGone       = i18n.New("貼っていません: 選んだ相手がもういません", "not pasted: the agent chosen is gone")
	tNudgeGoneNear   = i18n.New("貼っていません: %s が別の画面に替わりました", "not pasted: %s is another screen now")
	tNudgeBlocked    = i18n.New("貼っていません: %s が確認待ち", "not pasted: %s waits for an answer")
	tNudgeWorking    = i18n.New("%s は作業中 ・ 手がすいたら貼ります", "%s is working · pasted when it is free")
	tNudgeQueued     = i18n.New("%s は前の一言をまだ受け取っていません ・ 受け取ったら貼ります", "%s has not taken the line before · pasted once it has")
	tNudgeBlockedOn  = i18n.New("%s が確認待ち ・ 答えて作業が終わったら貼ります", "%s waits for an answer · pasted once you answer and it is done")
	tNudgeTimedOut   = i18n.New("貼っていません: %d 分待っても手がすきません", "not pasted: still busy after %d minutes")
	tNudgeFull       = i18n.New("貼っていません: %s は作業中", "not pasted: %s is working")
	tNudgeFocused    = i18n.New("貼っていません: %s を開いています", "not pasted: you are on %s")
	tNudgeUnknown    = i18n.New("貼っていません: %s が確認待ちか分かりません", "not pasted: not known whether %s waits for an answer")
	tNudgeFolderOut  = i18n.New("貼っていません: %s のフォルダが外です", "not pasted: %s is in another folder")
	tNudgeShell      = i18n.New("貼っていません: %s の前面にエージェントがいません", "not pasted: no agent is in front of %s")
	tNudgeUnanswered = i18n.New("前に貼った一言がまだ受け取られていません", "the line pasted before is not taken yet")
	tNudgeNoTerminal = i18n.New("貼る端末がありません (herdr・rex の外)", "no terminal to paste into (outside herdr and rex)")
	tNudgeTwo        = i18n.New("貼っていません: herdr と rex の両方の中です。[agent] terminal を書いてください", "not pasted: inside both herdr and rex; set [agent] terminal")
	tNudgeNoPlace    = i18n.New("貼っていません: %s の中の yugao の画面が分かりません", "not pasted: yugao's own screen in %s is not known")
	tNudgeNoServer   = i18n.New("貼っていません: %s が動いていません", "not pasted: %s is not running")
	tNudgeNoProgram  = i18n.New("貼れませんでした: %s が見つかりません", "not pasted: %s is not found")
	tNudgeFailed     = i18n.New("貼れませんでした: %s", "not pasted: %s")
	tNudgeFailedBare = i18n.New("貼れませんでした", "not pasted")
	tNudgeChanged    = i18n.New("様子が変わったので貼っていません。もう一度確かめてください", "not pasted: it changed meanwhile; check it once more")
	tNudgeReceived   = i18n.New("もう受け取られています", "an agent has it already")
	tNudgeStopped    = i18n.New("待つのをやめました", "stopped waiting")

	// With "submit" nothing is put by itself: the user is told when the turn comes.
	tNudgeSoonTell      = i18n.New("また待ちに来なければ %s以内に知らせます", "you are told within %s unless it waits again")
	tNudgeCanSend       = i18n.New("%s に送れます", "it can be sent to %s")
	tNudgeWorkingTell   = i18n.New("%s は作業中 ・ 手がすいたら知らせます", "%s is working · you are told when it is free")
	tNudgeQueuedTell    = i18n.New("%s は前の一言をまだ受け取っていません ・ 受け取ったら知らせます", "%s has not taken the line before · you are told once it has")
	tNudgeBlockedOnTell = i18n.New("%s が確認待ち ・ 答えて作業が終わったら知らせます", "%s waits for an answer · you are told once you answer and it is done")

	// Its ends: what the user can do.
	tNudgeDoNow    = i18n.New("gn 今すぐ", "gn now")
	tNudgeDoNowEnd = i18n.New("gn 今すぐ・やめる", "gn now or stop")
	tNudgeDo       = i18n.New("gn", "gn")
	tNudgeDoPaste  = i18n.New("gn で貼る", "gn pastes it")
	tNudgeDoSend   = i18n.New("gn で送る", "gn sends it")
	tNudgeDoPick   = i18n.New("gn で選ぶ", "gn to choose")
	tNudgeDoRepick = i18n.New("gn で選び直す", "gn to choose again")
	tNudgeDoCheck  = i18n.New("gn で確かめる", "gn to check")
	tNudgeDoAgain  = i18n.New("gn でもう一度", "gn once more")
	tNudgeDoRetry  = i18n.New("gn でやり直す", "gn to try again")
	tNudgeAnswer   = i18n.New("答えてから gn", "answer it, then gn")
	tNudgeLook     = i18n.New("見てから gn", "look, then gn")
	tNudgeAfter    = i18n.New("終わったら gn", "gn once it is done")
	tNudgeCopy     = i18n.New("c でエージェントに貼る 1 行を写す", "c copies the line to paste")
	tNudgeCopyOv   = i18n.New("概要の c で貼る 1 行を写す", "c on the overview copies the line")

	// tNudgeOther is the head for a change that is not the one open.
	tNudgeOther = i18n.New("%s: ", "%s: ")

	// The keys' line and the lists.
	tKeyNudge      = i18n.New("gn agent に伝える", "gn tell the agent")
	tKeyNudgeShort = i18n.New("gn 伝える", "gn tell")
	tKeyCopyShort  = i18n.New("c 1 行を写す", "c copy the line")
	tHintGNudge    = i18n.New("gg 先頭  gh 移動の履歴  gt/gT 次・前のタブ  gn agent に伝える", "gg first  gh history  gt/gT next/previous tab  gn tell the agent")
	// tHelpNudge is on every screen of a change when [agent] notify is in use.
	tHelpNudge = i18n.New(" 伝える     gn agent の端末に一言を貼る ([agent] notify)。貼る先と文を見せてから",
		" Telling    gn paste a line in the agent's terminal ([agent] notify), shown first")

	// The agent tab's line.
	tNudgeRow       = i18n.New("貼る先: %s", "pastes into: %s")
	tNudgeRowPasted = i18n.New("貼りました (%s)", "pasted %s")
	tNudgeRowSent   = i18n.New("送りました (%s)", "sent %s")
	tNudgeRowOpen   = i18n.New("。まだ受け取られていません", "; not taken yet")
	tNudgeRowWait   = i18n.New("手がすいたら貼ります (あと %s)", "pasted when it is free (%s left)")
	tNudgeRowTell   = i18n.New("手がすいたら知らせます (あと %s)", "you are told when it is free (%s left)")

	// Where a screen is, and how its agent is.
	tNudgeInTab     = i18n.New("同じタブ", "this tab")
	tNudgeInWs      = i18n.New("同じ workspace", "this workspace")
	tNudgeChosen    = i18n.New("選んだ相手", "your choice")
	tNudgeIdle      = i18n.New("手すき", "free")
	tNudgeBusy      = i18n.New("作業中", "working")
	tNudgeAnswering = i18n.New("確認待ち", "waits for an answer")
	tNudgeNoState   = i18n.New("状態不明", "state not known")
	tNudgeNoAgent   = i18n.New("エージェントと分からない画面", "a screen not known to be an agent's")
	tNudgeNoAgentS  = i18n.New("(不明)", "(not known)")

	// The window to tell (gn).
	tNudgeTitle     = i18n.New("agent に伝える", "tell the agent")
	tNudgeTo        = i18n.New("貼る先", "into")
	tNudgeLine      = i18n.New("貼る文", "line")
	tNudgeWhyTab    = i18n.New("同じタブにいるので選びました", "chosen: it is in this tab")
	tNudgeWhyWs     = i18n.New("同じ workspace にいるので選びました", "chosen: it is in this workspace")
	tNudgeWhyPicked = i18n.New("あなたが選びました", "you chose it")
	tNudgeNoText    = i18n.New("指摘の中身は貼りません。エージェントが yugao から読みます", "the comments themselves are not pasted; the agent reads them from yugao")
	tNudgeNothing   = i18n.New("渡したものがありません。s で渡します", "nothing is handed over; s hands it over")
	tNudgeWaitLeft  = i18n.New("手がすいたら自動で貼ります (あと %s)", "pasted by itself when it is free (%s left)")
	tNudgeWaitStop  = i18n.New("途中で確認待ちになったら、答えて作業が終わるまで貼りません", "if it comes to wait for an answer, not until you answer and it is done")
	tNudgeTellLeft  = i18n.New("手がすいたら知らせます。自動では送りません (あと %s)", "you are told when it is free; nothing is sent by itself (%s left)")
	tNudgeTellStop  = i18n.New("途中で確認待ちになったら、答えて作業が終わってから知らせます", "if it comes to wait for an answer, once you answer and it is done")
	tNudgeUnsure1   = i18n.New("確認待ちかどうか分かりません。確認の画面なら、この文字が答えになります", "not known whether it waits for an answer: a dialog would take this text as its answer")
	tNudgeUnsure2   = i18n.New("入力欄が出ているのを見てから y を押してください。Enter は押しません", "press y once you see its input box; Enter is not pressed")
	tNudgeReading   = i18n.New("様子を読んでいます…", "reading how it is…")
	tNudgePutting   = i18n.New("貼っています…", "pasting…")
	tNudgeLow       = i18n.New("画面が低くて全部は出せません。高くすると y で貼れます", "the screen is too low to show it all; make it taller and y pastes")
	tNudgeLowSend   = i18n.New("画面が低くて全部は出せません。高くすると y で送れます", "the screen is too low to show it all; make it taller and y sends")
	tNudgeBefore    = i18n.New("前の画面 (%s) に貼った文は残っています", "the line pasted on the screen before (%s) is still there")

	tNudgeKeyYes    = i18n.New("y 貼る", "y paste")
	tNudgeKeyNow    = i18n.New("y 今すぐ貼る", "y paste now")
	tNudgeKeyEnter  = i18n.New("y 貼って Enter を押す", "y paste and press Enter")
	tNudgeKeyStop   = i18n.New("n 待つのをやめる", "n stop waiting")
	tNudgeKeyOther  = i18n.New("t 別の相手を選ぶ", "t choose another")
	tNudgeKeyForget = i18n.New("x 選んだ相手を忘れる", "x forget the choice")
	tNudgeKeyClose  = i18n.New("esc 閉じる", "esc close")
	tNudgeKeyReread = i18n.New("ctrl+r 読み直す", "ctrl+r read again")
	// tNudgeKeySend is tNudgeKeyEnter where the line has no room for it.
	tNudgeKeySend = i18n.New("y 貼って送る", "y paste and send")
	// The keys' first line goes by [agent] notify; the page of the keys has both.
	tNudgeHelpPut  = i18n.New(" 伝える     y 貼る", " Telling    y paste")
	tNudgeHelpSend = i18n.New(" 伝える     y 貼って Enter を押す ([agent] notify が submit のとき)",
		" Telling    y paste and press Enter ([agent] notify is submit)")
	tNudgeHelp = i18n.New("            t 別の相手を選ぶ  x 選んだ相手を忘れる  n 待つのをやめる  ctrl+r 読み直す  esc 閉じる",
		"            t choose another  x forget the choice  n stop waiting  ctrl+r read again  esc close")

	// The window to choose.
	tNudgePickTitle  = i18n.New("貼る先を選ぶ ・ この変更 (%s) だけで使います", "choose where to paste · for this change (%s) only")
	tNudgePickOut    = i18n.New("yugao が %s の外で動いているので、1 人でも選びます。次からは自動で貼ります", "yugao runs outside %s, so you choose even one; from then on it pastes by itself")
	tNudgePickOutBy  = i18n.New("yugao が %s の外で動いているので、1 人でも選びます。次からは選んだ相手に gn で送れます", "yugao runs outside %s, so you choose even one; from then on gn sends to the one chosen")
	tNudgePickGone   = i18n.New("選んであった %s は、もう同じエージェントではありません", "%s, chosen before, is not the same agent any more")
	tNudgeHeadTab    = i18n.New("このタブ", "this tab")
	tNudgeHeadWs     = i18n.New("この workspace のほかのタブ", "other tabs of this workspace")
	tNudgeHeadFar    = i18n.New("ほかの workspace", "other workspaces")
	tNudgeHeadTree   = i18n.New("この変更のフォルダ", "this change's folder")
	tNudgeHeadRepo   = i18n.New("同じリポジトリ", "the same repository")
	tNudgeHeadElse   = i18n.New("ほか", "others")
	tNudgeGot        = i18n.New("前に受け取った", "took it before")
	tNudgeGotNote    = i18n.New("エージェントの申告です。名前と題を見て選んでください", "by the agent's own word: go by the name and the title")
	tNudgePickedFor  = i18n.New("選んだ変更: %s", "chosen for: %s")
	tNudgePickedMore = i18n.New("選んだ変更: %s ほか %d", "chosen for: %s and %d more")
	tNudgeMore       = i18n.New("ほか %d (a で出す)", "%d more (a shows them)")
	tNudgeMoreNoA    = i18n.New("エージェントと分からない画面 %d (a で出す)", "%d screens not known to be an agent's (a shows them)")
	tNudgeNoPanes    = i18n.New("エージェントの画面がありません", "no agent's screen")
	tNudgePartList   = i18n.New("一覧を全部は読めませんでした。ほかにもあるかもしれません", "the list is not whole: there may be more")
	tNudgeNoPick     = i18n.New("その画面は選べません。読み直しました", "that screen cannot be chosen; read again")
	tNudgeKeyMove    = i18n.New("j/k 動く", "j/k move")
	tNudgeKeyPick    = i18n.New("enter 選ぶ", "enter choose")
	tNudgeKeyWide    = i18n.New("a ほかの画面も", "a other screens too")
	tNudgeKeyCancel  = i18n.New("esc やめる", "esc cancel")
	tNudgePickHelp   = i18n.New(" 貼る先     j/k 動く  enter 選ぶ (まだ貼りません)  a ほかの画面も  ctrl+r 読み直す  esc やめる",
		" Where to   j/k move  enter choose (nothing is pasted)  a other screens too  ctrl+r read again  esc cancel")
)
