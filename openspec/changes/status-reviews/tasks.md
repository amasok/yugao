# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。1 つの PR で、`go build ./... && go vet ./... && go test -race ./...` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME`・`XDG_STATE_HOME` も一時ディレクトリにし、GitHub は `fakegithub`。利用者の store・設定・トークンには触らない。マイグレーションは足さない。

## 1. 読む口
- [x] 1.1 `internal/readmodel`: `StatusReviews`・`ReviewPR`・`ReviewCounts`、`Status.Reviews` (omitempty)、`ReviewsOf` (`Others` と `CrossRepo.Theirs`・`TheirsAwaiting` を合わせる、チーム 10 個・行 200 で切る。design.md 4・7 章)
- [x] 1.2 `internal/approvalkey`: `OthersGate` (`others-read.json`。`AgentSyncs` の置き場所の確かめとロック、64 件・64 KiB、壊れたものの置き換え。design.md 3.1)
- [x] 1.3 `internal/app`: ポート `StatusReviewsReader`・`OthersGate`、`Status.WithReviews` (store の読みと並べ、`ok`・`wait`・`unavailable`・`failed` に分ける)、CLI の `GatedOthers`、MCP の `Sync.AgentOthers` (登録の `owner/name`・`agentTake`・間隔。design.md 2・3 章)
- [x] 1.4 `internal/wire`: `status_reviews.go` (`WithStatusReviews`、`ghsync.Importer`・`OthersGate`・`registeredRepo`)、MCP の `s.Status` に読み手を付ける (design.md 9 章)

### 段 1 からの申し送り
- `app.Status.Read` は今までどおり GitHub に問い合わせない。`reviews` を出すのは `ReadWithReviews` (読み手がなければ `unavailable`)。CLI の `--reviews` と MCP の `reviews: true` のときだけ、こちらを呼ぶ。
- CLI: `wire.OpenStatus(ctx, dir, wire.WithStatusReviews())` で読み手を付ける (付けないと GitHub の client も間隔のファイルも作らない)。`cmd/yugao` の `OpenStatus` に渡す口を足す。
- MCP: `Services.Status` には `Sync.AgentOthers` の読み手が付いている。`get_status` で `reviews` のときだけ `ReadWithReviews` を呼ぶ。
- テストの state のフォルダは `wire` の `options.stateDir` (パッケージの中のテストだけ)。GitHub は `wire.WithGitHubClient`。
- `StatusReviews` のキーの表 (10 章の 11) と wire を通した 10 章のテストは段 3。

## 2. 入り口
- [x] 2.1 `internal/cli`: `status --reviews` と design.md 5 章の文。`cmd/yugao` のつなぎ
- [x] 2.2 `internal/mcpserver`: `StatusInput{Reviews}`、注釈、説明 (design.md 3.3・7 章)
- [x] 2.3 `internal/archtest`: `wire/status.go` の今の決まりを保ち、`status_reviews.go` が `store`・署名の鍵を使わないこと

### 段 2 からの申し送り
- CLI: `cli.StatusOpener` は `func(ctx, reviews bool)`。`--reviews` のときだけ `cmd/yugao` の `openStatus` が `wire.WithStatusReviews()` を付け、`ReadWithReviews` を呼ぶ。文は `internal/cli/status.go` の `writeReviews` (読めないときは 1 行、`wait` は「(n 秒後に読めます)」付き)。変更がなくても「変更はありません」のあとに出す。
- MCP: `StatusInput{Reviews}`。`get_status` の注釈は `OpenWorldHint: true` (`server_test.go` の注釈の表も直した)。説明に 60 秒・30 回・`external` を足した。
- archtest: `status_reviews.go` の `store`・`gitrepo` の import と、`approvalkey` の間隔のファイル (`NewOthersGate` など) のほか・`Open`/`peekStore`/`approvalKey` を断る (`TestStatusReviewsUseNoStoreNorKey`)。
- 入り口のテストは登録のない場合 (`unavailable`・問い合わせなし・間隔のファイルを作らない) と文の形だけ。偽の GitHub を通した 10 章のテストは段 3。

## 3. テストと文書
- [ ] 3.1 テスト: design.md 10 章
- [ ] 3.2 文書: `docs/cli.md` (`--reviews`、`reviews` のキーの一覧と約束、60 秒の間隔とポーリングの目安、外の画面でのエスケープの注意)・`docs/mcp.md` (`get_status` の `reviews`)、英語版 (`docs/en/`)。CLAUDE.md の `internal/cli`・`internal/mcpserver`・`internal/approvalkey` の行
- [ ] 3.3 archive のとき: `openspec/specs/status-report/spec.md` の Purpose の「GitHub にも問い合わせない」を「`--reviews` なしでは」に直す
