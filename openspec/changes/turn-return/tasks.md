# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段・PR 1 本。文書は日本語版と英語版を同じコミットで。

## 1. 自動で戻す (design.md 2・3 章)

- [ ] 1.1 `internal/domain/review/review.go`: `Round.Returned`、`Change.ReturnTurn`。`RequestReview`・`TakeBack` は変えない
- [ ] 1.2 `internal/app/turn.go` (新): `returnTurn(tx, by, id, now)`。`loadView` と `review.NeedsAgent` で返事待ちを数え、`UpdateRound`・`UpdateChange`、agent のときだけ `approvalQueued`
- [ ] 1.3 `returnTurn` を呼ぶ: `review.go` の `Reply`・`Resolve`、`addressed.go` の `MarkAddressed`、`converse.go` の `sayOnThread` (agent のとき。同じ `Mark` の送り直しでは呼ばない)、`reply.go` の `DraftReplyFor` (agent のとき。全部を書いたあとに 1 回)、`rewrite.go` の `DraftRewrite` と、受け入れでスレッドを解決する所、`requests.go` の `Finish` (`release` を除く)・`Cancel`
- [ ] 1.4 `query.go` と `board.go` の `Overview` (`LastClosedRound` でまとめを読む 2 か所): `Returned()` ならまとめ無し。`readmodel.BoardItem` に `Returned bool` (`json:"-"`) を足し、`board.go` の `boardItem` で、人の番で今のラウンドが `Returned()` のときに真にする
- [ ] 1.5 テスト
  - `internal/domain/review` `-run TestReturnTurn`: 番・状態・自分の変更か・返事待ちの数の組み合わせの表。`ReviewedOID` と `Round` が動かない
  - `internal/app` `-run TestTurnReturns`: 1.3 の操作ごとに、2 件のうち 1 件では戻らず 2 件目で戻る。渡したあとに足したスレッド・書き足した文・開いている頼みごと・`release` では戻らない。変更全体と題・本文のスレッドを数える。`refresh` で trailer を結んだだけ・`add_comment`・スレッドに付かない `say` では戻らない。ほかの人の PR と `published` では戻らない。`approval_queued` は agent のときだけ 1 行。戻ったあとも確認の画面の ⚠ が残る。承認待ちの一覧・Web の画面・`status` にあなたの番として出る
  - `internal/app` `-run TestTurnReturnsRace` (`-race`): 2 つの agent の最後の答え、`HandOff`・`TakeBack` との同時。ラウンドは 1 度だけ閉じ、番とラウンドが食い違わない
  - `internal/app` `-run TestWaitAfterReturn`: 戻ったあとの `Wait` は時間切れまで待ち、次の `HandOff` で `your_turn`

## 2. あとから来る `request_review` (design.md 5 章)

- [ ] 2.1 `internal/domain/review/review.go` の `AddRequest`
- [ ] 2.2 `internal/app/review.go` の `RequestReview`: 先の読みと書くトランザクションの両方で「番が agent / 戻したラウンドに 1 回 / 1 つ前のラウンドのまとめ」を分ける。前のラウンドは `LastClosedRound` で読み、番号が今の 1 つ前かを確かめる
- [ ] 2.3 `internal/cli/review.go` の `reviewRequest` の文 (結果の番が agent のとき)、`text_help_review.go`、`internal/mcpserver/text_tools.go` の `dRequestReview` と `testdata/names_off.golden.json`
- [ ] 2.4 テスト
  - `internal/app` `-run TestLateRequest`: 1 回だけ受ける・2 回目は断る・`T` のあとと PR のあとは断る・まとめと head とレーンが入る。次のラウンドを渡したあと、前のスレッドに `mark_addressed` をしてから頼んでも、まとめは前のラウンドに入り、番は agent のままで、次の `Wait` が新しいスレッドを `needs_agent: true` で返す。もう 1 度呼ぶと今のラウンドを閉じる。返事待ちが無ければ 1 回目で閉じる
  - `internal/mcpserver`・`internal/cli`: 戻ったあとの `request_review` の結果の形と `next_action`、CLI の文 (日英)、`TestTextBudget`

## 3. 取り戻して進める (design.md 1.2・4 章)

- [ ] 3.1 `internal/app/review.go`: `TakeBackRound`、`HandOff` の中身を分けて `HandOffAgain`、`ErrRoundMoved`。`internal/tui/ports.go` の interface と `fake_test.go`
- [ ] 3.2 `internal/tui/publish.go` の `publishOverviewKey` の `P`・`S`、`overview.go` のほかの人の PR の `S` と `askHandOff`: 番のほかの理由を先に見てから `askTakeBack` (新、`overview.go`)。`y` は `track` した `doneMsg` の `then` で `prepare`・`prepareRespond`・`prepareReview` (別の変更に移っていたら呼ばない)。`ErrRoundMoved` のときは読み直す
- [ ] 3.3 `askTakeBack` の入り口: `m.remoteConfirm` が空でないときと、`internal/tui/group.go` の `enterItem` から開いたときは、今の文で断る。`internal/tui/dash_results.go` の `dashSendRow`・`dashSendFrom`・`dashCanSend` は、外から頼まれたとき (`band`) だけ agent の番を断る
- [ ] 3.4 `internal/tui/tui.go` の `gotBoard`: `Returned` の知らせ、あとから頼まれた知らせ (同じラウンドで `Returned` が真から偽になったとき)、`tookBack` は書く前に付け、取り戻していなければ `after` で外す。文は `text_read.go`・`text_frame.go`、`?` の説明
- [ ] 3.5 テスト
  - `internal/app` `-run 'TestTakeBackRound|TestHandOffAgain'`: ラウンドが同じ・番が戻っていた・渡し直されていた。渡すものが無ければ何も変わらない。渡し直しで `ReviewedOID` が動かず、番が戻っていたときは動く
  - `internal/tui` `-run TestAskTakeBack`: `P`・`s`・`S` (返信とレビュー) の確認の文 (日英)、`y`・`Y`・ほかのキー、`y` の前に番が戻った・渡し直された、送っている途中と渡すもの無しでは聞かない、確認の画面が開かないときも番は人、渡した時刻が無いときの文、ダッシュボードの `S`。外から頼まれた `S` (ダッシュボードの行は人の番のままで、開いた変更は agent の番) と、組の画面の `enter` (`P` と `S` の件) は、聞かずに断り番も変わらない
  - `internal/tui` `-run TestBannerReturned`: 2 つの知らせの文、取り戻したあとに次の頼みの知らせが隠れない
  - 今の「agent の番なら断る」テスト: `internal/app` の側は残し、`internal/tui` の側を新しい決まりに直す

## 4. 文書と仕上げ

- [ ] 4.1 `docs/workflow.md` (番の説明。案を受け入れたあと、`wait_for_review` で待つ agent には `s`)・`docs/tui.md` (概要のキーと知らせ)・`docs/cli.md`・`docs/mcp.md` (`request_review`、`approval_queued` が 1 つのラウンドで 2 行出うること)・`docs/agents.md` (`request_review`)・`docs/troubleshooting.md` (`P`・`S`・`M` の項。`M` は `T` で取り戻す)、`docs/en/` の同じ所
- [ ] 4.2 `docs/design/aggregates.md` の変更の 4 と ADR 0104 に、自動で戻す決まり
- [ ] 4.3 デザインカンプの該当の画面 (概要の知らせ・確認の行) との照合。場所はリーダーから受け取る
- [ ] 4.4 archive と `npm run -s spec:validate`
