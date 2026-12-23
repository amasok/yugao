package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of the title and body's screen (bodyview.go; #253, openspec/changes/archive/2026-12-23-body-threads
// design-screens.md 1〜3 章) and of where its threads are.
var (
	tBodyAfterPR    = i18n.New("PR のあと", "after the PR")
	tBodyOfEdit     = i18n.New("書き換えの案", "the proposed rewrite")
	tBodyOfGitHub   = i18n.New("GitHub の本文", "GitHub's body")
	tBodyUnresolved = i18n.New("スレッド 未解決 %d", "threads: %d unresolved")
	// tBodyUnresolvedProp is tBodyUnresolved with the proposals waiting (the agent's mark, n).
	tBodyUnresolvedProp = i18n.New("スレッド 未解決 %d (%s 案 %d)", "threads: %d unresolved (%s proposals %d)")

	tBodyTitleLabel = i18n.New("題", "Title")
	tBodyRaw        = i18n.New("本文 (原文)", "Body (raw)")
	tBodyEmpty      = i18n.New("(本文はありません)", "(no body)")
	// tBodyWas heads the text a thread was made on, once rewritten.
	tBodyWas = i18n.New("元の行: %s", "was: %s")

	// Where a thread is, in the lists and the headings.
	tBodyAtTitle   = i18n.New("題", "title")
	tBodyAtBody    = i18n.New("本文", "body")
	tBodyAtLine    = i18n.New("本文 %d 行目", "body line %d")
	tBodyAtLines   = i18n.New("本文 %d〜%d 行目", "body lines %d-%d")
	tBodyAtChanged = i18n.New("書き換わった行", "rewritten line")

	tBodyPutTitle = i18n.New("題に付けます", "on the title")
	tBodyPutLine  = i18n.New("本文の %d 行目に付けます", "on line %d of the body")
	tBodyPutLines = i18n.New("本文の %d〜%d 行目に付けます", "on lines %d-%d of the body")

	tBodyKeyLine  = i18n.New("c この行に書く", "c write on this line")
	tBodyKeyTitle = i18n.New("c 題に書く", "c write on the title")
	tBodyKeyRange = i18n.New("c 範囲に書く", "c write on it")
	tBodyKeyNext  = i18n.New("} 次のスレッド", "} next thread")
	tBodyKeyOpen  = i18n.New("d 題と本文へ", "d title and body")

	tBodyOnLine       = i18n.New("行の上で押します", "press it on a line")
	tBodyVOnLine      = i18n.New("範囲は本文の行の上で選びます", "a range starts on a line of the body")
	tBodyRangeStarted = i18n.New("範囲: j/k で広げて c で書く。esc でやめる", "range: j/k widens it, c writes on it; esc cancels")
	tBodyRangeDropped = i18n.New("題か本文が変わったので、範囲をやめました", "the title or the body changed, so the range was dropped")
	// tBodyLineRewritten: the line the cursor was on is rewritten, so c would write on another.
	tBodyLineRewritten = i18n.New("カーソルの行が書き換わりました", "the line the cursor was on was rewritten")
	tBodyRawOnly       = i18n.New("この画面は原文だけです", "this screen shows the raw text only")
	// tBodyFromE: c on the overview of a published change with no line to paste.
	tBodyFromE = i18n.New("題と本文は E で開いてから c です", "the title and body: open them with E, then c")

	// The overview's (design-screens.md 3 章): c in the heading of the description, and the
	// line of the threads not resolved.
	tOvDraftShort  = i18n.New("説明 (下書き)", "Description (draft)")
	tOvWriteHint   = i18n.New(" ・ c で書く", " - c to write on it")
	tOvBodyThreads = i18n.New("  スレッド 未解決 %d", "  threads: %d unresolved")
	// tOvBodyThreadsProp is tOvBodyThreads with the proposals waiting.
	tOvBodyThreadsProp = i18n.New("  スレッド 未解決 %d (%s 案が受け入れ待ち %d)", "  threads: %d unresolved (%s proposals waiting %d)")

	tBodyHelp = i18n.New(" 題と本文   c その行 (題の上なら題) に agent と話すスレッドを立てる  V 範囲 (本文の中だけ)  esc 範囲をやめる・元の画面へ\n"+
		"            スレッドの上  r 書く (agent との会話。i も同じ)  X 解決 / 開き直す  z 畳む / 開く  enter スレッドの画面\n"+
		"            書き換え案の上  a 受け入れる (全部が見えていなければ、まず開く)  e 直して受け入れる  x 案を捨てる\n"+
		"            }/{ 次・前のスレッド  Z 全部を畳む / 開く (1 つでも開いていれば畳む)\n"+
		"            この画面は原文だけを出す (m は効かない)。書いたことは GitHub に送らない",
		" Title/body c start a thread with the agent on the line (or the title)  V range (body only)  esc drop range / back\n"+
			"            On a thread: r, i write (to the agent)  X resolve / reopen  z fold / open  enter its screen\n"+
			"            On a rewrite: a accept (opened first if not all shown)  e edit and accept  x throw away\n"+
			"            }/{ next / previous thread  Z fold/open all (folds if any is open)\n"+
			"            The raw text only (no m). What is written is never sent to GitHub")
)
