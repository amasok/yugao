# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 段階で 1 ブランチ (`tui-redesign-<段階>`)・1 PR。段階は順に取り込み、並行させない (どの段階も `internal/tui` を触る)。マイグレーションは段階 1・6・9・10 で 1 つずつ足す (design-store.md。番号は取り込む順にリーダーが決める)。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリ、GitHub は `fakegithub`。新しい文は組 (`i18n.New`・`NewN`)。描画とキーのテストは偽 (`fake_test.go`) で、幅 80x24・100x30・160x44 を見る。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す (`docs/tui.md`・`docs/mcp.md`・`docs/cli.md`・`docs/workflow.md`・`docs/agents.md`・`docs/usecases.md`)。外から来る文字列を扱う段階 (1・4・5・6・9・10・11) は、レビューにセキュリティの観点を入れる。

各段階のあとで、今の画面はそのまま動く (置き換えた画面だけが変わる)。

## 1. スレッドの状態の土台 (store・domain・CLI・MCP)

- [x] 1.1 `internal/store/schema.go`: マイグレーション (design-store.md 1 章: `thread_marks`・`changes.seen_head_oid`・`comments.imported_at` だけ)。`internal/app/sync_plan.go` の `planComments` で、新しく入れたときと編集を取り込んだときに `imported_at` を手元の時計で書く。移行の時刻で `seen_at` を埋める (`comments.seen = 0` のコメントが無いスレッドだけ)。`internal/store/marks.go` (新): `ThreadMarks(changeID)`・`PutSeen`・`PutTouched`。`internal/store/review.go` のスレッドを消す所 (`DELETE FROM threads` のすべて) で、先に `thread_marks` の行を消す
- [x] 1.2 `internal/domain/review/thread_status.go` (新): `Status` (印の組)・`ThreadStatus(th, comments, mark, viewer, prAuthor)`・役 `RoleOf`。今の `AwaitingOf`・`StartedBy` を使う。ローカルのスレッドの写し
- [x] 1.3 `internal/app/sync.go` の `place` (と `refresh.go` の当て直し): head が進んだとき、`checked_oid..head` を `gitrepo.Log` で読み、スレッドのあるファイルを変えたコミットだけ `gitrepo.Diff` で範囲に重なるかを見て、いちばん新しいものを `touched_oid` に (50 コミットまで、`checked_oid`・`touched_seen`)。`planSync` に op `putTouched` を足し、`writeOps` で書く
- [x] 1.4 `internal/app/query.go` の `changeView.counts` に状態ごとの数。`internal/readmodel` の `Thread` に `status` (印の配列)・`role`、`Change` に `thread_counts`
- [x] 1.5 CLI: `internal/cli/thread.go` の `thread list` に `--state` (`new,unreplied,waiting,fixed,resolved,others`)。`internal/cli/status.go` の `repos[].threads`
- [x] 1.6 MCP: `internal/mcpserver/tools.go` の `list_threads` に `state`、`get_status` の説明 (schema) に `threads`。`testdata/repos_off.golden.json` を直す
- [x] 1.7 テスト: 印の組の表 (最後の発言・書き手・解決・自分の PR・ほかの人・ローカル)、新しい返事は取り込んだ時刻で比べる (GitHub の時刻が `seen_at` より前でも、開いたあとに取り込んだものは ●)、`touched_oid` (範囲に重なる・重ならない・見たあとの 2 回目の修正・51 コミット・コミットが手元に無い)、印の付いたローカルのスレッドの最後の下書きを消せる、移行 (前の版の store の行が変わらない・`seen_at` の埋め方・`foreign_key_check`)、CLI と MCP の出力が同じ。追記: 印の行 (`seen_at`) が無いローカルのスレッドの `●` は、あなたの最後のコメントより後の agent のコメントで決める (design-review.md 3.1、レビューの M3)

## 2. 移動 (TUI)

- [x] 2.1 `internal/tui/nav.go` (新): `place`・`navStack` (100 まで)・`Model.nav`・`record(m)`・`back`・`forward`。今の積み上げ (`stack`) を場所から作り直す `restore(m, place)` (画面の種類ごとに、今の `oview`・`dview`・`pview` を使う)
- [x] 2.2 `internal/tui/motion.go` (新): 2 文字のキーの `pending` (1 秒)、`gg`・`G`・`ctrl+d/u`・`ctrl+f/b`・`:42` (差分)・`gh`。`tui.go` の `Model.key` の先頭で受ける (入力欄・`grabView` のときは受けない)
- [x] 2.3 `internal/tui/history.go` (新): 履歴の一覧 (R9) の `view`
- [x] 2.4 `internal/tui/render.go`: 下の帯の右に `H ← … ・ L → …`。幅 80 の短い形
- [x] 2.5 今の `]`/`[` を移す: `diff.go` のファイル送りを `n`/`N`、`response.go` の前後のスレッドを `]u`/`]r` に (この段階では「次の GitHub のスレッド」のまま)、`preview.go` のブロックを `}`/`{`
- [x] 2.6 テスト: 戻る・進む・戻ってから移ると先を捨てる・カーソルとスクロールが戻る・閉じた変更の場所は飛ばない・入力欄では字として入る・`gg` の 1 秒・`:42` が無い行で近い行

## 3. タブの枠と概要・差分 (TUI)

- [x] 3.1 `internal/tui/tabs.go` (新): `tabsView` (`view`・`mdView`・`underView`)。中に `overviewView`・`diffView`/`filesView` を包むタブと、灰色のタブ (コメント・openspec・agent は段階 4・5・9 で中身)。`1`〜`5`・`gt`/`gT`・見出しの数
- [x] 3.2 `internal/tui/overview.go`: 概要のタブの左右の配置 (design-review.md 2 章)。PR の説明は `pr_snapshots` の題と説明を `mdrender` で
- [x] 3.3 `internal/tui/diff.go`: ファイルの木を常に出す (幅 100 未満は `t`)、コメントの線の形 (下書き `┃`・GitHub `│`・提案 `◆`)、スレッドの見出しに役と状態
- [x] 3.4 `internal/tui/markdown.go`: `m` をプロセスで 1 つの設定にする (`rawMD[T]` を `Model.raw` に)。原文の記号を灰色にする `rawStyle` (termsafe を通した文だけを受ける)
- [x] 3.5 `internal/tui/list.go`・`cross_keys.go` の「概要を開く」所を `tabsView` を積むように。概要の GitHub のスレッドの一覧 (`j`/`k` → `enter` で対応の画面) と返信・レビューを送る画面への道は、段階 4 でコメントのタブができるまで今のまま残す
- [x] 3.5b 概要の結び付けのキー `L` を `B` に移す (`overview.go`・`github.go`。`L` は「進む」)。ヘルプと `docs/tui.md` (段階 2 で `L` が「進む」になったので、そこで済ませた)
- [x] 3.6 テスト: タブの切り替えと履歴、見出しの数、狭い幅、原文の色が元の文のエスケープを含まない (`ESC` を含むコメント)

## 4. コメントのタブとスレッドを開いた画面 (TUI)

- [ ] 4.1 `internal/tui/comments.go` (新): `commentsTab` (状態ごと / 時刻の順・`f`/`F` の札・`]u`/`]r`・`}`/`{`・`enter`・`d`・`r`・`X`・`c`)。数と印は段階 1 の `Status`
- [ ] 4.2 `internal/tui/response.go`: 対応の画面を左右 (スレッド / 修正の差分) に並べ直し、`v` で「この行を変えたコミット」↔「コメントのときから今まで」。`touched_oid` の差分は `app.Query` に `TouchedDiff(thread)` を足す
- [ ] 4.3 見た印: `internal/app/review.go` に `MarkSeen(by, thread)`・`MarkHeadSeen(by, change)` (書き手 `user:*` だけ。`Can` に足す)。開いたときに呼ぶ
- [ ] 4.4 `internal/tui/thread.go`: 今の `threadsView` を消し、スレッドの一覧はコメントのタブに
- [ ] 4.5 テスト: 並びと絞り、開いたら `●` が消える、`touched_oid` の差分と `v`、他者のコメントの印のまね (「● あなた:」で始まる文)、64 KiB を超えるコメント

## 5. openspec のタブ (app・gitrepo・TUI・CLI・MCP)

- [ ] 5.1 `internal/gitrepo/tree.go` (新): `Tree(oid, dir, depth, limit)` (`ls-tree` を読むだけの git で、モードと oid とパス)。`File` は今のまま
- [ ] 5.2 `internal/app/openspec.go` (新): `FindOpenspec(change)` と `OpenspecFile(change, name, file)` (design-review.md 7.1、design.md 7.2 の形と上限)。`internal/readmodel/openspec.go` (新)
- [ ] 5.3 `internal/tui/openspec.go` (新): `openspecTab` (木・中身・見つけた所・`tasks.md` の数とこの PR で付けたもの・`d`)
- [ ] 5.4 CLI `internal/cli/openspec.go` (新): `yugao openspec list|show`。MCP `get_openspec` (`internal/mcpserver/tools.go`)。`app.AgentQuery` に足し、`archtest/agentface_test.go` を直す
- [ ] 5.5 テスト: 名前の形 (`..`・`/`・大文字・長さ)、木に無い名前、バッククォートの語、シンボリックリンクと submodule の blob、256 KiB、差分にある / ない / 消した、既定のブランチの追跡が無い、手元に無い oid、CLI と MCP が同じ

## 6. 下書きの一本化と送る前の確認 (app・TUI)

- [x] 6.1 `internal/store/schema.go`: マイグレーション (design-store.md 2 章: `gh_replies.memo`)。`internal/app/reply.go`: 人が書いた下書きは `picked = 1`、メモを `r` で直すと `memo = 0`。自分の PR の新しい行のコメントは `memo = 1` で作る (決めること 7 が A のとき)
- [x] 6.2 `internal/app/drafts.go` (新) の `settleDrafts(tx, change, picked)` (design-send.md 2.1 の決まり: 入れた提案は `accepted_at` (段階 9 まではエージェントの下書きの今の扱い)、入れたメモは `memo = 0`、外した人の下書きは `memo = 1`)。`internal/app/respond.go`・review send の承認の Tx と、`internal/app/webapprove.go` の `ApproveVerified` (web の選びから) の両方で呼ぶ
- [x] 6.3 `internal/tui/sendall.go` (新): `sendAllView` (R6・R6-1b)。今の `sendView`・`reviewSendView` の組み立てを使い、一覧と全文 (原文が初め・見えない部分の印・スクロールの棒・`ctrl+d/u`・`m`)、`space`・`+` (提案は入れない)・`-` (画面のメモリだけ)・`e`・`v`・`p`・`y`、送らないものの段、幅 100 未満は `tab` で替える
- [x] 6.4 `enter` で差分へ (R6-2): 履歴に残し、差分のタブの行を青い地に、`}`/`{` を送るコメントだけに。戻ると一覧のカーソルと全文のスクロール
- [x] 6.5 `internal/tui/input.go`: 入力欄を行の下に (`underView`)。頭に呼び名、`ctrl+g` (この段階では今の相談を開く)。`diff.go` の `W` を消し、`c` を下書きに
- [x] 6.6 `respond.go`・`review_send.go` の今の画面を `sendAllView` に置き換え、`S` で開く
- [x] 6.7 テスト: 初めの選び・`+`/`-` (DB が変わらない・提案が入らない)・外して承認するとメモ・メモを入れ直す・web で外して承認してもメモ・指紋が今と同じ組み立て・見えない部分を含む全文が原文で出る・送ったあとの状態・`enter` と `H`

## 7a. ダッシュボード: 読みと表 (store・readmodel・TUI)

- [x] 7a.1 `internal/store/readonly.go`: `dashCounts(changeIDs)` (状態ごとの数・下書き・提案、1 回の問い合わせ)。`internal/readmodel/dash.go` (新): 行の型とセクション分け `DashRows(...)`
- [x] 7a.2 `internal/tui/dash.go` (新): `DashModel` の表・セクション 1〜3・並び・`]u`/`]r` (PR)・プレビュー (概要だけ)・`enter` で `tabsView`。この段階では今の画面 1 の `d` で開く (今の画面はそのまま)
- [x] 7a.3 テスト: セクションの行の元 (GitHub の検索・store)、数が store だけから (git・GitHub を動かさない)、2 秒の読みで並びが変わらない、幅 80

## 7b. ダッシュボードを初めの画面にする (TUI・cmd)

- [x] 7b.1 `internal/tui/cross.go`: 初めの画面をダッシュボードに。今の画面 1 (`cross_repos.go`) を `R` の「リポジトリの管理」にする (決めること 2 が A のとき。`W` の web の鍵もここ)。画面 2 の段の描画をやめ、状態の行 (データなし・手元にない・版が違う・bare) の `enter` の確かめを表の行の `enter` に移す
- [x] 7b.2 リポジトリの中: `cmd/yugao/tui.go` の `Here` を `repo:<ここ>` のダッシュボードで始める (絞り込みは段階 8 まで「このリポジトリだけ」の固定)。`listView` の閉じた変更・`O`・`N` を「ローカルの変更」と「自分の PR」の行に
- [x] 7b.3 テスト: データなし・手元にない・版が違うの行の `enter` (今の確かめ)、問い合わせの数が今の横断の画面と同じ (`Spent`)、リポジトリの中で開く、`R` で登録を外す

## 8. ダッシュボード: 絞り込みとプレビューのタブ (TUI)

- [ ] 8.1 `internal/tui/dash_filter.go` (新): 条件の型 `dashFilter`、`f` の画面 (R1-2、3 つの欄と件数)、`/` の語 (`repo:`・`to:`・`author:`・`is:`)、`F`、セクションごとに覚える。`is:closed` で閉じた変更と閉じた PR を「ローカルの変更」と「自分の PR」に出す (7b.2 の残り。それまで閉じた変更は `R` のリポジトリの行の `enter` で開く今の一覧で見る)
- [ ] 8.2 `internal/tui/dash_preview.go` (新): `gt`/`gT` のタブ、`enter` でそのタブのまま開く、まだ取り込んでいない PR。この段階のタブの中身は store から読んだ数だけ (タブの本文は 9b)
- [ ] 8.3 (12.2 に移した)
- [ ] 8.4 テスト: 欄ごとの件数・0 件の並び・`/` の分からない語・`f` と `/` が同じ条件になる・`F`・プレビューのタブ

## 9. agent の会話と提案 (store・app・TUI・CLI・MCP)

- [ ] 9.1 `internal/store/schema.go`: マイグレーション (design-store.md 3 章)。`internal/store/agent.go` (新): `agent_messages` の読み書き (上限)・`gh_replies.accepted_at`・捨てるとき (会話に写して行を消す)
- [ ] 9.2 `internal/domain/review/proposal.go` (新): 受け入れ待ち・受け入れた・捨てたの決まり。`actor.Can` に「受け入れる」「捨てる」(人だけ)
- [ ] 9.3 `internal/app/converse.go` (新): `Say`・`Messages`、`Accept`・`EditAccept`・`Discard`。今の `DraftReply` が受け入れた下書きを断る
- [ ] 9.4 `internal/tui/agent.go` (新): `agentTab` (R3-5) と差分の横の欄 (R5、`A`)。今の `agentask.go` の `askView` を会話に置き換える (決めること 1 が B・C なら答えを `agent:ask` で残す)
- [ ] 9.5 MCP: `list_messages` (`agent:ask` を出さない)・`post_message`・`list_drafts` (渡したスレッドだけ)。`internal/mcpserver/server.go` の `addTool` で `agent-seen.json` に時刻を書く (`internal/approvalkey`、1 分に 1 回)。`propose_review` に `body`。CLI: `yugao agent messages|say`・`yugao draft list`・`review propose --body`。`app.AgentReview`・`AgentQuery` と `agentface_test.go`
- [ ] 9.6 テスト: 上限 (64 KiB・2,000 件)、行の検証、書き手の詐称 (引数で書き手を渡せない)、agent が受け入れ・捨てを呼べない、受け入れたあとの書き換えを断る、渡していない他者の文が `list_messages` に出ない、制御文字

## 9b. プレビューのタブの中身 (wire・TUI)

- [x] 9b.1 ダッシュボードから、選んだ行の変更の store と git を読むだけで開く道 (`wire` の読みの口。版が違えば開かない)。行を替えるたびに開き直さず、選んだ行だけを読む
- [x] 9b.2 `internal/tui/dash_preview.go`: タブの中身をレビューの画面の各タブと同じ組み立てで狭い幅に描く (design-dashboard.md 5 章: 差分はファイルの一覧と最初の hunk だけ)。agent のタブは会話の最後の数件と受け入れ待ちの提案、`a`・`e`・`x`
- [x] 9b.3 テスト: 各タブの中身・幅 80 で隠れる・store が無い / 版が違う行・agent のタブの受け入れ

## 10. agent に頼む と 承認待ち (store・app・TUI・CLI・MCP)

- [ ] 10.1 `internal/store/schema.go`: マイグレーション (design-store.md 4 章)。`internal/app/requests.go` (新): `Request(by, change, kind, threads, note)` (人だけ・開いたもの 3 つ・対象のスレッドを渡す)・`Cancel`。`Take` (条件付きの更新で 1 人だけ)・`Finish` (受け取った書き手だけ・取り消しのあとは断る)。古い頼みごとを消す所。`wait_for_review` の結果に `requests`
- [ ] 10.2 `internal/tui/ask_agent.go` (新): `@`・`@r`・`@v` の画面 (R8)。概要のタブとプレビューの「agent に頼む」の欄
- [ ] 10.3 `internal/tui/dash_approvals.go` (新): セクション 4 (R8-2)。頼みごとの段・止まっている印・今の `approval list` の行
- [ ] 10.4 MCP: `wait_for_request`・`take_request`・`finish_request`、`draft_reply` と `propose_review` に `request`。CLI: `yugao agent wait|requests|take|finish`
- [ ] 10.5 テスト: 頼む → MCP で受け取る → 提案 → 受け入れる → 送る前の確認に出る、の通し。2 つの agent が同時に受け取る、ほかの書き手の `finish`、取り消しのあとの `finish`、30 分の印、agent が頼めない、`queued` の上限

## 11. `@f` の worktree と push (gitrepo・app・TUI)

- [ ] 11.1 `internal/gitrepo/fixtree.go` (新): `AddFixWorktree`・`RemoveFixWorktree` (確かめたディレクトリを消し、`core.hooksPath` を空にして設定を確かめてから `worktree prune` とブランチの削除)・`FixState` (子孫・数と大きさ・⚠ の印はメインの共通ディレクトリのオブジェクトだけで、書きかけは設定を確かめ直してから)。フックとフィルターの確かめは `fastforward.go` の `ffConfig` を共有 (global・system を含む)。`internal/workspace` の PR 予定の読みから `yugao/fix-` のブランチを外す
- [ ] 11.2 `internal/app/fixtree.go` (新): `@f` の頼みごとで worktree を作る、`Finish` の確かめ (design-agent.md 5.2)、受け入れ、捨てる
- [ ] 11.3 respond の承認に `push_branch` を足す: `internal/domain/outbox` の指紋、`internal/app/sender.go` の `opHandlers` に (respond, push_branch)、送る順 (push → 返事 → 解決)、push のあとの head の照合
- [ ] 11.4 `sendall.go` の push の行と右の欄 (R6-1c)。`@f` を R8 に足す
- [ ] 11.5 テスト: fork の PR を断る、フィルターの設定 (リポジトリ・global) があれば作らない、作ったあとに worktree の設定に clean filter を足すと書きかけの確かめで git を動かさない、PR 予定に出ない、既にある別の worktree・シンボリックリンク、子孫でない・21 コミット・2 MiB、書きかけ、PR が先に進んだ、force をしない、承認の oid と違う oid を push しない、捨てると消える (yugao が作ったものだけ)

## 12. 片付けとキーの一覧 (TUI・文書)

- [ ] 12.1 キーの一覧 (R7): 各画面の `help(*Model)` と、ヘルプの枠 (`tui.go` の `help`) を、どこでも・vim の動き・画面ごとの段と印の意味で作り直す
- [ ] 12.2 使われなくなったものを消す: 今の横断の画面の絞り込み (`cross_filter.go` の `r`・`u`・`/@`) と段の描画 (`cross_render.go`・`cross_sections.go`。画面 1 (`R`) が共有する `layout()` は残す。読み・登録・入る所・チームの読みも残す)・`listView`・`threadsView`・`askView`・まとめの画面・`]`/`[`・`W` の差分のキー。`docs/design/tui-views.md` を直す
- [ ] 12.3 `CLAUDE.md` の `internal/tui`・`internal/mcpserver` (道具の数)・`internal/cli` の行
- [ ] 12.4 archive (`yugao-coder.md` の 6.)
