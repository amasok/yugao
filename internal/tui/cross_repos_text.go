package tui

import "github.com/amasok/yugao/internal/i18n"

// The texts of screen 1, the screen to choose a repository, and of the pages around it
// (openspec/changes/archive/2026-12-15-cross-repo-first design.md 2 章).

var (
	// The heading and the sums on its right (design.md 2.1).
	tReposTitle   = i18n.NewN("yugao ─ リポジトリの管理 (登録 %d)", "yugao ─ repositories (%d registered)", "yugao ─ repositories (%d registered)")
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
		"enter 開く  / 名前で絞る  a 登録  x 外す  p・P PR 予定の場所  W Web の鍵  g GitHub  esc ダッシュボード  ? ヘルプ  q 終わる",
		"enter open  / filter by name  a register  x unregister  p/P planned place  W web keys  g GitHub  esc dashboard  ? help  q quit")
	tReposHelpTitle = i18n.New("yugao ─ キー (リポジトリの管理)", "yugao ─ keys (repositories)")
	tReposHelp1     = i18n.New(" リポジトリの管理  j/k 動く  ctrl+f/ctrl+b 1 画面  ctrl+d/ctrl+u 半画面  home・G 初め・終わり",
		" Repositories  j/k move  ctrl+f/ctrl+b a screen  ctrl+d/ctrl+u half a screen  home/G first/last")
	tReposHelp2 = i18n.New("             enter そのリポジトリの画面を開く (データなし・手元にない・版が違うときは、先に確かめる。畳んだ行では、畳んだリポジトリを出す)",
		"             enter open the repository's screen (with no data, not here or another version, asked first; on the folded line, show the folded ones)")
	tReposHelpDash = i18n.New("             esc・d・R ダッシュボードに戻る (レビュー待ち・自分の PR・ローカルの変更を 1 つの表で)",
		"             esc/d/R back to the dashboard (to review, my PRs and local changes in one table)")
	tReposHelp3 = i18n.New("             / 名前と owner/name で絞る (esc で外す)  a 登録  x 行の登録を外す (データは消えません)",
		"             / filter by name and owner/name (esc clears)  a register  x unregister the row (its data stays)")
	tReposHelp4 = i18n.New("             p 行のリポジトリの PR 予定の場所  P PR 予定の場所の既定",
		"             p the row's planned place  P the default planned place")
	tReposHelp5 = i18n.New("             g GitHub から読み直す (60 秒に 1 回)  ctrl+r 読み直す  W Web の承認の鍵  q 終わる",
		"             g read GitHub again (once in 60 seconds)  ctrl+r read again  W the browser approvals' keys  q quit")
	tReposHelp6 = i18n.New(" 行はやることのある順です。並べ直すのは、開いたとき・戻ったとき・ctrl+r・g のあとだけです。",
		" Rows are in the order of what there is to do; they are sorted again only on opening, coming back, ctrl+r and after g.")
	tReposHelp = []i18n.Text{tReposHelp1, tReposHelp2, tReposHelpDash, tReposHelp3, tReposHelp4, tReposHelp5, tReposHelp6}

	// The keys of the summary and of screen 2 for now (tasks 2.3).
	tAllKeys = i18n.New(
		"enter 入る/畳む  z・Z 畳む  r リポジトリ  u 作者  / 絞り込み  g GitHub  esc 戻る  ? ヘルプ  q 終わる",
		"enter open/fold  z/Z fold  r repository  u author  / filter  g GitHub  esc back  ? help  q quit")
	tAllHelpBack = i18n.New(" 絞り込みが無いときの esc で、リポジトリを選ぶ画面に戻ります。",
		" esc with no filter goes back to the repositories.")

	// Screen 2, one repository's pull requests and changes (design.md 3 章).
	tRepoTitle   = i18n.New("yugao › %s", "yugao › %s")
	tRepoTitleGH = i18n.New("yugao › %s (%s)", "yugao › %s (%s)")
	tRepoGHAgo   = i18n.New("GitHub %s", "GitHub %s")
	tRepoKeys    = i18n.New(
		"enter 開く  z 畳む  u 作者  / 絞り込み  g GitHub  p PR 予定の場所  x 登録を外す  esc リポジトリ  ? ヘルプ  q 終わる",
		"enter open  z fold  u author  / filter  g GitHub  p planned place  x unregister  esc repositories  ? help  q quit")
	tRepoHelpTitle = i18n.New("yugao ─ キー (PR と変更の画面)", "yugao ─ keys (pull requests and changes)")
	tRepoHelp1     = i18n.New(" PR と変更の画面  j/k 動く  ctrl+f/ctrl+b 1 画面  ctrl+d/ctrl+u 半画面  home・G 初め・終わり",
		" One repository  j/k move  ctrl+f/ctrl+b a screen  ctrl+d/ctrl+u half a screen  home/G first/last")
	tRepoHelp2 = i18n.New("             enter 開く (変更の行は概要、状態の行は確かめ、ほかの人の PR と PR 予定と自分の PR はレビューを始める、最後の行はすべての変更の一覧)",
		"             enter open (a change: its overview; the state row: its check; another's PR, a planned branch, your PR: start the review; the last row: the list of every change)")
	tRepoHelp3 = i18n.New("             u 行の作者で絞る・戻す (自分の行は「自分」)  /@login 作者の login の始まり  esc 絞り込みを外す・リポジトリを選ぶ画面に戻る",
		"             u filter by the row's author/undo (your rows: you)  /@login the start of the author's login  esc clear the filters, or back to the repositories")
	tRepoHelp4 = i18n.New("             p このリポジトリの PR 予定の場所  x このリポジトリの登録を外す (データは消えません)",
		"             p this repository's planned place  x unregister this repository (its data stays)")
	tRepoHelp5 = i18n.New("             g GitHub から読み直す (60 秒に 1 回)  ctrl+r 読み直す  W Web の承認の鍵  q 終わる",
		"             g read GitHub again (once in 60 seconds)  ctrl+r read again  W the browser approvals' keys  q quit")
	tRepoHelp6 = i18n.New(" 登録 (a)・PR 予定の場所の既定 (P) は、リポジトリを選ぶ画面で。リポジトリで絞るのは v のまとめの画面で。",
		" Register (a) and the default planned place (P) on the repositories' screen; filtering by repository on the summary (v).")
	tRepoHelp = []i18n.Text{tRepoHelp1, tCrossHelpFold, tRepoHelp2, tRepoHelp3, tRepoHelp4, tRepoHelp5, tRepoHelp6}
	// tRepoNoR is r on screen 2 (tasks 2.3).
	tRepoNoR = i18n.New("この画面は 1 つのリポジトリです。r は v のまとめの画面で使えます", "This screen is one repository; r works on the summary (v)")
	// tRepoUseScreen1 is a and P on screen 2.
	tRepoUseScreen1 = i18n.New("リポジトリを選ぶ画面 (esc) で押してください", "Press it on the repositories' screen (esc)")
	// The state row (design.md 3.2).
	tStateNoData     = i18n.New("データなし ─ enter で yugao のデータを作って開く (.git/yugao を作ります)", "no data ─ enter makes yugao's data and opens it (makes .git/yugao)")
	tStateMissing    = i18n.New("手元にありません ─ enter で取ってくる", "not here ─ enter fetches it")
	tStateOlder      = i18n.New("版が違います (古い yugao のデータ) ─ enter で移す", "another version (data of an older yugao) ─ enter migrates it")
	tStateNewer      = i18n.New("版が違います (新しい yugao のデータ)", "another version (data of a newer yugao)")
	tStateUnreadable = i18n.New("読めません", "unreadable")
	tMigStayTitle    = i18n.New("%s の store を新しい版に移します", "Migrate the store of %s to the new version")
	tMigStayKeys     = i18n.New("y 移す   n・esc やめる", "y migrate   n/esc cancel")
	tRepoMigrated    = i18n.New("%s を移しました", "%s was migrated")
	// The last row (design.md 3.1).
	tRepoAll     = i18n.New("すべての変更 (閉じたものも・N・O) を開く", "open every change (closed ones too, N, O)")
	tRepoAllMore = i18n.New("  ほか %s 件", "  %s more")
	// Other people's pull requests under review that GitHub's list does not have (3.1).
	tTheirsNewPush   = i18n.New("新しい push", "new push")
	tTheirsNotListed = i18n.New("(GitHub の一覧にありません)", "(not in GitHub's list)")
	tTheirsUnread    = i18n.New("(GitHub を読めていません)", "(GitHub not read)")
	// tRepoGone is screen 2 of a repository no longer registered.
	tRepoGone = i18n.New("%s の登録がなくなったので、リポジトリを選ぶ画面に戻りました", "%s is no longer registered: back to the repositories")
)
