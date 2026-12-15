package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of screen 1, the screen to choose a repository, and of the pages around it
// (openspec/changes/cross-repo-first design.md 2 章).

var (
	// The heading and the sums on its right (design.md 2.1).
	tReposTitle   = i18n.NewN("yugao ─ リポジトリ (登録 %d)", "yugao ─ repositories (%d registered)", "yugao ─ repositories (%d registered)")
	tReposSumYou  = i18n.New("あなたの番 %s", "your turn %s")
	tReposSumAsks = i18n.New("依頼 %s", "asked %s")
	tReposSumAns  = i18n.New("返事あり %s", "answered %s")
	tReposGHBusy  = i18n.New("GitHub を読んでいます…", "reading GitHub…")
	tReposGHErr   = i18n.New("GitHub から読めません: %s", "cannot read GitHub: %s")
	// tReposGHUnread is GitHub not read yet (g reads it).
	tReposGHUnread  = i18n.New("GitHub はまだ読んでいません (g で読みます)", "GitHub not read yet (g reads it)")
	tReposSyncing   = i18n.New("  取り込み中 (%d/%d)", "  syncing (%d/%d)")
	tReposRereading = i18n.New("読み直しています", "Reading again")

	// The counts of a row (design.md 2.1).
	tRowFailed   = i18n.New("✗ 失敗 %s", "✗ failed %s")
	tRowHeld     = i18n.New("⏸ 保留 %s", "⏸ held %s")
	tRowSending  = i18n.New("⇡ 送り出し中 %s", "⇡ sending %s")
	tRowUser     = i18n.New("● %s", "● %s")
	tRowAwaiting = i18n.New("返事がまだ %s", "awaiting %s")
	tRowAgent    = i18n.New("◆ %s", "◆ %s")
	tRowPRClosed = i18n.New("✗ PR 閉じた %s", "✗ PR closed %s")
	tRowAsks     = i18n.New("依頼 %s", "asked %s")
	tRowAsksYou  = i18n.New("依頼 %s (あなた %s)", "asked %s (you %s)")
	tRowAsksUnk  = i18n.New("依頼 ?", "asked ?")
	tRowAnswered = i18n.New("返事あり %s", "answered %s")
	tRowNewPush  = i18n.New("新しい push %s", "new push %s")
	tRowMine     = i18n.New("自分の PR %s", "my PRs %s")
	tRowPlanned  = i18n.New("予定 %s", "planned %s")
	tRowNoChange = i18n.New("変更なし", "no changes")
	tRowLoading  = i18n.New("読んでいます…", "reading…")
	// tRowFolded is the line the repositories with nothing to do are folded into.
	tRowFolded = i18n.NewN("… (%d 件は、やることがありません)", "… (%d more with nothing to do)", "… (%d more with nothing to do)")
	tReposNone = i18n.New(" 絞り込みに合うリポジトリはありません (esc で戻す)", " No repository matches the filter (esc to clear)")

	// The keys and the help of screen 1 (design.md 2.1).
	tReposKeys = i18n.New(
		"enter 開く  v まとめて見る  / 名前で絞る  a 登録  x 外す  p・P PR 予定の場所  g GitHub  ? ヘルプ  q 終わる",
		"enter open  v see all  / filter by name  a register  x unregister  p/P planned place  g GitHub  ? help  q quit")
	tReposHelpTitle = i18n.New("yugao ─ キー (リポジトリを選ぶ画面)", "yugao ─ keys (choose a repository)")
	tReposHelp1     = i18n.New(" リポジトリを選ぶ画面  j/k 動く  ctrl+f/ctrl+b 1 画面  ctrl+d/ctrl+u 半画面  home・G 初め・終わり",
		" Repositories  j/k move  ctrl+f/ctrl+b a screen  ctrl+d/ctrl+u half a screen  home/G first/last")
	tReposHelp2 = i18n.New("             enter そのリポジトリを開く (畳んだ行では、畳んだリポジトリを出す)  v まとめの画面 (全部のリポジトリを 1 つの一覧で)",
		"             enter open the repository (on the folded line, show the folded ones)  v the summary (every repository in one list)")
	tReposHelp3 = i18n.New("             / 名前と owner/name で絞る (esc で外す)  a 登録  x 行の登録を外す (データは消えません)",
		"             / filter by name and owner/name (esc clears)  a register  x unregister the row (its data stays)")
	tReposHelp4 = i18n.New("             p 行のリポジトリの PR 予定の場所  P PR 予定の場所の既定",
		"             p the row's planned place  P the default planned place")
	tReposHelp5 = i18n.New("             g GitHub から読み直す (60 秒に 1 回)  ctrl+r 読み直す  W Web の承認の鍵  q 終わる",
		"             g read GitHub again (once in 60 seconds)  ctrl+r read again  W the browser approvals' keys  q quit")
	tReposHelp6 = i18n.New(" 行はやることのある順です。並べ直すのは、開いたとき・戻ったとき・ctrl+r・g のあとだけです。",
		" Rows are in the order of what there is to do; they are sorted again only on opening, coming back, ctrl+r and after g.")
	tReposHelp = []i18n.Text{tReposHelp1, tReposHelp2, tReposHelp3, tReposHelp4, tReposHelp5, tReposHelp6}

	// The keys of the summary and of screen 2 for now (tasks 2.3).
	tAllKeys = i18n.New(
		"enter 入る/畳む  z・Z 畳む  r リポジトリ  u 作者  / 絞り込み  g GitHub  esc 戻る  ? ヘルプ  q 終わる",
		"enter open/fold  z/Z fold  r repository  u author  / filter  g GitHub  esc back  ? help  q quit")
	tRepoKeys = i18n.New(
		"enter 入る/畳む  z・Z 畳む  u 作者  / 絞り込み  g GitHub  esc 戻る  ? ヘルプ  q 終わる",
		"enter open/fold  z/Z fold  u author  / filter  g GitHub  esc back  ? help  q quit")
	tAllHelpBack = i18n.New(" 絞り込みが無いときの esc で、リポジトリを選ぶ画面に戻ります。",
		" esc with no filter goes back to the repositories.")
	tRepoHelpBack = i18n.New(" esc で、リポジトリを選ぶ画面に戻ります。",
		" esc goes back to the repositories.")
	// tRepoNoR is r on screen 2 (tasks 2.3).
	tRepoNoR = i18n.New("この画面は 1 つのリポジトリです。r は v のまとめの画面で使えます", "This screen is one repository; r works on the summary (v)")
	// tRepoGone is screen 2 of a repository no longer registered.
	tRepoGone = i18n.New("%s の登録がなくなったので、リポジトリを選ぶ画面に戻りました", "%s is no longer registered: back to the repositories")
)
