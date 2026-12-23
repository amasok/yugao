# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。4 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。4 つがそろってからリリースする (段 2 だけでは、書いても agent が案を置けない)。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 題・本文のスレッドを立てて読む (画面なし、design.md 3・5 章)

- [x] 1.1 `internal/store/schema.go` の末尾: マイグレーション 32 (design.md 3.2 の全部)。`internal/store/review.go`: `threadCols`・`threadSelect`・`scanThread`・`threadArgs`・`InsertThread` に `about`・`about_quote` (`path` が無くても `start_line`・`line`・`outdated` を読む)、題・本文のスレッドの行を書く `MoveBodyThread` (新)。`internal/store/body_text.go` (新): `BodyTexts`・`PutBodyTexts`。`internal/app/app.go` のポート
- [x] 1.2 `internal/domain/anchor/text_hunks.go` (新): `TextHunks(before, after)`。`internal/app/edit.go` の `lineDiff` の計算をここに移し、`lineDiff` はこれを使う (`maxDiffCells` も)
- [x] 1.3 `internal/domain/review/body_thread.go` (新): `BodyPlace`・`Thread.About`・`TextsDigest`・`FollowBody` (`anchor.Map` を使う純粋な関数。書き換わったときの置き場所は design.md 3.3)・`ErrBodyMoved`
- [x] 1.4 `internal/app/body_threads.go` (新): `bodyText`・`followBody`。`internal/app/query.go` の `loadView`・`Query.Thread`・`Query.Threads`: 読むときに写す。`internal/app/review.go` の `CommentInput` (`About`・`Base`)・`StartThread`・`threadPlace`・`checkNewThread`: 立てる
- [x] 1.5 `internal/readmodel/readmodel.go` の `Thread.About` と `FromThread`。1 件だけ読むときの今の `title`・`body`・`base`。`Overview` に同じ 3 つを `json:"-"` で (`internal/app/board.go`)。`internal/cli/thread.go` の場所の欄。`internal/mcpserver/text_tools.go` の `list_threads` の説明と `testdata/*.golden.json`
- [x] 1.6 `internal/app/requests.go` の `handLocalThreads`: 題・本文のスレッドを `fix` の対象にしない
- [x] 1.7 テスト: design.md 7 章の行の追随・マイグレーション・立てる・送らない

## 2. 本文の画面と概要の `c` (design-screens.md 1〜3・6 章)

- [x] 2.1 `internal/tui/bodyview.go` (新): `bodyView` (`title`・`keys`・`help`・`lines`・`under`・`key`)。行と枠の並び、カーソル・`V`・`}`/`{`・`z`/`Z`。枠は `threadcard.go` の `cardLines`、スレッドの上のキーは `threadtalk.go` の `threadKey`・`threadHints`。`a` のための「全部見えているか」はこの画面の行で決める (今の `readFirst` は差分の画面の行を見るので使えない)
- [x] 2.2 `internal/tui/input.go`: 題・本文の新しいスレッドの入力欄 (`openLineComment` の隣、`save` の `StartThread`)。断られたら打った文を残す
- [x] 2.3 `internal/tui/overview.go` の `overviewDesc`: 見出しの「c で書く」と「スレッド」の行。`internal/tui/github.go` の `ghOverviewKey` の `c`: PR の前は本文の画面、PR のあとは今のまま (貼る 1 行が無ければ案内)
- [x] 2.4 場所の欄: `threadcard.go` の `cardWhere`、`comments.go`・`agent_list.go`・`github.go`・`ask_agent.go` (`@f` の一覧から外す)。`d` の行き先: `agent.go` の `threadToDiff` と `comments.go` の `key`
- [x] 2.4b `internal/app/ask.go` の `askThread`: 題・本文のスレッドでは、題か本文のどの行の話か (部分・行・元の文) を質問の材料に入れる
- [x] 2.5 文: `internal/tui/text_body.go` (新)、`help_screens_text.go` の `tOverviewHelp` と本文の画面の help
- [x] 2.6 文書: `docs/tui.md` と `docs/en/tui.md` (キーの表と「本文の画面」)
- [x] 2.7 テスト: design-screens.md 7 章の描画・キー・概要の `c`

## 3. 書き換え案 (design.md 4・5 章)

- [x] 3.1 `internal/domain/review/rewrite.go` (新): `Rewrite`・`CheckRewrite` (`edit.go` の `ApplyEdit` の確かめを出して両方で使う)・`WriteRewrite`・`AcceptRewrite`・`EditRewrite`。`plan.go` の `ThreadPlan`・`ProposalVersion`・`versionOf` に題・本文・もとの指紋
- [x] 3.2 `internal/store/plan.go`: `planCols`・`scanPlan`・`InsertPlan`・`UpdatePlan`・`KeepVersion`・`ProposalVersions`
- [x] 3.3 `internal/app/rewrite.go` (新): `writeRewriteTx`・`Review.AcceptRewrite`・`Review.EditRewrite` (PR の前は `SetDescription`、PR のあとは `proposeEdit`。記録・出来事・解決まで 1 つの Tx)。`internal/app/reply.go` の `DraftReplyFor`・`internal/app/plan.go` の `writePlanTx`・`AcceptPlan`・`EditPlan`・`discardPlan`: 種類の違うスレッドと、受け入れた書き換え案の `x` を断る
- [x] 3.4 `internal/app/review.go` の `UpdateDescription`・`DiscardEdit`: 未解決の題・本文のスレッドがある間は agent を断る (Q4)
- [x] 3.5 `internal/readmodel`: `Plan.Rewrite`・`DraftItem.Rewrite` (`stale`、画面用の全文は `json:"-"`、1 件だけのときに JSON の欄へ写す)。`internal/mcpserver/tools.go` の `DraftReplyInput`・`draftReply`、`text_schema.go`・`text_tools.go`・`server.go` の instructions の 1 行、golden。`sDraftPlan`・`dDraftReply`・`dListEvents` に「書き換え案は受け入れた時点で入っている」の例外。英語の instructions と `dListEvents` は上限まで余りがほぼ無いので、今の文を削って入れ、詳しい例外は `dDraftReply`・`sDraftPlan` に寄せる (`budget_test`)。`internal/cli/thread.go` の `draft-reply` の `--new-title`・`--new-body-file`・`--base` と `text_help_thread.go`
- [x] 3.6 `internal/tui/threadcard.go` の `planItem`・`versionItems`: 書き換え案の枠 (説明・差分・変わらない行の数・⚠・もとの本文が変わったとき)。`internal/tui/agent.go` の `actOnProposal`・`threadtalk.go` の `threadProposals` (全文と指紋を写す)・`threadHints`: 本文の画面と agent のタブで `a`/`e`/`x`。`internal/tui/input.go` の `save`・`describes` と `splitDescription`: 題と本文を直して受け入れる欄 (上限は本文のもの)。`internal/tui/dash_results.go` の `dashResultWhole` と `dash_peek.go`: 書き換え案は全文とみなさない
- [x] 3.7 文書: `docs/tui.md`・`docs/mcp.md`・`docs/agents.md`・`docs/cli.md` と英語版
- [x] 3.8 テスト: design.md 7 章の案を置く・受け入れる・agent の口 (`cmd/yugao/parity_test.go` の行も)、design-screens.md 7 章の案 (ダッシュボードの `a` も)

## 4. 確認の画面と `E` (design.md 4.5、design-screens.md 4・5 章)

- [x] 4.1 `internal/readmodel`: `PublishPreview`・`EditPreview` に未解決の題・本文のスレッドの数、`PublishNotes` の 1 行と `approval.go` の `ApprovalOf`。`internal/app/approval_local.go` の `localPublish`・`internal/app/edit.go` の `editPreview`・`PrepareEdit` で数える
- [x] 4.2 `internal/tui/publish.go` の `key`・`keys`・`all`: `c`・戻ったときの `prepare` (`keepPub`)・`y` の確かめ。`text_publish.go` の案内の行
- [x] 4.3 `internal/tui/edit.go` の `key`・`all`: 同じ (`prepareEdit`)。開けない画面には出さない。`text_edit.go`。`internal/tui/group.go` の `groupGist`: 未解決の数
- [x] 4.4 `internal/webui`: 注意の 1 行が出ることだけを確かめる (口は足さない)
- [x] 4.5 文書: `docs/tui.md`・`docs/github.md`・`docs/workflow.md`・`docs/web.md` (注意の 1 行) と英語版
- [x] 4.6 テスト: design.md 7 章の PR のあと、design-screens.md 7 章の確認の画面と `E`、承認の指紋が変わらないこと
- [x] 4.7 仕上げ: `openspec validate body-threads --strict` で「Archive would refuse」が出ないことを確かめて archive

デザインカンプ (リポジトリの外) は、段 4 を取り込んだあとにリーダーが直す。
