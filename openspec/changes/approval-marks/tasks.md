# タスク

設計のレビューと利用者の確認 (`APPROVED`) の後に始める。2 つの段に分け、`go build ./... && go vet ./...` と、変えたパッケージの関係するテストが通る単位にする。新しい文言は `internal/i18n` の組で書く。文書は日本語版と `docs/en/` を同じコミットで。

## 1. 読みと `approval list`・`list_approvals` (design.md 2.1・2.2・5・7 章)

- [x] 1.1 `internal/domain/review/approvals.go`: `ApprovalCandidate` に `PRNumber` と、案 (理由なし)・最後にレビューを承認した時刻・下書きの数 (受け入れ待ちと済み、それぞれ全部と見える分)
- [x] 1.2 `internal/store/proposal.go`: 案の行の読みと検査を、`ReadTx.ReviewProposal` とまとめて読む側で使う 1 つの関数に。`internal/store/readonly_approval.go`: `approvalColumns`・`pr_number`・`approvalReviews`
- [x] 1.3 `internal/app/review_send.go` の `proposalView` と一覧で、「あとに送った」の決まりを 1 つの関数に。`internal/app/approval_list.go` の `approvalItems`: `review_pr` の件に印、全部の件に番号
- [x] 1.4 `internal/readmodel/approval_list.go`: `ApprovalItem` に `pr_number` と `review`、`ApprovalItemIn`・`ApprovalItemOf` の検査
- [x] 1.5 `internal/cli/approval.go` の `writeApprovalList`: 番号の欄と 2 行目。`internal/mcpserver/text_tools.go` の `dListApprovals`: 欄の意味と、案は選ばれた種類ではないこと
- [x] 1.6 テスト: design.md 8 章の読みと出力の分
- [x] 1.7 文書: `docs/cli.md` (`approval list` の `--json` の表)・`docs/mcp.md`・`docs/agents.md` と英語版

## 2. TUI (design.md 1〜4 章、design-screens.md)

- [ ] 2.1 `internal/app/approval_list.go` の `ListedReviews`、`internal/readmodel/cross.go` の `CrossRepo.Reviews` (全部の変更の印。`Mark` を含む)・読めなかった印・一部だけの印、`internal/wire/cross.go` の `peekStoreHeads` (ダッシュボードの読みだけ)
- [ ] 2.2 `internal/readmodel/dash.go` の `DashRows`・`dashGroupRow`: レビューの行 (`TheirsOpen` と印を結ぶ。1 章の条件) と、行の印
- [ ] 2.3 `internal/tui/dash_results.go` の `dashApprovalRow`・`dashApprovalBody`、`dash_approvals.go` の `dashApprovalCols`、`dash_groups.go` の `dashGroupItemLines`: 2 行目。`dashSendRow`: 組の `review_pr` の件の `S`。`dash.go` の `renderDash`: 下の文
- [ ] 2.4 `internal/tui/dash_filter.go`: `proposal:` (`dashFilter`・`empty`・`clone`・`dashMatch`・`filterWords`・`parseFilter`・`badWordsText`) と案内の文、`?` の `tDashHelpSec4`
- [ ] 2.4b `dash_filter.go` の `is:reviewed` と、1 での `proposal:`、`internal/readmodel/dash.go` の 1 の行の印、`dash.go` の `tallLines` の 2 行目 (design.md 3.1 章)
- [ ] 2.5 テスト: design.md 8 章の TUI の分と、3.1 章
- [ ] 2.6 文書: `docs/tui.md` (ダッシュボードの 4 の節・絞り込み・「4 は 1 件 1 行」の文) と英語版
- [ ] 2.7 仕上げ: archive と `npm run -s spec:validate`

デザインカンプ (リポジトリの外) は、取り込んだあとにリーダーが直す。
