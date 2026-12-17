# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。#196 (`tui-redesign`) を段階 12 まで取り込んでから始める (段階 1 は #196 の段階 10 の `app.Request`、段階 4・5 は段階 7b・8 のダッシュボードを使う)。1 段階で 1 ブランチ (`fix-197-<段階>`)・担当を替える。段階は順に取り込む (段階 2・3・4 が `docs/cli.md` を、段階 4・5 が `internal/tui` を触る)。マイグレーションは段階 1 の 1 つだけ (番号は #196 の 16〜19 のあと、取り込む順にリーダーが決める)。

どの段階も: リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリ、GitHub は `fakegithub`。新しい文は組 (`i18n.New`・`NewN`)。`go build ./... && go vet ./...` と、変えたパッケージの `go test -race` が通る単位にする。触った振る舞いの文書を `docs/` と `docs/en/` で同じブランチで直す。段階 1・2・3 は store・agent の入力・GitHub の文字列を扱うので、tester と reviewer の両方を呼び、reviewer にセキュリティの観点 (design.md 7 章: 出さないものが出ないこと、カーソルの入力、上限、termsafe) を入れる。段階 4・5 は reviewer にセキュリティの観点 (design-tui.md 4 章) を入れる。

## 1. 出来事の表と書き込み (store・app)

- [ ] 1.1 `internal/store/schema.go`: マイグレーション (design.md 2.2 の `events`・`event_meta`。`event_meta.epoch` は `lower(hex(randomblob(6)))` で 1 行)
- [ ] 1.2 `internal/store/events.go` (新): 型 `Event` (種類・変更・承認の種類・失敗の種類・頼みごと・数・書き手の種類。文の欄を持たない)、`Tx.AddEvent(Event)` (書いたあと 10,000 行を超えていれば古い 1,000 行を消す)、読み `Events(afterSeq, limit)`・`EventEpoch()`・`OldestEventSeq()`・`MaxEventSeq()` (`sqlite_sequence`) を、`readonly.go` の読むだけの store `ReadOnly` にも。`ReadOnly.DataVersion` を足す
- [ ] 1.3 `internal/app` の Tx のポートに `AddEvent` を足し、design.md 2.1 の表の所で同じ Tx の中で呼ぶ: `review.go` の `HandOff`・`RequestReview`・`UpdateDescription` (PR を出したあとの書き換えの案を置くときだけ)・`DiscardEdit` (書き手が人のときだけ)、`review_proposal.go` の `ProposeReview`、`theirs.go` の `Sync.startTheirs`、`link_propose.go` の `proposeLink`・`prepareLinkStart` (`PutLinkProposal` の所)、`publish.go` の `Discard`、`link_approve.go` の `DiscardLinkProposal` (人のときだけ)、`sender.go` の `finish` と `respond_send.go` の `recordFound` (承認の最後の操作が `done` になったとき)、`finish` で操作が `failed`・`held` に移ったとき (承認が移るたびに 1 回)、`requests.go` (#196) の `Request`。書かない: `TakeBack`・`DiscardReviewProposal`。書き手の種類は `actor` から `user`・`agent` だけを取る (送り出しは承認した人で `user`)
- [ ] 1.4 テスト: 種類ごとに 1 行 (design.md 2.1 の書く所をすべて通す。`recordFound` で終わる送り出し・ほかの人の PR を始める・取り込みの案を含む)・agent の `DiscardEdit`・`DiscardReviewProposal`・`TakeBack` では書かない・`Retry` のあとにまた失敗すると 2 行目・本文と一言とエラーの文がどの欄にも無い (列の一覧で確かめる)、Tx が戻ると残らない、送り出しの再試行で `approval_sent`・`approval_failed` が 2 回書かれない、10,001 行目で古いものが消え `seq` が使い回されない、同期 (取り込み) と読む操作では書かない、移行 (前の版の store の行が変わらない・`epoch` が 12 字・`foreign_key_check`)

## 2. 読み・`yugao events`・`list_events` (readmodel・app・wire・CLI・MCP)

- [ ] 2.1 `internal/readmodel/events.go` (新): 行の型 `EventLine` (design.md 3.2 の欄。`v`・無い欄は出さない)、`Cursor` (`ParseCursor`・`String`。store ごとに `scope` の sha256 の先頭 8 字の鍵・epoch・seq。字・8 KiB・鍵 8 字と epoch 12 字の 16 進・seq の範囲)、`summary` の組 (`internal/readmodel/text.go`)
- [ ] 2.2 `internal/app/events.go` (新): `Events` (store の一覧のポート `EventStores`) の `Read(ctx, cursor, limit)` (store ごとに `seq` の続き・`gap` (epoch が違う・間が消えた・`MaxEventSeq` より先) と、そのカーソル・カーソルに無い store は今の終わり・読めない store は位置を運ぶ・store ごとの列を `seq` の順のまま `at` で合わせる k 本のマージ・行ごとのカーソル・終わりのカーソルの行 (design.md 3.3)) と `Wait(ctx, cursor, timeout)` (`DataVersioner` を 1 秒ごと。見張りのたびに store のファイルの dev・inode と版を確かめ、変われば開き直す)。`repo`・`change`・`number` は `changes`・`repo_meta` から引く
- [ ] 2.3 `internal/wire/events.go` (新): `OpenEvents` (`OpenApprovalList` と同じ範囲と開き方: 読むだけ・作らない・移さない・`scope` の鍵・2 度の登録と `owner/name` の無いものは飛ばして知らせる・版の違う store は飛ばす)
- [ ] 2.4 `internal/cli/events.go` (新): `EventsCommand` (`--jsonl` 必須・`--since`・`--follow`。書き手なし。行ごとに flush、EPIPE・SIGINT・SIGTERM で 0、形の誤りは 2)。`cmd/yugao/main.go` で登録 (`--reviews`・`--interval` は段階 3)
- [ ] 2.5 MCP: `internal/mcpserver/tools.go` に `list_events` (`since`・`wait_sec`・`limit`・`repo`。512 KiB と 500 行・`more`。書き込みの回数に数えない、同時の数は `wait_for_review` と同じ)、道具の名前の一覧 (`ToolNames`・`ToolNamesFor`)、`guides.go`、instructions、`testdata/repos_off.golden.json`・`names_off.golden.json`。`app.AgentQuery` に読みを足し、`archtest/agentface_test.go` を直す
- [ ] 2.6 文書: `docs/cli.md`・`docs/mcp.md`・`docs/agents.md`・`docs/usecases.md` (出来事のファイルを tail して `agent take` に渡す例。ファイルをリポジトリの中に置かない) と英語版。`CLAUDE.md` の `internal/cli`・`internal/mcpserver` の行 (道具の数)
- [ ] 2.7 テスト: 初めて呼ぶ (カーソルの行だけ)・同じ秒の 2 つ・2 つの store・store の作り直しと間の削除と写しから戻した `gap` (カーソル付き)・`--follow` の間の作り直し・あとで登録した store (出来事 0 行でも終わりにカーソルの行、残したカーソルで次に読める)・版が違って読めない間も位置を運ぶ・時計が戻っても `seq` の順 (MCP の `limit: 1`)・形の違うカーソル (`..`・`/`・大きすぎる・epoch の長さ)・`--follow` で 2 秒以内・出力先を閉じる・store を作らない移さない・CLI と MCP の行が同じ形・MCP の `wait_sec`・`limit` の範囲・`more`・`[mcp] repos` の範囲の外の store を読まない・`since` なしで `wait_sec` を渡すと今より後を待つ

## 3. GitHub の見回り `--reviews` (github・readmodel・app・CLI)

- [ ] 3.1 `internal/github/others.go`: 自分の PR の検索 (`othersSearchQuery`・`othersSearchOrgQuery` の `mine`) だけに `reviews { totalCount } comments { totalCount }` を足す (自分の PR の断片を分ける)。`OtherPull` に数
- [ ] 3.2 `internal/readmodel/cross.go` の `MinePR` に `reviews`・`comments` (数) を足す (`status --reviews --json` と `get_status` にも出る。文書と golden を直す)
- [ ] 3.3 `internal/app/events_reviews.go` (新): 純粋な比べ `diffReviews(seen seenSet, cur readmodel.Others) ([]EventLine, seenSet)` (`review_requested`・`pr_opened`・`my_pr_activity`、100 行と `more`。見た PR の組は前の組と今回読めたものを合わせ、外すのはその範囲をすっかり読めたときだけ。`cutOwner`・検索の失敗・100 件に入りきらない範囲は持ち越す。design-reviews.md)、見回り `ReviewsWatch` (`NewGatedOthers` で読む・最初は基準・間隔を `readingQueries` から 1 時間 15 回に収まるまで延ばし `kind: "interval"` の行を 1 行・登録の数が変われば次から合わせ、間隔が変わったときだけ出し直す・`wait` は続く間 1 回・ほかの誤りは標準エラー)
- [ ] 3.4 `internal/cli/events.go`: `--reviews` (`--follow` なしは 2)・`--interval` (既定 5 分、2〜60 分)。`wire.WithStatusReviews()` と同じ読みの組み立て
- [ ] 3.5 文書: `docs/cli.md` (始め直したときは `status --reviews --json` を 1 回読む) と英語版
- [ ] 3.6 テスト: 最初の読みは行を出さない・owner を切った回 / 検索が失敗した回 / 100 件を越えた回のあとに戻った PR を出し直さない・間隔を延ばす (リポジトリ 1 つで 12 分・`interval` の行が 1 行、1 時間の問い合わせが 15 回以下、登録が変わらなければ出し直さない)・頼まれた / 開いた / 増えた・減ったときは出さない・チームの頼み (`to: "team"`)・上限で `wait` と待つ間に問い合わせない・`wait` が続いても 1 行・題の制御文字と改行と 200 バイト・本文を読まない (偽の GitHub に本文の問い合わせが来ない)・問い合わせの回数が `status --reviews` と同じ

## 4. `yugao tui <どこ>`・`--approvals` (cmd・TUI)

- [ ] 4.1 `cmd/yugao/tui.go`: `Args: cobra.MaximumNArgs(1)`・`--approvals`・`parseTUITarget` (design-tui.md 1.1。`webOpenPath` の分け方と、`internal/readmodel/approval_list.go` に足す `ValidScope(s) bool` (`scopeRE` を外から使う口) を共有、番号の範囲、変更の名前の確かめ、リポジトリの外の `<変更>` を断る)。`tui.Options.Start` (新しい型 `tui.StartAt`) で渡す。`Long`・`Example`
- [ ] 4.2 `internal/tui/start.go` (新): `resolveStart(m, StartAt)` (design-tui.md 1.2 の表: store の変更 → PR の変更 (いくつもあれば開いたもの、同じなら新しいもの) → ダッシュボードの GitHub の一覧 (絞り込みで隠れた行も)。行の `enter` と同じものを積み、移動の履歴にダッシュボードの場所を残す。最初の読みのあとに 1 回だけ)。`internal/tui/dash.go` の最初の読みの終わりで呼ぶ
- [ ] 4.3 見つからないときの 1 行 (design-tui.md 1.3 の表)。打った文字列は termsafe・80 字
- [ ] 4.4 文書: `docs/tui.md`・`docs/cli.md` と英語版
- [ ] 4.5 テスト: 4 つの指し方・`H` で戻ると行にカーソル・ほかの人の PR は確かめが出て `y` まで取ってこない・見つからない各わけ・GitHub の読みが `wait` / ほかの誤り・形の誤りで TUI を開かない・リポジトリの中から別の登録のリポジトリ・問い合わせの数が引数なしと同じ (`Spent`)

## 5. PR を写す `y`・`Y` (TUI)

- [ ] 5.1 `internal/tui/copyref.go` (新): `prRef(scope, number)`・`prURL(scope, number)` (`readmodel.ValidScope` で確かめ直す。ホストは `github.com`)
- [ ] 5.2 `internal/tui/dash.go` (行)・`dash_preview.go` (プレビュー)・`tabs.go` (レビューの画面) のキーに `y`・`Y` (`tea.SetClipboard`、下の帯に写した文字列)。PR の無い行は「PR がありません」
- [ ] 5.3 キーの一覧 (#196 の R7、各画面の `help`) に足す。文書 `docs/tui.md` と英語版
- [ ] 5.4 テスト: 写す文字列 (セクション 1〜4・レビューの画面の各タブ)・PR が無い・入力欄では字として入る・送る前の確認の `y` は承認のまま・下の帯の y/N の確かめ (`yugao tui acme/api#52` の起動直後の「head を取ってきます」を含む) の間は `y`・`Y` が「はい」で写さない・題に制御文字のある PR でも写すのは組んだ文字列だけ
- [ ] 5.5 archive (`yugao-coder.md` の 6.)
