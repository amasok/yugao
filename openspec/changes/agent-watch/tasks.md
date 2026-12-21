# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。6 つの段に分け、1 段 1 PR にする (段ごとに担当を替える。順は design.md 13 章)。#240 (`mcp-tool-groups`) の段 1 を main に入れてから始める (design.md 1.3)。マイグレーション 26 は段 3 だけが持つ。段 6 は #240 の段 2 の後。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 頼みごとの絞りと戻す (#242、design-wait.md 3・4 章)

- [ ] 1.1 `internal/app/requests.go`: `WaitRequests` に絞り `RequestFilter{Change string; Lane review.Lane}` を足す (`change` は待つ前に `q.changeID` で引く、`look` の `keep` で変更とレーンを見る。変更のレーンは `listRequests` が引く `tx.Change` から)。`internal/app/agent.go` の面のメソッドの形を合わせ、`internal/archtest/agentface_test.go` の固定を直す
- [ ] 1.2 `internal/domain/review/request.go`: `FinishRelease` (`State()` は `RequestQueued`)、`ErrRequestReleaseNote`・`ErrRequestReleaseMade` (文は design-wait.md 4.1)
- [ ] 1.3 `internal/store/request.go`: `ReleaseRequest(id, by, note, now) (bool, error)` (`state = 'taken' AND taken_by = ?` の条件付き更新で `queued`・`taken_by`/`taken_at` を NULL・`result_note`・`updated_at`)、`RequestHasDrafts(id) (bool, error)` (`gh_replies.request_id`)。`internal/app` の `Tx` のポートに足す
- [ ] 1.4 `internal/app/requests.go` の `Finish`: `release` の枝 (`note` が要る・`commit` を断る・Tx の中で `RequestHasDrafts` を見て断る・`ReleaseRequest`。出来事は出さない)
- [ ] 1.5 `internal/app/requests.go` の `Review.Request`: `RequestInput.Lane` を足し、変更のレーンが空なら付ける (Q5)。`internal/tui/ask_agent.go` の `submit` が TUI のレーンを渡す
- [ ] 1.6 `internal/mcpserver/tools.go`: `WaitRequestInput` に `Change`・`LaneArg`、`waitForRequest` で `s.face(ctx, in.Repo, Target{Change: in.Change}, false)` と絞り (起動の `Server.Lane` は使わない)。`text_tools.go` の `dWaitForRequest`・`dFinishRequest` (design.md 1.2 の字数)、`text_schema.go` の `result` の説明に `release`
- [ ] 1.7 `internal/cli/requests.go`: `agentWait` に `[<change>]` (`cobra.MaximumNArgs(1)`) と `--lane` の印 (`internal/cli/lane.go` の絞りの印。`YUGAO_LANE` は読まない)、`agentFinish` の `--result release`。`text_help_agent.go` の文
- [ ] 1.8 `internal/tui`: 頼みごとの行と概要の `@` の箱で、`queued` かつ `result_note` ありを「戻されました (agent の申告: …)」 (`dash_approvals.go`・`ask_agent.go`)
- [ ] 1.9 `cmd/yugao/parity_test.go`: `wait for what the user asked the agents` の行の文
- [ ] 1.10 文書: `docs/mcp.md`・`docs/agents.md` (自分の変更だけを見張るなら `change`・戻す)・`docs/cli.md`・`docs/tui.md` (戻された頼みごと) と `docs/en/`
- [ ] 1.11 テスト: design-wait.md 3.4・4.5

## 2. 会話の発言を待つ (#241、design-wait.md 2 章)

- [ ] 2.1 `internal/store/agent.go`: `Messages` を位置 (`rowid`) から読む内向けの `MessagesAfterRow(change, row)` と、`after` の id から位置を引く `MessageRow(change, id)`・最後の位置を引く `LastMessageRow(change)`。`internal/app` の `ReadTx` のポートに足す
- [ ] 2.2 `internal/app/converse.go`: `Query.WaitMessages(ctx, viewer, changeRef, after, timeout)` (`pollUntil`、ユーザーの発言があれば返す、`Status`・`Cursor`)。`MaxMessageWait = 600 * time.Second`。面 (`agent.go`) と `agentface_test.go`
- [ ] 2.3 `internal/readmodel/conversation.go`: `Messages.Status` (`said`・`timeout`、`omitempty`)・`Messages.Cursor` (`omitempty`)
- [ ] 2.4 `internal/mcpserver/tools.go`: `ListMessagesInput.WaitSec *int`、`listMessages` で `wait_sec` > 0 のときだけ枠を取って `WaitMessages`。`server.go`: 枠の鍵を `"wait"` にまとめ (`tools.go`・`events.go` の 4 か所)、`tTooManyWaits` の文 (design-wait.md 2.4)。`text_tools.go` の `dListMessages`、`text_schema.go` の `wait_sec` の説明
- [ ] 2.5 `internal/cli/agent.go`: `messages` に `--wait <秒>` (時間切れは `ExitTimeout`)。`text_help_agent.go`
- [ ] 2.6 `cmd/yugao/parity_test.go`: `read the conversation with the agent` の行に待ちの文
- [ ] 2.7 文書: `docs/mcp.md`・`docs/agents.md`・`docs/cli.md`・`docs/usecases.md` (変更ごとのエージェントが `list_messages` の `wait_sec` で見張り `post_message` で返す例) と `docs/en/`
- [ ] 2.8 テスト: design-wait.md 2.5

## 3. マイグレーション 26 と一言で頼む `ask` (#243、design.md 6 章・design-ask.md 5 章)

- [ ] 3.1 `internal/store/schema.go`: マイグレーション 26 (design.md 6 章。`ask` の CHECK と `message_reads`。`message_reads` を使うのは段 4)。`internal/store/migrate_26_test.go` (新)
- [ ] 3.2 `internal/domain/review/request.go`: `RequestAsk`、`ValidRequestKind`、`NewRequest` (`ask` は PR とレーンの役割を見ない・スレッドを断る・空の一言を断る)、文 `ErrRequestAskNote`・`ErrRequestAskThreads`。`internal/domain/review/event.go` の `request_kind` の確かめに `ask`
- [ ] 3.3 `internal/store/request.go`・`events.go`: 読むときの種類の確かめに `ask` (`ValidRequestKind` を使っていれば何もしない)
- [ ] 3.4 `internal/tui/ask_agent.go`: `askable` (PR の前でも開ける)、`fill`・`view`・`press`・`step` に `a`、見出しの「PR の前」、`reqKindWord`、概要の箱の `@a`。`dash_approvals.go` の `dashAsk`・`dashAskBox` (PR の前の変更のある行)
- [ ] 3.5 `internal/mcpserver/text_tools.go`: `dWaitForRequest`・`dTakeRequest` の `kind` の並びに `ask`。`internal/cli/text_help_agent.go`
- [ ] 3.6 文書: `docs/tui.md` (`@` の画面と `a`)・`docs/agents.md`・`docs/mcp.md` と `docs/en/`
- [ ] 3.7 テスト: design-ask.md 5.4 と design.md 6 章のマイグレーション

## 4. 未読と返事待ち (#246、design-status.md 11 章)

- [ ] 4.1 `internal/domain/actor/actor.go`: `OpReadConversation` (`KindUser`)。`actor_test.go` の表
- [ ] 4.2 `internal/store/agent.go`: `ReadConversation(change, upTo) (bool, error)` (進めるときだけ書く)・`ConversationMarks(change)` (未読の数と返事待ちの時刻)、`Board` の読みで変更ごとに数える (`internal/store/board.go` か読みの SQL)。`internal/app` のポート
- [ ] 4.3 `internal/app/converse.go`: `Review.ReadConversation`。`internal/app/board.go` の `Board` と `Overview` に `Unread`・`AwaitingSince`。横断の読み (`internal/app/cross*.go`) が写す
- [ ] 4.4 `internal/readmodel`: `BoardItem`・`Overview`・`DashRow` に 2 つの欄、`DashRows` で写す
- [ ] 4.5 `internal/tui/agent.go`: `gotConv` のあと、agent タブが上なら `ReadConversation`。見出しの下の行。`dash.go` の行の印、`glyph.go` の置き換え。`ports.go` の interface
- [ ] 4.6 `cmd/yugao/parity_test.go`: 行 (TUI だけ、`why`: 人の読んだ印)
- [ ] 4.7 文書: `docs/tui.md` (印の意味と既読になる時) と `docs/en/`
- [ ] 4.8 テスト: design-status.md 11.6

## 5. 見張りの記録と表示 (#244、design-status.md 10 章)

- [ ] 5.1 `internal/approvalkey/agentwatch.go` (新): `AgentWatchFile`・記録の型・`Mark`・`Read` (0600・`filelock`・`safefile`・64 KiB・64 件・10 秒の間引き)
- [ ] 5.2 `internal/app/watch.go` (新): ポート `WatchLog`・`Watch`・状態の決め方 `WatchState` (design-status.md 10.3)。`Query.WaitRequests`・`Query.Wait`・`Query.WaitMessages` の頭と終わりで記録 (nil なら何もしない)
- [ ] 5.3 `internal/wire`: `WatchLog` の実装を渡す (`agent_seen.go` の隣、`scope` は `repo_meta` の `owner/name`)。MCP の `[mcp] repos` の面と CLI の面の両方
- [ ] 5.4 `internal/cli/agent.go`: `agent watchers [--json]` (読むだけ、外では登録したすべて)。`text_help_agent.go`
- [ ] 5.5 `internal/tui`: agent タブの見出しの下の行 (`agent.go`)、ダッシュボードの上の行 (`dash.go`)、`f` の画面のレーンの欄の印 (`dash_filter.go`)。ファイルの読み直しは 1 秒の見回りで `Lstat` が変わったときだけ
- [ ] 5.6 `cmd/yugao/parity_test.go`: `agent watchers` の行 (MCP なしの `why`)
- [ ] 5.7 文書: `docs/tui.md`・`docs/cli.md`・`docs/agents.md`・`docs/usecases.md` (見張りの見え方) と `docs/en/`
- [ ] 5.8 テスト: design-status.md 10.6

## 6. `tui open` のタブ (#245、design-status.md 12 章。#240 の段 2 の後)

- [ ] 6.1 `internal/tuiopen/tuiopen.go`: `Place.Tab`、要求の `tab`。`server.go` の確かめ (`agent` だけ)。呼ぶ側で古い TUI の断りを `old_tui` に
- [ ] 6.2 `cmd/yugao/tui_open.go`: `--tab` と組み合わせの断り (終了コード 2)。`text_help.go`
- [ ] 6.3 `internal/mcpserver/openintui.go`: `OpenInTUIInput.Tab`、組み合わせの断り (`web: true` を含む)。`text_tools.go` の `dOpenInTUI` (design.md 1.2)、`text_schema.go`
- [ ] 6.4 `internal/tui/remote.go`・`remote_keys.go`: `RemotePlace.Tab`、印の文、`ctrl+o` で agent タブ
- [ ] 6.5 文書: `docs/tui.md`・`docs/mcp.md`・`docs/cli.md` と `docs/en/`
- [ ] 6.6 テスト: design-status.md 12.4
- [ ] 6.7 archive (最後の段のあと、`.claude/agents/yugao-coder.md` の 6.)
