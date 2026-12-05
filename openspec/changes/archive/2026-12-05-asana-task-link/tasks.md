# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 つの PR で、`go build ./... && go vet ./... && go test -race ./...` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。GitHub は偽のサーバーだけ。マイグレーションは足さない。

## 1. 読む・作る
- [x] 1.1 `internal/domain/outbox`: `.asana.json` の中身から gid を取る関数 (design.md 3 章の 4〜6)、`TaskURL(gid)`・URL の形の確かめ・`WithTaskLink(body, link)` (4 章)・同じ gid がもうあるかの判定
- [x] 1.2 `internal/gitrepo`: head のブランチの worktree (`BranchWorktree`) の一番上の `.asana.json` を読む (3 章の 1〜3)
- [x] 1.3 `internal/app`: `Publish.Prepare` の `TaskLink` とわけ、`Approve` の確かめ (5 章)。ポートは `app` で定義し、`internal/wire` でつなぐ

## 2. 承認と送り出し
- [x] 2.1 `internal/domain/outbox`: `Fingerprint.TaskLink` (空なら今と同じ `Digest`)・`Changes`・`CreatePayload.TaskLink`
- [x] 2.2 `internal/app`・`internal/ghsync`: 送る直前は承認した値を使い、本文を `WithMarker(WithTaskLink(…))` で作る

## 3. 画面
- [x] 3.1 `internal/tui`: 確認の画面の `Asana` の行と `t`、本文 (全文) への反映 (6 章)

## 4. テストと文書
- [x] 4.1 テスト: design.md 7 章
- [x] 4.2 文書: `docs/tui.md` (確認の画面の `t`)、`docs/agents.md` (エージェントは worktree の一番上に `.asana.json` を置けば、確認の画面で URL が入ること)
