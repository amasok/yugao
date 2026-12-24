# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段・PR 1 本。文書は日本語版と英語版を同じコミットで。

## 1. 決まりと保存 (design.md 2〜4 章)

- [x] 1.1 `internal/domain/actor/actor.go`: `OpWithdrawDraft` (KindAgent)・`OpRestoreDraft` (KindUser。`user:web`・`user:chrome` はできない)、`Ops`・`table`・`theirsOnly`。表の固定テスト
- [x] 1.2 `internal/domain/review/withdraw.go` (新): `WithdrawnDraft`、`ValidateWithdrawReason`、条件 3〜9 の `CheckWithdrawable(reply, thread, change, request, by, restored, inFlight)` と、条件ごとのエラー (日英)、戻すときの `CheckRestorable`
- [x] 1.3 `internal/store/schema.go`: 移行 34。`internal/store/withdrawn.go` (新): `PutWithdrawn`・`Withdrawn(replyID)`・`WithdrawnOfChange(changeID, limit)` (全体の件数も返す)・`MarkRestored`、元の値のまま入れ直す `PutBackReply`。大きさと書き手の読み方は `proposal.go` に合わせる。`review.go` の `DeleteThread` に表を足す
- [x] 1.4 `internal/app/app.go` の `Tx`・`ReadTx`、`internal/app/withdraw.go` (新): `Review.WithdrawDraft`・`Review.RestoreDraft`・`Query.WithdrawnDrafts` (人だけ)。`converse.go` の `AcceptSeen`・`EditAccept`・`Discard`: 案が無く、`seenVersion` と同じ版でまだ戻していない取り下げた案があれば `ErrDraftWithdrawn`。`review.go` の `DeleteDraft`: 戻していない案のあるスレッドを消さない
- [x] 1.5 テスト
  - `internal/domain/review` `-run TestCheckWithdrawable`: 条件 3〜9 を 1 つずつ外した表。head の記録なし・時刻が同じ・別の書き手・同じ頼みごと (時刻が前でも)・別の変更の頼みごと・`ask` の頼みごと・終えた頼みごと
  - `internal/store` `-run 'TestMigrate34|TestWithdrawn'`: 33 からの移行で今の行が残る。CHECK (大きさ・書き手)。スレッドを消すと行も消える
  - `internal/app` `-run TestWithdrawDraft`: 断ったときは `gh_replies`・頼みごと・表のどれも変わらない。GitHub のスレッド・会話のスレッド・自分の PR・閉じた変更 (頼みごとは `taken` のまま)・人の下書き・受け入れた案・直した案・同じ頼みごとで置いた案・書き直した案は断る。取り下げたあとの `release` は断り、`finish_request` は通る。番とスレッドの状態が動かない
  - `internal/app` `-run TestRestoreDraft`: 元の値のまま戻る。受け入れたことにならない。新しい案・解決済み・閉じた変更・100 件で断る。戻した案は書き直したあとも取り下げられない。agent・`user:web` は戻せない
  - `internal/app` `-run TestWithdrawRace` (`-race`): 取り下げと `AcceptSeen`・`EditAccept`・`Discard`・`Cancel`・取り下げ・戻すの同時。案は `gh_replies` か `withdrawn_drafts` のどちらか 1 つにだけある

## 2. ほかの所での見え方 (design.md 5 章)

- [x] 2.1 `internal/app/review_send.go` の `localReview`: 前のレビューの承認のあとに取り下げ、戻していない件数の注意。文は `text_send.go`。概要の件数は `query.go` の `Overview` で同じ数え方をし、`internal/tui/theirs.go` の `theirsLines` で出す
- [x] 2.2 `internal/readmodel`: `WithdrawnDraft` (TUI だけ)、`Thread` に戻していない案がある印、`ReplyDraft` に「戻した案」の印 (戻したときの版のままのとき。どちらも `json:"-"`)。`internal/app/query.go`・`board.go` で付ける
- [x] 2.3 テスト: `internal/app` `-run 'TestWithdrawnNotSent|TestWithdrawnCounts'`: 確認の画面・送り出し・組・ダッシュボードの数・`status`・`list_drafts` に出ない。画面を開いたあとに取り下げた案を選んで送ると `ErrChanged`、外していても、件数を見せるまで送れない。注意は、取り下げたあとに head が動いても残り、戻すと減り、レビューの送り出しを承認すると消える。概要・確認の画面・Web・`approval show` の件数が同じ。エージェントの読み口 (`AgentQuery` の全部) に文と理由が出ない

## 3. エージェントの道具 (design.md 7 章)

- [x] 3.1 `internal/app/agent.go`: `AgentReview.WithdrawDraft`。`internal/archtest/agentface_test.go` の一覧
- [x] 3.2 `internal/mcpserver/tools.go`: `DraftReplyInput` の `Discard`・`Reason`、`draftReply` の分岐と一緒に渡せない組のエラー。`text_schema.go`・`text_tools.go` (`dDraftReply` を日英 1,000 字以内に縮める・`dTakeRequest`)・`testdata/names_off.golden.json`・`descLimits`
- [x] 3.3 `internal/app/requests.go` の `RequestTaken`: `old_drafts`・`old_drafts_hint`。`internal/readmodel/request.go`・`text.go`。条件は 1.2 の `CheckWithdrawable` を使う。`tools.go` の大きさの上限に数える
- [x] 3.4 `internal/cli/thread.go` の `draft-reply`: `--discard`・`--reason`・`--reason-file`。`text_help_thread.go`・`text_help_agent.go`、`agent.go` の `take`
- [x] 3.5 テスト
  - `internal/mcpserver` `-run 'TestDraftReplyDiscard|TestTextBudget'`: 必須の引数、一緒に渡せない組、結果の形、制御文字・NUL・1,025 バイトの理由、説明の字数
  - `internal/cli` `-run TestDraftReplyDiscard`: MCP と同じ形。引数の組。人向けの出力
  - `internal/app` `-run TestTakenOldDrafts`: 条件を満たすものだけが出る。ほかの書き手の案・戻した案・`ask` の頼みごとでは出ない。読めないときも受け取りは返る

## 4. 画面 (design-screen.md)

- [x] 4.1 `internal/tui/ports.go`・`fake_test.go`: `RestoreDraft`・`WithdrawnDrafts`。`agent.go` の `loadConv`・`gotConv` で読む
- [x] 4.2 `internal/tui/agent_list.go`: 段 `stageWithdrawn`、`agentEntries`・`sectionTitle`・`agentMark`・`entryWhere`・`entrySecond`・`threadListLines`・`flowLines`。スレッドの数は `len(es) - 1` ではなく段で数える。`paneEntries` と `dash_peek.go` のプレビューでは段を出さない
- [x] 4.3 `internal/tui/agent.go`: `agentTab` に開いたかどうか、`key` の `u`・`z`・`enter`、`a`・`e`・`x`・`r` の断り、`keys`、`tConvHelp`。`tui.go` の `doneMsg` の読み直すエラーに `ErrDraftWithdrawn`
- [x] 4.4 `internal/tui/threadcard.go`: 案の無いスレッドの灰色の 1 行、枠の「戻した案」
- [x] 4.5 テスト: `internal/tui` `-run TestWithdrawn`: 幅 146・100・80 と日英の画面、畳む・開く・戻す・戻したあとの選んだ行、戻して捨てたあとの古い画面の `a` では取り下げの文を出さない、`reqFilter`、ほかの行の `u`、1 つのスレッドに 2 件と会話があるときの `j`/`k`、プレビューで段が出ない、取り下げ 0 件で段が出ない、理由の制御文字と長い 1 行、取り下げられた案の `a`・`x` で読み直す、`e` の保存を断られても打った文が残る。キーの案内の全部の場所のテスト (幅 80 で 1 行)

## 5. 文書と仕上げ

- [x] 5.1 `docs/tui.md` (agent との会話)・`docs/mcp.md` (`draft_reply`・`take_request`・ほかの人の PR)・`docs/cli.md`・`docs/agents.md` (ほかの人の PR を読む)・`docs/usecases.md` (チームメイトの PR)、`docs/en/` の同じ所
- [x] 5.2 `docs/design/aggregates.md` (下書きの状態の図)・`glossary.md` (取り下げ・戻す)、ADR 0121 を「採用」にし、ADR 0101 の表と 0104 の 5 に注記
- [x] 5.3 デザインカンプ (agent タブ・レビューの確認の画面) と描いた画面を照合する
- [ ] 5.4 `openspec archive withdraw-proposals`
