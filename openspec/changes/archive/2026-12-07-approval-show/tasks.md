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

- [x] 2.1 `internal/readmodel`: `Approval` と `ApprovalOf` (design-output.md 1 章)、長さと数の上限・push のときに動くものの値を伏せる (design.md 4.3)、承認全体の指紋 (5 章)
- [x] 2.1a `internal/app`: 書き手によらない見え方 `visibleToAnyAgent` (design.md 4.1、`Query` の見え方の関数の隣)
- [x] 2.2 `internal/app`: `ApprovalShow` (画面の選び 3.3、記録された承認 3.4。GitHub の口・鍵を持たない)
- [x] 2.3 `internal/wire`: `OpenApproval` (`Locate` → `OpenReadOnly` と読むだけの git。GitHub の client・`approvalkey`・`ghsync` を作らない)
- [x] 2.4 `internal/cli`: `approval show [<change>] [--json]` (design-output.md 3 章の文)。`cmd/yugao` のルートに足す
- [x] 2.5 `internal/mcpserver`: `get_approval` (引数 `change`、書き込みの回数に数えない、道具の説明に読むだけと書く)
- [x] 2.6 `internal/tui`: 概要の送り出しの行に、記録された承認全体の指紋の先頭 12 桁 (design-output.md 3 章)
- [x] 2.7 archtest: `cli`・`mcpserver` が `Approve*`・`Prepare*`・GitHub の段を呼ばない。`wire.OpenApproval` が store の書く口・`github`・`ghsync`・`approvalkey` を使わない

## 3. テストと文書

段 2 からの申し送り:
- 段 1 の申し送りは 2.2 で済んだ: 手元の段 `localPublish`・`localRespond` に `headPlan` の引数 (`approvalLocal.plan`) を足し、`syncLinks` を `planLinks` (`ReadTx`) と `applyLinks` (`Tx`) に分け、`fixesOf` が `headPlan.linksOf` で重ねて読む。`localMerge`・`localReview` は head も結び付けも使わないので引数を足していない。`ApprovalShow` は画面の読みと `recorded` を 1 つの `ReadOnly.View` (`oneTx`) の中でする。
- 段 2 で足したテスト: `readmodel/approval_test.go` (欄の分け方の表・キーの表・洗いと上限・指紋)、`app/approval_show_test.go` (`visibleToAnyAgent`・`linkPlan.overlay`)、`wire/approval_test.go` (書かない・nodata・older・記録と指紋・refresh を書かずに「直しました」・push の秘密)、`mcpserver/approval_test.go`、`cmd/yugao/approval_test.go`、`tui/approval_fingerprint_test.go`、`archtest/approval_test.go`。3.1 で残るもの: TUI の描いた画面と `ApprovalOf` の比べ、1 MiB を超える値の `unreadable`、`approval.key` を読まない・`gh` を呼ばない・偽の GitHub に何も届かない (publish 以外の画面)、署名の合わない行を書き足した store、900 KiB の本文と項目 300 を store に書いたもの、CLI の `--json` と `get_approval` を同じ変更で比べる (今は `get_approval` と `ApprovalShow.Show` を比べている)。
- 返信の画面の頼む人は、GitHub の段で id を探すので、手元の段では仮の id で選びを作って出す (`ApprovalShow.respond`)。merge の画面は、判定・CI・承認した人を出さない (`left_to_tui` の `merge_conditions`)。
- レビューの low で残したもの: 開けない画面の `why_not` (1 画面 50 件まで) は `fitApproval` で削らないので、512 KiB は厳密には保証していない (中身はほぼ yugao の文)。tester の `internal/wire/approval_attack_test.go` (見えないスレッド・書かない・1 MiB 超・敵意のある本文・コミット 150 個・書き足した行・TUI との開閉の一致) は段 2 で足した。
- [x] 3.1 テスト: design-output.md 4 章
- [x] 3.2 文書: `docs/cli.md` に `yugao approval show` と JSON のキーの一覧と約束、外の画面でのエスケープの注意、「記録の署名は確かめていない。外の画面の内容で承認を決めず、TUI の画面が正」。`docs/mcp.md` に道具 15 個と `get_approval`。英語版 (`docs/en/`) も直す。CLAUDE.md の `internal/cli`・`internal/mcpserver` の行 (道具 15 個)
