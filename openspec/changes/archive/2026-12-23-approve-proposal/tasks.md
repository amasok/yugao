# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。#302 (`approval-marks`) を取り込み、archive したあとのブランチから切る (`proposalView`・`4 承認待ち` の文・`review-dashboard` の要件が重なるため。要件の文が変わっていれば、この変更の写しも合わせる)。文言は `internal/i18n` の組で、文書は日本語版と英語版を同じコミットで。

## 1. 設定と組み立て (design.md 1・2・3・5 章)

- [x] 1.1 `internal/settings/settings.go`: `ReviewConfig.ApproveProposal`・`Config.ApproveProposalRefused`。`internal/config/config.go`・`mcprepos.go`: 書ける権限・`ReadChain`。`internal/wire/places.go` の `placeChecker.check` は `MCP.Repos` を見る
- [x] 1.2 `internal/wire`: `MCPRepos.allowed` の道筋の判定を関数に取り出し、設定を読む関数を作って `Publish` と `RepoApproval` に渡す
- [x] 1.3 `internal/app/review_send.go`: `applyProposal`・`FromProposal`・`planReview` と `build` の比べ直し。`webpicks.go` の `applyReview`。`approval_show.go`
- [x] 1.4 `internal/mcpserver` (`text_tools.go` の `dProposeReview`・`text_schema.go` の `sEvent`)・`internal/cli/text_help_review.go`: 説明の文
- [x] 1.5 テスト: design.md 6 章の設定・初めの値・比べ直し
- [x] 1.6 `internal/tui/review_send.go` の持ち越しの決まり (`carryEvent`) と、`v` で `FromProposal` を偽にすること。設定は段 1 で効き始めるので、断られたあとの 2 回目の `y` で古い案の `APPROVE` が送られないよう先に入れる (戻した知らせは 2.1)

## 2. TUI と Web (4 章)

- [x] 2.1 `internal/tui/review_send.go` の `gotReviewPrep` (種類を戻した知らせ)、`sendall.go` の `header`・`key` (`y` の 1 秒の待ち)・`lines` (低い画面)、`review_proposal_text.go`
- [x] 2.2 `internal/tui/group.go` の `groupGist`・`lines`
- [x] 2.3 `internal/webui/approve.go` の `beginItem` (理由)、`assets/app.js` の判定の行と `<dialog>`
- [x] 2.4 `internal/tui` の `4 承認待ち` の下の文
- [x] 2.5 テスト: 6 章の持ち越しと画面
- [x] 2.6 文書 (`docs/tui.md`・`web.md`・`mcp.md`・`cli.md`・`agents.md`・`workflow.md` と英語版)、新しい ADR (0119)、ADR 0116 からの参照。`CLAUDE.md` の mcpserver の行は、入れたい行をリーダーに報告し、ユーザーに確かめてから入れる (この変更では書き換えない)
- [x] 2.7 仕上げ: archive と `npm run -s spec:validate`

取り込んだあとに、リーダーがデザインカンプ (リポジトリの外) を直す。
