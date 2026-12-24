# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段・PR 1 本。文書は日本語版と英語版を同じコミットで。

## 1. 決まりと保存 (design.md 2〜4 章)

- [x] 1.1 `internal/domain/actor/actor.go`: `OpDecideWithdraw` (`user:tui` だけ。`OpRestoreDraft` と同じ絞り方)、`Ops`・`table`・`theirsOnly`。表の固定テスト
- [x] 1.2 `internal/domain/review/withdraw.go`: `WithdrawSuggestion`・`SuggestionSeen`・`Same`、`CheckSuggestable(Withdrawal)` (`Withdrawal` に「もう付けた・残すと決めた」を足す)、`SuggestionStands`、エラーの組 (`ErrSuggested`・`ErrSuggestionKept`・`ErrSuggestionMoved`)、`tWithdrawPicked` の文、`WithdrawnDraft.ByUser` (`ToldAfter`・`WithdrawnSince` は変えない)
- [x] 1.3 `internal/store/schema.go`: 移行 35。`internal/store/suggestion.go` (新): `Suggestion(replyID)`・`HasSuggestionRow`・`HasWithdrawnRow` (形を問わない `EXISTS`)・`PutSuggestion`・`DecideSuggestion`。読み方は `withdrawn.go` に合わせる。`withdrawn.go` の `withdrawnCols`・`scanWithdrawn` に `ByUser`、`review.go` の `DeleteThread` に表を足す
- [x] 1.4 `internal/app/app.go` の `Tx`・`ReadTx`、`internal/app/withdraw.go`: `WithdrawDraft` の分岐 (返り値に提案かどうか)、`standingSuggestions(tx, c)`、`Review.TakeSuggestions`・`Review.KeepSuggested`、`Query.WithdrawSuggestions` (人だけ)、`withdrawnTold` と `seenReply` で `ByUser` を除く
- [x] 1.5 テスト
  - `internal/domain/review` `-run 'TestCheckSuggestable|TestSuggestionStands'`: 条件を 1 つずつ外した表。受け入れた時刻が頼みごとより後でも通る。人が直した案・別の書き手・今の head・head の記録なし・同じ頼みごと・戻した案・2 回目・残すと決めた案・解決済みは断る
  - `internal/store` `-run 'TestMigrate35|TestSuggestion'`: 34 からの移行で今の行が残る。CHECK (大きさ・書き手・決定)。形の違う行・上限を超える理由・制御文字の id は無いものになる。スレッドを消すと行も消える
  - `internal/app` `-run TestSuggestWithdraw`: 付けても `gh_replies`・番・スレッドが変わらない。断ったときは何も変わらない。そのあとの `release` は断り、`finish_request` は通る
  - `internal/app` `-run 'TestTakeSuggestions|TestKeepSuggested'`: まとめて・1 件。1 件でも違えば全部そのまま。送信中・閉じた変更は断る。取り下げた案は `RestoreDraft` で受け入れ待ちに戻り、エージェントはもう取り下げも提案もできない。件数の注意に数えない。人が取り下げた案だけの変更で `WithdrawnOfChange` が全件と正しい件数を返す。形の違う `withdrawn_drafts` の行がある案は提案にならず、ほかの案の `w` は通る。送信中でも残せる。`agent:*`・`user:web`・`user:chrome` は断る
  - `internal/app` `-run TestSuggestRace` (`-race`): `discard` と `AcceptSeen`・`EditAccept`・`DeleteReply`・`TakeSuggestions`・`Cancel` の同時。案は `gh_replies` か `withdrawn_drafts` のどちらか 1 つにだけある

## 2. 送る前の確認と承認 (design.md 5・6 章)

- [x] 2.1 `internal/readmodel/reviewsend.go` の `ReviewItem.Suggested`、`internal/app/review_send.go` の `localReview` (行ごとの提案と、先頭の注意)・`reviewPlan.build` (見せていない提案があれば `ErrChanged`)、`internal/app/publish.go` の `Publish.Retry` (`ErrRetrySuggested`)、`internal/app/text_send.go` の文
- [x] 2.2 `internal/readmodel/readmodel.go` の `ReplyDraft.WithdrawSuggested`・`conversation.go` の `DraftItem.WithdrawSuggested`、`internal/app/query.go` (`changeView`)・`converse.go` の `draftItemOf`・`board.go` の `Overview` の件数 (`internal/readmodel/board.go`)
- [x] 2.3 `internal/readmodel/approval.go` の `ApprovalSend.WithdrawSuggested` (`approval_test.go` の欄の表も)、`internal/webui/assets/app.js` の行の印と文の組
- [x] 2.4 テスト
  - `internal/app` `-run TestApproveSuggested`: 画面を開いたあとに付いた提案は、行を入れていても外していても `ErrChanged` で何も積まない (TUI・組・Web の 3 つの道)。別の画面で残すと決めたものは断らない。見せた提案は承認でき、送ったあと概要の件数が消える。外して承認した行はメモになり提案が残るが、件数に数えない。初めの選びは変わらない。head が動いても消えない
  - `internal/app` `-run TestRetrySuggested`: GitHub に断られて失敗した送り出しの下書きに提案が付くと、`Retry` は断り偽の GitHub に何も届かない。残すと決めると送り直せる。取り下げると送り直しても届かない
  - `internal/app` `-run TestSuggestedReads`: エージェントの読み口 (`AgentQuery` の全部と `approval show`) に理由が出ない。印は出る
  - `internal/webui` `-run TestSuggestedMark`: 行の印。ページを開いたあとに付いた提案は、承認を始める所 (`begin`) から通して止まる

## 3. エージェントの道具 (design.md 8 章)

- [x] 3.1 `internal/mcpserver/tools.go` の `draftReply`、`text_schema.go` の `sWithdrawDraft`、`text_tools.go` の `dDraftReply` (日英 1,000 字以内)・`dTakeRequest`、`testdata/names_off.golden.json`
- [x] 3.2 `internal/app/withdraw.go` の `oldDrafts`、`internal/readmodel/withdrawn.go` の `OldDraft.Accepted`、`text.go` の `tOldDrafts`・`tOldDraftsCLI`
- [x] 3.3 `internal/cli/thread.go` の `draft-reply` の出力、`text_out.go`・`text_help_thread.go`
- [x] 3.4 テスト: `internal/mcpserver` `-run 'TestDraftReplyDiscard|TestTextBudget'`・`internal/cli` `-run TestDraftReplyDiscard`・`internal/app` `-run TestTakenOldDrafts`: 提案と取り下げの結果の違い、2 回目・残したあとの断り、`accepted`、提案済みが `old_drafts` に出ない

## 4. 画面 (design-screen.md)

- [x] 4.1 `internal/tui/ports.go`・`fake_test.go`、`agent.go` の `loadConv`・`gotConv`・`askThread`・`current` (スレッドの id から提案の行を選ぶ。開いたときの 1 度だけ)
- [x] 4.2 `internal/tui/suggested.go` (新): 段の行・右の流れ・キー (`withdrawn.go` の形に合わせる)。`agent_list.go` の `stageSuggested`・`agentEntries`・`sectionTitle`・`agentMark`・`threadListLines`・`flowLines`、`agent.go` の `key`・`keys`・`tConvHelp`、`withdrawn.go` の `withdrawnFlow` (あなたが取り下げ)、`tui.go` の `doneMsg` の読み直すエラー
- [x] 4.3 `internal/tui/sendall.go`: `listLines`・`textLines`・`keys`・`key` (`w`・待つキー)・`approve` (確かめ)・`dropFailed` (知らせを残す)・`ErrSuggestionMoved` での `again`、`help_screens_text.go` の `tSendAllHelp`。`group.go` の `preparedLines` と `cramped` の判定
- [x] 4.4 `internal/tui/theirs.go` の `theirsLines`、`threadcard.go` の 1 行
- [x] 4.5 テスト: `internal/tui` `-run TestSuggested`: 幅 120・80 と日英の画面、`w`・`x`・`u`・`e` と、押したあとの選んだ行、ほかの行の `w`、受け入れ待ちの案もある変更に `A` で来ると提案の行が選ばれる、提案の行とふつうの行が両方あるスレッドを `j` で通り抜けられる、`reqFilter` の `w` が見えている分だけに効く、古い画面の `w` は何も変えずに読み直す、送る前の確認の `w` のあとも入れ外し・送り方・種類が残る、古い `w` と読み直しの失敗、低い画面で本文が残る、概要の `r` の断り、`y` の確かめ (入れたときだけ・ほかのキーで戻る・待ち時間・低い画面・途中で増えたとき)、組の 1 回目の `y`、理由の制御文字と「あなた:」・長い 1 行、プレビューで段が出ない、提案 0 件で段も注意も出ない。キーの案内の全部の場所のテスト (幅 80 で 1 行)

## 5. 文書と仕上げ

- [x] 5.1 `docs/tui.md` (agent との会話・送る前の確認)・`docs/mcp.md` (見直しで古い案を取り下げる)・`docs/cli.md`・`docs/agents.md`・`docs/usecases.md`、`docs/en/` の同じ所
- [x] 5.2 ADR 0122 (受け入れた案には取り下げの提案だけを許す)、ADR 0101 の表と 0121 の結果に注記、`docs/design/README.md` の一覧、`aggregates.md`・`glossary.md` (取り下げの提案・残す)
- [x] 5.3 デザインカンプ (agent タブ・送る前の確認) と描いた画面を照合する
- [x] 5.4 `openspec archive withdraw-accepted`
