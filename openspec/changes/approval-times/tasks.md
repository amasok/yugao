# タスク

設計のレビューと利用者の確認 (`APPROVED`) のあとに始める。1 段 (1 PR)・小。文言は `internal/i18n` の組で、文書は日本語版と英語版を同じコミットで。マイグレーションは無い (design.md 9 章の 1 が A のとき)。

## 1. 時刻を読んで出す (design.md 2〜7 章)

- [ ] 1.1 `internal/domain/review`: `ReviewDrafts` に `UpdatedAt`・`UpdatedAtSeen` を足す
- [ ] 1.2 `internal/store/readonly_approval.go`: `reviewDraftsSQL` の集計に時刻 2 つ (形は `sqlTime` で確かめる)、`approvalReviews` の読み、`approvalColumns` の列
- [ ] 1.3 `internal/app/approval_list.go` の `reviewMarks`: 案の時刻を、種類と同じ条件で渡す。`internal/readmodel/approval_list.go` の `ReviewMarksIn`・`ReviewMarks`・`reviewMarksOf` (`proposed_at`・`drafts_updated_at`、`omitempty`)、`review_marks.go` の `ReviewMark`・`ReviewMarkOf` (TUI 向けの時刻)
- [ ] 1.4 `internal/cli/approval.go` の `reviewMarksLine` (4.1)
- [ ] 1.5 `internal/tui/dash_reviews.go` の `reviewMarksLine` (4.2。落とす順、組の件)
- [ ] 1.6 テスト: design.md 7 章
- [ ] 1.7 文書: `docs/cli.md` (`created_at` の説明と `review` の表)・`docs/mcp.md` (`list_approvals`)・`docs/tui.md` (4 承認待ちの 2 行目) と英語版
- [ ] 1.8 仕上げ: archive と `npm run -s spec:validate`

取り込んだあとに、リーダーがデザインカンプ (リポジトリの外) の 4 承認待ちを直す。
