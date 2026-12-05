# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 つの PR で、`go build ./... && go vet ./... && go test -race ./...` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。マイグレーションは足さない。

## 1. 読むだけの口
- [x] 1.1 `internal/readmodel`: `Status`・`StatusTotals` と、`[]CrossRepo` から `totals` を作る関数 (design.md 4 章)
- [x] 1.2 `internal/app`: `Status` (ポートは `Folders.Load` と `Peeker`、`folder` は 4 つずつ、全体 30 秒、design.md 2・3 章)
- [x] 1.3 `internal/wire`: `OpenStatus` (`Locate` で分け、`repo` は共通ディレクトリの `peeker`、`folder` は `workspace.Folder`。GitHub の client・`approvalkey` を作らない。design.md 6 章)
- [x] 1.4 `internal/cli`: `StatusCommand` (`--json` は `writeJSON`、なしは design.md 5 章の文)。`cmd/yugao` のルートに足す
- [x] 1.4a `internal/mcpserver`・`internal/wire`: `get_status` (design.md 6a 章。引数なし、MCP サーバーのリポジトリだけ、`workspace` を渡さない、書き込みの回数に数えない)
- [x] 1.5 archtest: `mcpserver` の組み立てが `workspace` を使わないこと、 `wire.OpenStatus` が store の書く口・`github`・`ghsync`・`approvalkey` を使わない

## 2. テストと文書
- [x] 2.1 テスト: design.md 8 章
- [x] 2.2 文書: `docs/mcp.md` (道具 13 個と `get_status`、6a 章の CLI との関係の前提)、`docs/cli.md` に `yugao status` と JSON のキーの一覧と約束 (design.md 4 章) と、外の画面でのエスケープの注意。CLAUDE.md の `internal/cli`・`internal/mcpserver` の行 (道具 13 個)
