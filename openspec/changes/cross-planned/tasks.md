# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。`status-reviews` を main に取り込んだあとに始める (同じ `Status`・`StatusOpener`・`StatusInput` に引数を足すため)。リポジトリは一時ディレクトリの `gitfixture` (`git worktree add` を含む)、`XDG_CONFIG_HOME` も一時ディレクトリ。GitHub には問い合わせない。マイグレーションは足さない。

## 1. 読む口 (PR 1)
- [x] 1.1 `internal/workspace`: `[[folder]] worktrees` の読み書き (`Registration.Worktrees`・`SetWorktrees`、design.md 1 章)、`Folder.Worktrees(name)` (2 章の確かめ、50 件・1 秒、`os/exec` なし)
- [x] 1.2 `internal/store`: `ReadOnly.CrossSummary` に heads を渡し、同じトランザクションで `MineHeads` を返す (3 章)
- [x] 1.3 `internal/readmodel`: `StatusPlanned`・`PlannedRow`・`PlannedNote`、`Status.Planned` (omitempty)、termsafe と 128 文字・200 行 (5・6 章)
- [x] 1.4 `internal/app`: ポート `Folders` の `Worktrees`・`SetWorktrees`、`Cross.Planned`・`PlannedOf`、`Status.WithPlanned` (3・5 章)
- [x] 1.5 `internal/wire`: `WithStatusPlanned`、MCP の `s.Status` の読み手 (`registeredRepo` の照らし合わせ)
- [x] 1.6 テスト: design.md 8 章の 1〜3、archtest (7 章)

## 2. 入り口 (PR 2)
- [ ] 2.1 `internal/cli`: `status --planned` と文 (5 章)。`cmd/yugao` のつなぎ
- [ ] 2.2 `internal/mcpserver`: `StatusInput.Planned`・説明
- [ ] 2.3 `internal/tui`: 「PR 予定」の段・読み直し (4.1)、`enter` の確かめと始める流れ (4.2)、`p` (4.3)、ヘルプ
- [ ] 2.4 テスト: design.md 8 章の 4〜6
- [ ] 2.5 文書: `docs/` の横断の画面と `status` の説明 (日本語と英語)、ADR 0111 に「worktree はブランチを読む先としてだけ使う」を追記、CLAUDE.md の `workspace` の行
