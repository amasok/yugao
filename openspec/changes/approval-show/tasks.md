# タスク

設計のレビューと、利用者の確認 (`APPROVED`) のあとに実装する。段階ごとに `go build ./... && go vet ./... && go test -race ./...` が通る単位にする。リポジトリは一時ディレクトリの `gitfixture`、`XDG_CONFIG_HOME` も一時ディレクトリにし、利用者の store と設定には触らない。マイグレーションは足さない。

## 1. 確認の画面を 2 つの段に分ける (振る舞いを変えない)
- [x] 1.1 `internal/app`: 読む関数だけの `ReadTx` と `ReadStore` のポートを作り、`loadView`・`readOps`・`proposals`・`fixesOf` などの引数を `ReadTx` に替える (design.md 2 章)
- [x] 1.2 `internal/app`: `refresh` を計算 (`refreshPlan`) と書き込みに分ける
- [x] 1.3 `internal/app`: `Prepare`・`PrepareRespond`・`PrepareMerge`・`PrepareReview` を、手元の段 (`approvalLocal` の関数。`ReadStore`・読むだけの git・設定だけを持つ) と GitHub の段に分ける (design.md 3.1)。今のテストを変えずに通す
- [x] 1.4 `internal/store`: `OpenReadOnly` に `ReadStore` を満たす口を足す (書く口は持たない)

## 2. 読むだけの口

段 1 からの申し送り: 手元の段 (`localPublish`・`localRespond`・`localMerge`・`localReview`) は、まだ `refreshPlan` の結果 (`headPlan`) を受け取る引数を持たない (TUI は書いたあとの store を読み直すので要らない)。2.2 で、書かずに使う `headPlan` (head・merge-base・修正コミットの結び付け) を渡す引数を足す。
- 修正コミットの結び付けの増減 (足す・消す・`lost`) は、まだ書き込みのトランザクションの中の `syncLinks` でしか計算しない (`headPlan` は `commits`・`refs` だけ)。2.2 で `syncLinks` を、`ReadTx` で動く計算と `Tx` で反映する部分に分け、`fixesOf` がその計算の結果を重ねて読むようにする (返信の本文の「直しました (oid)」を TUI と同じにするため)。
- `ReadOnly.View` は 1 本の接続で動くので、入れ子や同時の呼び出しはできない。画面の読みと `recorded` (3.4) を 1 つのトランザクションにまとめるときに気を付ける。

- [ ] 2.1 `internal/readmodel`: `Approval` と `ApprovalOf` (design-output.md 1 章)、長さと数の上限・push のときに動くものの値を伏せる (design.md 4.3)、承認全体の指紋 (5 章)
- [ ] 2.1a `internal/app`: 書き手によらない見え方 `visibleToAnyAgent` (design.md 4.1、`Query` の見え方の関数の隣)
- [ ] 2.2 `internal/app`: `ApprovalShow` (画面の選び 3.3、記録された承認 3.4。GitHub の口・鍵を持たない)
- [ ] 2.3 `internal/wire`: `OpenApproval` (`Locate` → `OpenReadOnly` と読むだけの git。GitHub の client・`approvalkey`・`ghsync` を作らない)
- [ ] 2.4 `internal/cli`: `approval show [<change>] [--json]` (design-output.md 3 章の文)。`cmd/yugao` のルートに足す
- [ ] 2.5 `internal/mcpserver`: `get_approval` (引数 `change`、書き込みの回数に数えない、道具の説明に読むだけと書く)
- [ ] 2.6 `internal/tui`: 概要の送り出しの行に、記録された承認全体の指紋の先頭 12 桁 (design-output.md 3 章)
- [ ] 2.7 archtest: `cli`・`mcpserver` が `Approve*`・`Prepare*`・GitHub の段を呼ばない。`wire.OpenApproval` が store の書く口・`github`・`ghsync`・`approvalkey` を使わない

## 3. テストと文書
- [ ] 3.1 テスト: design-output.md 4 章
- [ ] 3.2 文書: `docs/cli.md` に `yugao approval show` と JSON のキーの一覧と約束、外の画面でのエスケープの注意、「記録の署名は確かめていない。外の画面の内容で承認を決めず、TUI の画面が正」。`docs/mcp.md` に道具 15 個と `get_approval`。英語版 (`docs/en/`) も直す。CLAUDE.md の `internal/cli`・`internal/mcpserver` の行 (道具 15 個)
