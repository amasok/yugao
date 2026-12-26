package tui

import (
	"strings"

	"github.com/amasok/yugao/internal/i18n"
)

// The key list's frame and each screen's own keys and marks (R7 of openspec tui-redesign).
// The vim motions (j/k, gg/G, ctrl+d/u, }/{, n/N, :42) are in their own section
// (help_text.go) and are not repeated here.
var (
	tHelpTitle = i18n.New("yugao ─ キー", "yugao ─ keys")

	tListHelp = i18n.New(" 一覧       enter 開く  / 絞り込み (入力中も ↑/↓ で動く)  r PR を取り込む  N 既にある PR から始める  O ほかの人の PR\n"+
		"            W Web の承認の鍵 (yugao web で使う passkey の登録と削除)",
		" List       enter open  / filter (↑/↓ move while typing)  r take in a PR  N start from an existing PR  O others' PRs\n"+
			"            W web approval keys (passkeys for yugao web)")

	// (The list is cut at the screen's width, not wrapped: what the keys' line leaves to it,
	// C and p, and what tells c from i come first on their lines.)
	tDiffHelp = i18n.New(" 差分       V 範囲  C 全体のコメント  enter スレッド / 畳んだファイルを開く  esc 範囲をやめる\n"+
		"            c コメント (ほかの人の PR では GitHub に送る行の下書き)\n"+
		"            v このファイルの「見た」を付ける / 外す (木の中でも)\n"+
		"            ]v/[v 次・前の見ていないファイル\n"+
		"            ✓ 見た  ↻ 見たあとに変わった (読むときの手元の目印。「送るもの」の「見た」とは別で、GitHub にも送らない)\n"+
		"            w 空白だけの変更を隠す / 戻す (木の中でも。隠している間は push を見たことにしない)\n"+
		"            ~ 空白だけが変わった行 (番号は元と新しい行)  ⋯ 空白だけの変更を畳んだ所 (enter で開く)\n"+
		"            / 全ファイルの行から語を検索 (大文字を入れると大文字小文字を区別。スレッドとファイル名は探さない)  esc 検索をやめる\n"+
		"            h・ctrl+w h・f 左のファイルの木へ (木の中: enter そのファイルへ  l・ctrl+w l・esc 差分へ戻る)\n"+
		"            p Markdown のプレビュー (.md のとき)  f ファイル一覧 (木が出ていないとき)  t ファイルの木 (幅 100 未満)\n"+
		"            z カーソルのスレッド (差分の行ではその行のスレッド) を畳む / 開く  Z 全部を畳む / 開く (1 つでも開いていれば畳む)\n"+
		"            R 範囲 (全体 / 前回から / 前回の送信から / 重なりの段は土台から全部)  F スレッドの修正コミットの差分 (esc で戻る)\n"+
		"            r スレッドに書く (ローカルは agent との会話、GitHub は返事の下書き)  i スレッドの agent に質問 (送らない。ローカルは r と同じ)\n"+
		"            a・e・x スレッドの案を受け入れる・直す・捨てる (案がなければ e は下書きを直す)  tab 案を替える  X 解決 / 開き直す\n"+
		"            i ほかの人の PR の行で: 質問だけ (GitHub に送らない) のスレッドを作って agent に聞く\n"+
		"            i 自分の変更で: 会話の欄 A を出しているときに、今の行について書く\n"+
		"            a・e・x 会話の欄の提案を受け入れる・直す・捨てる  m 整形 / 生\n"+
		"            H・esc 送る前の確認に戻る (そこから来たとき)\n"+
		"            b 積み直す・base を合わせる・変える (概要の b と同じ)\n"+
		"            スレッド: 行の下に枠で出す (枠の色は書き手。太い枠は受け入れ待ちの案)  ▾ 開いている  ▸ 畳んでいる  ▍ 範囲の行\n"+
		"            解決・古くなった (ファイルの最後) スレッドは初め畳む  ⋯ 差分の外の行のスレッド",
		" Diff       V range  C whole comment  enter thread / open folded file  esc drop range\n"+
			"            c comment (another's PR: line draft to send to GitHub)\n"+
			"            v mark this file seen or not (in the tree too)\n"+
			"            ]v/[v next/prev file not seen\n"+
			"            ✓ seen  ↻ changed since (your bookmark: not what S asks you to see, never on GitHub)\n"+
			"            w hide or show space-only changes (in the tree too; hidden, the push is not seen)\n"+
			"            ~ only spaces changed (old and new line numbers)  ⋯ such changes folded (enter opens)\n"+
			"            / search every file's lines (a capital minds case; not threads or names)  esc end search\n"+
			"            h, ctrl+w h, f to the file tree (in it: enter the file  l, ctrl+w l, esc back)\n"+
			"            p Markdown preview (on .md)  f file list (with no tree shown)  t file tree (narrower than 100)\n"+
			"            z fold/open the thread at the cursor (on a diff line: its thread)  Z fold/open all (folds if any is open)\n"+
			"            R range (all / since last / since last sent / in a stack: all from trunk)  F a thread's fix diff (esc back)\n"+
			"            r write on a thread (local: talk with the agent; GitHub: reply draft)  i ask the agent on it (not sent; local: as r)\n"+
			"            a, e, x accept, edit, drop its proposal (none: e edits the draft)  tab switch proposal  X resolve / reopen\n"+
			"            i on a line of another's PR: ask the agent in a question only thread (never sent)\n"+
			"            i on your own change: write on this line (pane A shown)\n"+
			"            a, e, x accept, edit, drop the pane's proposal  m drawn / raw\n"+
			"            H, esc back to sending (from there)\n"+
			"            b stack again, align or change the base (as overview)\n"+
			"            Threads: framed under their line (writer's color; heavy: proposal waiting)  ▾ open  ▸ folded  ▍ range\n"+
			"            resolved/outdated (at file end) start folded  ⋯ thread outside the diff")

	tFilesHelp = i18n.New(" ファイル   enter そのファイルの差分へ  v 「見た」を付ける / 外す  ]v/[v 次・前の見ていないファイル\n"+
		"            ✓ 見た  ↻ 見たあとに変わった (読むときの手元の目印。「送るもの」の「見た」とは別で、GitHub にも送らない)\n"+
		"            w 空白だけの変更を隠す / 戻す (「空白」: 空白だけが変わったファイル)",
		" Files      enter to the file's diff  v mark seen or not  ]v/[v next/prev file not seen\n"+
			"            ✓ seen  ↻ changed since (your bookmark: not what S asks you to see, never on GitHub)\n"+
			"            w hide or show space-only changes (\"spaces\": a file with only those)")

	tOverviewHelp = i18n.New(" 概要       d 差分  t コメント  C 全体のコメント  s エージェントに渡す  T 取り戻す  X 変更を閉じる  m 説明の整形 / 生\n"+
		"            P PR を出す (保留・失敗のときは承認し直す)  r 送る / もう一度  x 保留・失敗を捨てる  o PR をブラウザで開く\n"+
		"            B 既にある PR を選んでつなぐ・自動でつないだ PR を見て外す  R 参照 (外のキーと値)  @ agent に頼む\n"+
		"            c 題と本文を行の番号つきで開き、その行について agent と話す (PR を出す前)\n"+
		"            < > 左右の幅 (5％ ずつ)  = 元の幅  z 両方 / 説明だけ / 右だけ\n"+
		"            P・s・S agent の番なら、確かめて取り戻してから進む (PR を出したあと・ほかの人の PR も)\n"+
		" PR を出した変更  enter スレッドを開く  n 渡さない  ctrl+r 取り込む  s 渡す  T 取り戻す  c 貼る 1 行を写す\n"+
		"            S 送るもの (push・題と本文・返信・解決・依頼・artifact を 1 画面で。P でも開く)  M merge (条件がそろったとき)\n"+
		"            o PR を開く  X 変更を閉じる (PR が閉じられたとき)\n"+
		"            E 題と本文を直す (案があれば、送るもののその行へ)\n"+
		"            F 早送り (GitHub のブランチにだけあるコミットを取り込む)\n"+
		"            b base を合わせる (GitHub で変わったとき。ほかの人の PR も)・積み直す (下の段が変わったとき)・変える (PR の前)\n"+
		"            a PR の artifacts (GitHub に付いた文書) を読む・agent に渡す (ほかの人の PR も)\n"+
		" ほかの人の PR  ctrl+r 取り込む  F 新しい push を取ってくる (チェックアウトしない)  s 渡す  T 取り戻す  X 閉じる\n"+
		"            enter 選んだスレッドを開く  n 渡さない (どちらも一覧の行が見えているとき)",
		" Overview   d diff  t comments  C whole comment  s hand to agent  T take back  X close change  m formatted / raw\n"+
			"            P open the PR (held/failed: approve again)  r send / again  x drop held/failed  o PR in browser\n"+
			"            B choose a PR to link; see or undo an automatic link  R refs (outside keys)  @ ask the agent\n"+
			"            c the title and body by line, to talk with the agent (no PR yet)\n"+
			"            < > split by 5 points  = reset  z both / description / right\n"+
			"            P, s, S on the agent's turn: ask, take it back, go on (with a PR, others' PRs too)\n"+
			" With a PR  enter open thread  n do not hand  ctrl+r pull in  s hand  T take back  c copy the paste line\n"+
			"            S to send (push, title/body, replies, requests, artifacts on one screen; P too)  M merge (when it may)\n"+
			"            o open the PR  X close the change (PR closed)\n"+
			"            E edit the title and body (a proposal: its row)\n"+
			"            F fast-forward (pull commits only on GitHub)\n"+
			"            b align the base (GitHub changed it; others' PRs too), stack again (a lower one moved), change it (before PR)\n"+
			"            a the PR's artifacts (documents on GitHub): read, hand to the agent\n"+
			" Others' PRs  ctrl+r take in  F fetch the new push (no checkout)  s hand  T take back  X close\n"+
			"            enter open the selected thread  n do not hand (both once its row shows)")

	tThreadHelp = i18n.New(" スレッド   r 書く (自分の変更と「質問だけ」のスレッドは agent との会話。ほかは返信)  i 同じ (ほかの人の PR では agent に質問)  e 下書きを直す  D 下書きを消す\n"+
		"            X 解決 / 開き直す  F 修正コミットの差分  m 整形 / 生  n/p 次・前のコメント  enter 前の版を開く / 畳む",
		" Thread     r write (your change, question only: talk with the agent; else a reply)  i same (others' PRs: ask the agent)  e edit draft  D delete draft\n"+
			"            X resolve/reopen  F fix diff  m drawn / raw  n/p next/prev comment  enter open/fold a past version")

	tPreviewHelp = i18n.New(" プレビュー enter スレッド  c ブロックにコメント (差分と重なる行に付く)  C 全体のコメント  m 整形 / 生  p 差分に戻る\n"+
		"            ┃+ 足した行がある  ┃~ 変えた行がある  ┃ 前後の行だけが差分にある (印のないブロックには行のコメントを付けられない)",
		" Preview    enter thread  c block comment (on diff lines)  C whole comment  m formatted / raw  p back to diff\n"+
			"            ┃+ added lines  ┃~ changed lines  ┃ only lines near the diff (unmarked blocks take no line comment)")

	tEditHelp = i18n.New(" 書き換え   y 承認して送る (題・本文に未解決のスレッドがあれば 1 回聞く)  e 題と本文を直す (あなたの案になります)\n"+
		"            c 題と本文の画面 (行に書いて agent と話す。戻ると読み直す)  d 差分 / 全文  x 案を捨てる  esc 戻る\n"+
		"            開けないとき (案の後に GitHub で変わった): e 今の GitHub の題と本文で書き直す",
		" Rewrite    y approve and send (asks once while a thread on the title or body is not resolved)  e edit the title and body (it becomes your proposal)\n"+
			"            c the title and body's screen (write on a line to the agent; back, it is read again)  d diff / whole text  x drop the proposal  esc back\n"+
			"            When it cannot open (GitHub changed after the proposal): e write it again from GitHub's title and body")

	tFFHelp = i18n.New(" 早送り     y 取り込む  esc やめる", " Fast-forward  y take in  esc cancel")

	tLinkHelp = i18n.New(" 取り込み   y 承認して結ぶ (GitHub には何も送りません)  d 案を捨てる  B PR を選ぶ (開けないとき)  esc 戻る",
		" Link       y approve and link (nothing is sent to GitHub)  d drop the proposal  B choose a PR (when it cannot open)  esc back")

	tAlignHelp = i18n.New(" base を合わせる  y 承認して合わせる (GitHub には何も送りません)  c 手元のブランチを載せ直すコマンドを写す  @ agent に頼む  d 差分  esc やめる",
		" Align the base  y approve and align (nothing is sent to GitHub)  c copy the commands that put the local branch on GitHub's head  @ ask an agent  d diff  esc cancel")

	tMergeHelp = i18n.New(" merge      y 承認して merge する  1/2/3・1-3 方法 (merge commit・squash・rebase)  esc やめる\n"+
		"            ↑/↓ 片付けの行を選ぶ  space 片付けを入れる / 外す (初めの選びは設定 [merge] cleanup)\n"+
		"            [-] は消さない行 (わけは下に出る)。無視されたファイル (.env など) がある worktree は、入れたときだけ消す\n"+
		"            K 入れる段を増やす (GitHub の stack。いちばん下から)  J 入れる段を減らす (GitHub の stack)\n"+
		"            まだ merge できないときは、足りないものだけが出る: ctrl+r 読み直す  o PR を GitHub で開く",
		" Merge      y approve and merge  1/2/3 or 1-3 how (merge commit, squash, rebase)  esc cancel\n"+
			"            ↑/↓ pick a row of the cleanup  space put it in / take it out (chosen at first by [merge] cleanup of the settings)\n"+
			"            [-] is not removed (why is under it). A worktree with ignored files (.env, …) is removed only when put in\n"+
			"            K one more layer goes in (a GitHub stack, from the bottom)  J one layer fewer (a GitHub stack)\n"+
			"            while it cannot be merged yet, it says what is missing: ctrl+r read again  o open the pull request on GitHub")

	tPubHelp = i18n.New(" 確認の画面 y 承認して送る (題・本文に未解決のスレッドがあれば 1 回聞く)  e 題と本文を直す\n"+
		"            c 題と本文の画面 (行に書いて agent と話す。戻ると読み直す)  D draft にする / しない  t Asana  r レビュアーの段に入る・出る\n"+
		"            space レビュアーを入れる / 外す  a 足す  enter 打った名前を足す  d 未レビューの差分  m 本文の整形 / 生  esc やめる\n"+
		"            s GitHub の stack にする / しない (2 枚以上を出すとき。段は上下の動きで選び、D・t・r・e・d はその段に効く)",
		" Confirm    y approve and send (asks once while a thread on the title or body is not resolved)  e edit the title and body\n"+
			"            c the title and body's screen (write on a line to the agent; back, it is read again)  D draft or not  t Asana  r enter / leave the reviewers\n"+
			"            space put a reviewer in / out  a add  enter add the typed name  d the diff not reviewed  m body formatted / raw  esc cancel\n"+
			"            s a GitHub stack or not (when several are published: up and down choose the layer, and D, t, r, e and d are of it)")

	tResponseHelp = i18n.New(" 対応の画面 a 送るに入れる / 外す  t 送るときに解決も (自分が立てたスレッド)  e 直す (なければ書く)  r 返事  i agent に質問 (送らない)  D 自分の下書きを消す\n"+
		"            受け入れ待ちの案では a 受け入れる (返信案は送るに入る)  e 直して受け入れる  x 捨てる (確かめる。対応案は、対応案の段で)\n"+
		"            V 前の版との差 (押すたびに前の版へ)  enter 対応案の段では前の版を開く・畳む\n"+
		"            s 渡す  n 渡さない (自動 → 渡さない → 渡す)  tab 段 (幅 120 からは左右)  v この行を変えたコミット / コメントのときから今まで  X 解決 (t と同じ)  d・enter 差分のこの行へ\n"+
		"            F 修正の差分を全部  m 整形 / 生  o GitHub で開く",
		" Responses  a put in / take out of the send  t resolve as well on sending (threads you started)  e edit (or write)  r reply  i ask the agent (not sent)  D delete your draft\n"+
			"            on a proposal waiting: a accept (a reply is put in to send)  e edit and accept  x discard (asked; a plan's: in the plan's section)\n"+
			"            V diff of versions (each press one version back)  enter in the plan's section opens and folds the earlier versions\n"+
			"            s hand  n do not hand (auto → do not hand → hand)  tab sections (side by side from width 120)  v the commits that changed the line / since the comment  X resolve (as t)  d, enter to the line in the diff\n"+
			"            F all the fix diffs  m formatted / raw  o open on GitHub")

	tSendAllHelp = i18n.New(" 送る前の確認 y 承認して送る (積む)  p 送り方  v 種類  space 入れる / 外す  + 全部 (提案は入れない)  - 全部外す  t 解決も (ほかの人の PR)\n"+
		"            w agent が取り下げを提案している案をまとめて取り下げる (agent タブの u で戻せる)\n"+
		"            enter 差分のその行へ (H で戻る)  e 文を直す  a レビュアーを足す  d 未レビューの差分  m 原文 / 整形  tab 一覧と全文 (幅 100 未満)  esc やめる",
		" Before sending  y approve and send (queued)  p how to send  v kind  space put in / take out  + all (not the proposals)  - take all out  t resolve as well (others' PRs)\n"+
			"            w withdraw all the drafts the agent suggests withdrawing (u on the agent tab restores them)\n"+
			"            enter to the line in the diff (H goes back)  e edit the text  a add reviewers  d the diff not reviewed  m raw / formatted  tab list and whole text (narrower than 100)  esc cancel")

	// The agent's groups of approvals (#213, approval-groups design-ui.md 1.5).
	tConfirmGroupHelp = i18n.New(" 組の件     O 組の画面 (上の帯 ◆ 組: agent がまとめて承認を頼んだ件。組で待っている件は y で承認できず、組の画面で承認する)",
		" Group item O the group's screen (the band ◆ group on top: an item an agent asked to approve with others; one waiting in the group is approved on the group's screen, not with y)")
	tGroupHelp = i18n.New(" 組の画面   j/k 選ぶ  enter 件の確認の画面 (選びを変えて esc で戻ると、y はその選びで承認)  x 外す (同じ label の件も)  u 戻す\n"+
		"            y まとめて承認 (1 回目で件ごとの要点、もう一度 y で承認)  d 組を捨てる (agent の案を捨て、ほかは単独の承認待ちに戻る)  t 理由の全文 / 短く  esc 戻る\n"+
		"            ┌ 承認してほしい理由 ┐ は agent が書いた文で、yugao は中身を確かめていない",
		" Group      j/k pick  enter the item's confirmation (back with esc, y approves with the choices made there)  x exclude (with its label's items)  u restore\n"+
			"            y approve them all (the first lists each item, y again approves)  d discard the group (the agent's proposals are thrown away, the rest wait alone)  t the reason whole / cut  esc back\n"+
			"            ┌ why it asks for approval ┐ is the agent's text: yugao has not checked it")
)

// groupHelp is the group's screen's lines in the help.
func groupHelp(l i18n.Lang) []string { return strings.Split(tGroupHelp.In(l), "\n") }

// helpOf is t in m's language, a line each.
func helpOf(m *Model, t i18n.Text) []string { return strings.Split(t.In(m.lang), "\n") }
