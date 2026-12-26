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
	// The items of its keys' line (openspec key-hints design-screens.md 2.2).
	tReposKeyFilter = i18n.New("/ 名前で絞る", "/ filter")
	tReposKeyAdd    = i18n.New("a 登録", "a register")
	tReposKeyDrop   = i18n.New("x 外す", "x unregister")
	tReposKeyPlace  = i18n.New("p PR 予定の場所", "p planned place")
	tKeyClearIt     = i18n.New("esc 消す", "esc clear")
	tReposHelpTitle = i18n.New("yugao ─ キー (リポジトリの管理)", "yugao ─ keys (repositories)")
	tReposHelp1     = i18n.New(" リポジトリの管理", " Repositories")
	tReposHelp2     = i18n.New("             enter そのリポジトリの画面を開く (データなし・手元にない・版が違うときは、先に確かめる。畳んだ行では、畳んだリポジトリを出す)",
		"             enter open the repository's screen (with no data, not here or another version, asked first; on the folded line, show the folded ones)")
	tReposHelpDash = i18n.New("             esc・d・R ダッシュボードに戻る (レビュー待ち・自分の PR・ローカルの変更を 1 つの表で)  ! 待っているもの (4 承認待ち。esc・H でここへ)",
		"             esc/d/R back to the dashboard (to review, my PRs and local changes in one table)  ! what waits for you (4, approvals; esc or H comes back)")
	tReposHelp3 = i18n.New("             / 名前と owner/name で絞る (esc で外す)  a 登録  x 行の登録を外す (データは消えません)",
		"             / filter by name and owner/name (esc clears)  a register  x unregister the row (its data stays)")
	tReposHelp4 = i18n.New("             p 行のリポジトリの PR 予定の場所  P PR 予定の場所の既定",
		"             p the row's planned place  P the default planned place")
	tReposHelp5 = i18n.New("             g GitHub から読み直す (60 秒に 1 回)  ctrl+r 読み直す  W Web の承認の鍵  q 終わる",
		"             g read GitHub again (once in 60 seconds)  ctrl+r read again  W the browser approvals' keys  q quit")
	tReposHelp6 = i18n.New(" 行はやることのある順です。並べ直すのは、開いたとき・戻ったとき・ctrl+r・g のあとだけです。",
		" Rows are in the order of what there is to do; they are sorted again only on opening, coming back, ctrl+r and after g.")
	tReposHelp = []i18n.Text{tReposHelp1, tReposHelp2, tReposHelpDash, tReposHelp3, tReposHelp4, tReposHelp5, tReposHelp6}

	// The migration asked from a dashboard's row (design.md 3.2).
	tMigStayTitle = i18n.New("%s の store を新しい版に移します", "Migrate the store of %s to the new version")
	tMigStayKeys  = i18n.New("y 移す   n・esc やめる", "y migrate   n/esc cancel")
	tRepoMigrated = i18n.New("%s を移しました", "%s was migrated")
)
