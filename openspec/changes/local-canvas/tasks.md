# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に実装する。5 つの段に分け、1 段 1 PR にする (段ごとに担当を替える)。順番と前提は design.md 4 章。変えたパッケージの `go test -race` と `go build ./... && go vet ./...` が通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. ダッシュボードの「3 ローカルの変更」 (design-dash.md)

- [x] 1.1 `internal/domain/review/board.go`: `DashCount.Plans`、`DashCount.AgentThreads`・`OpenRequestAt`・`WaitingAt` とそのスレッド、`ConversationMarks` の `UnreadThread`・`WholeUserAt`・`WholeAgentAt`、`LocalAwaiting` (新、純粋。design-dash.md 2.4)
- [x] 1.2 `internal/store/readonly_states.go` `dashCounts` (返信案と対応案を分ける)、`internal/store/agent.go` `conversationMarks`、`internal/store/readonly.go` `crossColumns`。50 変更・1,000 発言の読みの時間を測り、コミットメッセージに書く
- [x] 1.3 `internal/readmodel/cross.go` `CrossRow`・`internal/readmodel/dash.go` `DashRow` (`Plans`・`UnreadAt`・`AwaitingAt`、画面だけ)、`SortDash` の `DashLocal` の初めの並び。`readmodel.Thread` に、まだ見ていない印 (画面だけ、`json:"-"`。`SeenAt` が無いとき)
- [x] 1.4 `internal/tui/dash_local.go` (新): `localCols` (幅・見出し・行)・`agentCol`・`rowWatch`。`internal/tui/dash.go` `renderDash`・`dashPage` (3 は 1 件 1 行)・凡例・並びの言葉、`dashJump` (3 の `]u`)。`internal/tui/diff.go` (枠にカーソルが乗ったときの `markSeen`、`internal/tui/thread.go`)
- [x] 1.5 `internal/tui/dash.go` `dashHeader`: 見張りと `agent:`。セクションの行から `watchDashText` を外す (`internal/tui/watch.go`)
- [x] 1.6 `internal/tui/dash_preview.go` `dashPreview`・`dashTabBar`: 3 の概要の行 (`previewAgentLines`)・タブの数。`internal/tui/dash_peek.go` `peekRow`・`peekStat` (新)
- [x] 1.7 `internal/tui/hints_test.go`・ヘルプの `s` の説明。文書: `docs/tui.md` の「横断の画面」「未読と返事待ち」「見張っているエージェント」と英語版
- [x] 1.8 テスト: design-dash.md 6 章

## 2. 概要・スレッドの流れ・agent タブ (design-review.md 1〜3 章)

- [ ] 2.1 `internal/domain/review/review.go` `Commit.At`・`internal/gitrepo/objcheck.go` `verifiedSubjects` (時刻も返す)・`internal/gitrepo/repo.go` `Commits`・`internal/readmodel` `Commit.At` (JSON `at`)
- [ ] 2.2 `internal/tui/overview.go`: `title`・`commitLines` (時刻・新しい順)・`reviewStatusLines` (新)・狭いときの順。今の下書きと提案の行をこの段に移す
- [ ] 2.3 `internal/tui/threadcard.go` `flowOf`・`flowItem.keep`・`cardLines` の切り方 (対応案を時刻の場所に)。対応案を除く引数
- [ ] 2.4 `internal/store/agent.go`・`internal/app/query.go`・`internal/readmodel` `Thread.Unread` (画面だけ)。畳んだ行と agent タブの行に出す
- [ ] 2.5 `internal/tui/diff_tree.go` `threadHead` (ローカルの役を消す)・`tDiffPRWide` の PR の前の文・`internal/tui/diff.go` `title` の見張り
- [ ] 2.6 `internal/tui/agent_list.go` `agentStage` の順・`threadEntry` の言葉・`flowLines` の見出し、`internal/tui/agent.go` `lines` の 1 行 (PR の前は `LocalAwaiting`)
- [ ] 2.7 `internal/cli`・`internal/mcpserver` の golden (`commits[].at`)、`cmd/yugao/parity_test.go`
- [ ] 2.8 文書: `docs/tui.md` (概要・差分・agent との会話)・`docs/cli.md`・`docs/mcp.md` と英語版
- [ ] 2.9 テスト: design-review.md 6 章の段 2

## 3. 差分の範囲の見出し (design-review.md 4・5 章)

- [ ] 3.1 `internal/gitrepo/touched.go` (新): `LastTouched` (上限つき)。`internal/app/ports.go` の git のポート
- [ ] 3.2 `internal/app/diff.go` `DiffRange`・`fixDiff`・`diffMemo` (鍵に範囲の種類)。`internal/readmodel` `DiffFile.Commit`。`get_diff` の大きさの数え方
- [ ] 3.3 `internal/tui/rangeview.go` `rangeTitle`・`internal/tui/text_frame.go`、`internal/tui/diff_tree.go` `diffPanels` の題・足もとの 1 行
- [ ] 3.4 `internal/tui/diff_tree.go` `treeRows` (`F` の行数)・`fixSideLines` (新)。`tDiffShowingFixes` の文
- [ ] 3.5 `internal/cli`・`internal/mcpserver` の golden と説明 (`files[].commit`)、`cmd/yugao/parity_test.go`
- [ ] 3.6 文書: `docs/tui.md` の「読み直す・差分の範囲・修正コミット」・`docs/cli.md`・`docs/mcp.md` と英語版
- [ ] 3.7 テスト: design-review.md 6 章の段 3

## 4. PR の前の `@` のレビューと直す (design-ask.md)

- [ ] 4.1 `internal/domain/review/request.go` `NewRequest`・`ErrRequestNoPR` の文。`internal/domain/review/talk.go` `ThreadTalk.FinishedAt`・`TalkStateOf` と `internal/store/talk.go` `threadTalks`
- [ ] 4.2 `internal/app/requests.go`: `Request` (worktree を作る条件)・`handRequestThreads` (ローカルのスレッドと下書きの確かめ)・`Finish` (worktree の無い `fix` の `commit` を断る)・`RequestTaken`。`internal/readmodel/request.go` `RequestOf` の `branch`
- [ ] 4.3 `internal/tui/ask_agent.go`: `fill`・`lines`・`press`・`keys`・`submit` (下書きの y/N)。PR の前は `.worktrees/` の確かめをしない
- [ ] 4.4 `internal/tui/dash_approvals.go` `dashAskBox`、`internal/tui/overview.go` の `askBox`、`internal/tui/dash_results.go` (worktree の無い `fix` の結果)
- [ ] 4.5 `internal/mcpserver/text_tools.go`・`internal/cli/text_help_agent.go` の説明 (`budget_test.go` の上限の中)、golden
- [ ] 4.6 文書: `docs/tui.md` の「agent に頼む」・`docs/agents.md`・`docs/mcp.md`・`docs/cli.md` と英語版
- [ ] 4.7 テスト: design-ask.md 6 章

## 5. PR を出す確認と送ったあと (design-publish.md)

- [ ] 5.1 `internal/readmodel/publish.go` `PublishCommit.Plans`・`internal/readmodel/approval.go` `ApprovalCommit.Plans`・`commitsOf`。`internal/app/approval_local.go` `localPublish`
- [ ] 5.2 `internal/tui/publish.go` `pubView.all`・`lines`: 案の印・注意の場所・本文の題・「送るもの」(下に固定)
- [ ] 5.3 `internal/tui/publish.go` `overviewOutbox` (記録の行)・`internal/tui/github.go` `ghLines` (ローカルの行)・`nextLines` (新、次に起きること)
- [ ] 5.4 `approval show --json`・`get_approval` の golden、`cmd/yugao/parity_test.go`
- [ ] 5.5 文書: `docs/tui.md` の「確認の画面 (PR を出す)」「送り出しの進み具合」・`docs/cli.md`・`docs/mcp.md` と英語版
- [ ] 5.6 テスト: design-publish.md 3 章
