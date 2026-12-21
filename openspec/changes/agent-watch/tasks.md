# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。7 つの段に分け、1 段 1 PR にする (段ごとに担当を替える。順は design.md 13 章)。#240 (`mcp-tool-groups`) の段 1 を main に入れてから始める (design.md 1.3)。マイグレーション 26 は段 3 だけが持つ。段 6 は #240 の段 2 の後。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 頼みごとの絞りと戻す (#242、design-wait.md 3・4 章)

- [x] 1.1 `internal/app/requests.go`: `WaitRequests` に絞り `RequestFilter{Change string; Lane review.Lane}` を足す (`change` は待つ前に `q.changeID` で引く、`look` の `keep` で変更とレーンを見る。変更のレーンは `listRequests` が引く `tx.Change` から)。`internal/app/agent.go` の面のメソッドの形を合わせ、`internal/archtest/agentface_test.go` の固定を直す。`listRequests` は今 `keep(r)` を変更を引く前に呼ぶので、レーンを見るために変更を先に引く (か `keep` に変更を渡す) 順に直す。`change` を省いたときは絞らない (`changeIDOf("")` の今のブランチの変更を使わない)
- [x] 1.2 `internal/domain/review/request.go`: `FinishRelease` (`State()` は `RequestQueued`)、`ErrRequestReleaseNote`・`ErrRequestReleaseMade` (文は design-wait.md 4.1)
- [x] 1.3 `internal/store/request.go`: `ReleaseRequest(id, by, note, now) (bool, error)` (`state = 'taken' AND taken_by = ? AND updated_at <= taken_at` の条件付き更新で `queued`・`taken_at` を NULL・`taken_by` は残す・`result_note`・`updated_at`)。`TakeRequest` は `taken_by` を上書きする (今のまま)。`internal/app` の `Tx` のポートに足す
- [x] 1.4 `internal/app/requests.go` の `Finish`: `release` の枝 (`note` が要る・`commit` を断る・Tx の中で `updated_at > taken_at` (受け取ってから動いた) を断る・`ReleaseRequest`。出来事は出さない)。`WaitRequests` は絞りが無いとき、戻された `queued` (`taken_by` が残るもの) を返さない。`readmodel.Request` に `ReleasedBy` (`released_by,omitempty`) を足し、`queued` のときは `TakenBy` を空にして写す
- [x] 1.5 `internal/app/requests.go` の `Review.Request`: `RequestInput.Lane` を足し、変更のレーンが空なら付ける (Q5)。`internal/tui/ask_agent.go` の `submit` が TUI のレーンを渡す
- [x] 1.6 `internal/mcpserver/tools.go`: `WaitRequestInput` に `Change`・`LaneArg`、`waitForRequest` で `s.face(ctx, in.Repo, Target{Change: in.Change}, false)` と絞り (起動の `Server.Lane` は使わない)。`text_tools.go` の `dWaitForRequest`・`dFinishRequest` (design.md 1.2 の字数)、`text_schema.go` の `result` の説明に `release`
- [x] 1.7 `internal/cli/requests.go`: `agentWait` に `[<change>]` (`cobra.MaximumNArgs(1)`) と `--lane` の印 (`internal/cli/lane.go` の絞りの印。`YUGAO_LANE` は読まない)、`agentFinish` の `--result release`。`text_help_agent.go` の文
- [x] 1.8 `internal/tui`: 頼みごとの行と概要の `@` の箱で、`queued` かつ `result_note` ありを「戻されました (agent の申告: …)」 (`dash_approvals.go`・`ask_agent.go`)
- [x] 1.9 `cmd/yugao/parity_test.go`: `wait for what the user asked the agents` の行の文
- [x] 1.10 文書: `docs/mcp.md`・`docs/agents.md` (自分の変更だけを見張るなら `change`・戻す)・`docs/cli.md`・`docs/tui.md` (戻された頼みごと) と `docs/en/`
- [x] 1.11 テスト: design-wait.md 3.4・4.5

## 2. 会話の発言を待つ (#241、design-wait.md 2 章)

- [x] 2.1 `internal/store/agent.go`: `Messages` を位置 (`rowid`) から読む内向けの `MessagesAfterRow(change, row)` と、`after` の id から位置を引く `MessageRow(change, id)`・最後の位置を引く `LastMessageRow(change)`。`internal/app` の `ReadTx` のポートに足す
- [x] 2.2 `internal/app/converse.go`: `Query.WaitMessages(ctx, viewer, changeRef, after, timeout)` (`pollUntil`、ユーザーの発言があれば返す、`Status`・`Cursor`)。`MaxMessageWait = 600 * time.Second`。面 (`agent.go`) と `agentface_test.go`。review-layout の段 4 が先に main に入っていれば `thread` も渡し、そのスレッドの人の `say` だけで返す (届かないスレッドの発言では起きない。design.md 1.4)
- [x] 2.3 `internal/readmodel/conversation.go`: `Messages.Status` (`said`・`timeout`、`omitempty`)・`Messages.Cursor` (`omitempty`)
- [x] 2.4 `internal/mcpserver/tools.go`: `ListMessagesInput.WaitSec *int`、`listMessages` で `wait_sec` > 0 のときだけ枠を取って `WaitMessages`。`server.go`: 枠の鍵を `"wait"` にまとめ (`tools.go`・`events.go` の 4 か所)、`tTooManyWaits` の文 (design-wait.md 2.4)。`text_tools.go` の `dListMessages`、`text_schema.go` の `wait_sec` の説明
- [x] 2.5 `internal/cli/agent.go`: `messages` に `--wait <秒>` (時間切れは `ExitTimeout`)。`text_help_agent.go`
- [x] 2.6 `cmd/yugao/parity_test.go`: `read the conversation with the agent` の行に待ちの文
- [x] 2.7 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/usecases.md` (変更ごとのエージェントが `list_messages` の `wait_sec` で見張り `post_message` で返す例) と `docs/en/`
- [x] 2.8 テスト: design-wait.md 2.5

## 3. マイグレーション 26 と一言で頼む `ask` (#243、design.md 6 章・design-ask.md 5 章)

- [x] 3.1 `internal/store/schema.go`: マイグレーション 26 (design.md 6 章。`ask` の CHECK と `message_reads`。`message_reads` を使うのは段 4)。`internal/store/migrate_26_test.go` (新)
- [x] 3.2 `internal/domain/review/request.go`: `RequestAsk`、`ValidRequestKind`、`NewRequest` (`ask` は PR の有無と役割 (自分の PR か他人の PR か) を見ない・スレッドを断る・空の一言を断る)、文 `ErrRequestAskNote`・`ErrRequestAskThreads`。`internal/domain/review/event.go` の `request_kind` の確かめに `ask`
- [x] 3.3 `internal/store/request.go`・`events.go`: 読むときの種類の確かめに `ask` (`ValidRequestKind` を使っていれば何もしない)
- [x] 3.4 `internal/tui/ask_agent.go`: `askable` (PR の前でも開ける)、`fill`・`view`・`press`・`step` に `a`、見出しの「PR の前」、`reqKindWord`、概要の箱の `@a`。`dash_approvals.go` の `dashAsk`・`dashAskBox` (PR の前の変更のある行)。PR の前の頼みごとの行は `#0` と出さず題で出す (`crossRequests` の `pr_number` が 0)
- [x] 3.5 `internal/mcpserver/text_tools.go`: `dWaitForRequest`・`dTakeRequest` の `kind` の並びに `ask`。`internal/cli/text_help_agent.go`
- [x] 3.6 文書: `docs/tui.md` (`@` の画面と `a`)・`docs/agents.md`・`docs/mcp.md` と `docs/en/`
- [x] 3.7 テスト: design-ask.md 5.4 と design.md 6 章のマイグレーション

## 4. 未読と返事待ち (#246、design-status.md 11 章。段 3 と同じリリースに入れる)

- [x] 4.1 `internal/domain/actor/actor.go`: `OpReadConversation` (`KindUser`)。`actor_test.go` の表
- [x] 4.2 `internal/store/agent.go`: `ReadConversation(change, upTo) (bool, error)` (進めるときだけ書く)・`ConversationMarks(change)` (未読の数・返事待ちの時刻・`read_at`。未読は `kind = 'say'` のエージェントの発言だけ)。`internal/store/readonly.go`: `crossColumns` に `agent_messages` (`change_id`・`author`・`kind`・`created_at`) と `message_reads`、`crossCounts` で変更ごとに数える。`internal/app` のポート
- [x] 4.3 `internal/app/converse.go`: `Review.ReadConversation`。`app.Query.Overview` に `Unread`・`AwaitingSince`・`ReadAt`。`internal/domain/review` の `CrossChange` に 2 つの欄
- [x] 4.4 `internal/readmodel`: `Overview`・`CrossRow`・`TheirsRow` (`CrossRowOf`)・`DashRow` に 2 つの欄、`DashRows` で写す
- [x] 4.5 `internal/tui/agent.go`: `gotConv` のあと、agent タブが上で最後のエージェントの `say` が `Overview.ReadAt` より後のときだけ `ReadConversation`。結果は読み直しをしない `readMsg` で受ける (`doneMsg` を通さない、design-status.md 11.2)。見出しの下の行。`dash.go` の行の印、`glyph.go` の置き換え。`ports.go` の interface
- [x] 4.6 `cmd/yugao/parity_test.go`: 行 (TUI だけ、`why`: 人の読んだ印)
- [x] 4.7 文書: `docs/tui.md` (印の意味と既読になる時) と `docs/en/`
- [x] 4.8 テスト: design-status.md 11.6

## 5. 見張りの記録と表示 (#244、design-status.md 10 章。#240 の段 3 の後)

- [ ] 5.1 `internal/approvalkey/agentwatch.go` (新): `AgentWatchFile`・記録の型・`Mark`・`Read` (0600・`filelock`・`safefile`・64 KiB・64 件・10 秒の間引き)
- [ ] 5.2 `internal/app/watch.go` (新): ポート `WatchLog`・`Watch`・状態の決め方 `WatchState` (design-status.md 10.3)。`Query.WaitRequests`・`Query.Wait`・`Query.WaitMessages` の頭と終わりで記録 (nil なら何もしない)
- [ ] 5.3 `internal/wire`: `WatchLog` の実装を渡す (`agent_seen.go` の隣、`scope` は `repo_meta` の `owner/name`)。MCP の `[mcp] repos` の面と CLI の面の両方
- [ ] 5.4 `internal/app` の `Status` (`get_status`・`status`) に `Watchers` の読み (読むだけ)。`internal/mcpserver`: `get_status` の `watchers: true` と `dGetStatus` に 1 文 (#240 の段 3 の上限の中、design.md 1.2)。`internal/cli/status.go`: `--watchers`。`internal/readmodel` の `Watcher`
- [ ] 5.5 `internal/tui`: agent タブの見出しの下の行 (`agent.go`)、ダッシュボードの上の行 (`dash.go`)、`f` の画面のレーンの欄の印 (`dash_filter.go`)。ファイルの読み直しは 1 秒の見回りで `Lstat` が変わったときだけ
- [ ] 5.6 `cmd/yugao/parity_test.go`: `get_status` と `status` の行の文に見張りを足す
- [ ] 5.7 文書: `docs/tui.md`・`docs/cli.md`・`docs/agents.md`・`docs/usecases.md` (見張りの見え方) と `docs/en/`
- [ ] 5.8 テスト: design-status.md 10.6

## 6. `tui open` のタブ (#245、design-status.md 12 章。#240 の段 2 の後)

- [x] 6.1 `internal/tuiopen/tuiopen.go`: `Place.Tab`、要求の `tab`。`server.go` の確かめ (`agent` だけ)。呼ぶ側で古い TUI の断りを `old_tui` に
- [x] 6.2 `cmd/yugao/tui_open.go`: `--tab` と組み合わせの断り (終了コード 2)。`text_help.go`
- [x] 6.3 `internal/mcpserver/openintui.go`: `OpenInTUIInput.Tab`、組み合わせの断り (`web: true` を含む)。`text_tools.go` の `dOpenInTUI` (design.md 1.2)、`text_schema.go`
- [x] 6.4 `internal/tui/remote.go`・`remote_keys.go`: `RemotePlace.Tab`、印の文、`ctrl+o` で agent タブ
- [x] 6.5 文書: `docs/tui.md`・`docs/mcp.md`・`docs/cli.md` と `docs/en/`
- [x] 6.6 テスト: design-status.md 12.4

## 7. 出来事のレーン (#250、design.md 14 章。段 1 の後)

- [x] 7.1 `internal/store/events.go`: `EventChanges` の SELECT に `lane` (`review.LaneOf` を通す)。`internal/domain/review/event.go` の `EventChange.Lane`。`internal/app/events_write.go` のコメント「The lane is not in the event」を「行には持たず、読むときに引く」に直す
- [x] 7.2 `internal/readmodel` の出来事の行 (`EventLine`) に `lane` (`omitempty`) と注記 (照合の鍵だけに使う)。`internal/wire/events.go` が写す。`yugao events` と `list_events` は同じ型のまま
- [x] 7.3 文書: `docs/cli.md`・`docs/mcp.md` の出来事の行の欄 (照合の鍵としてだけ使う)、`docs/usecases.md` (hub がレーンで起こす例) と `docs/en/`
- [x] 7.4 テスト: design.md 14.3
- [ ] 7.5 archive (最後の段のあと、`.claude/agents/yugao-coder.md` の 6.)
