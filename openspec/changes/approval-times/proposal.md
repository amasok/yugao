# 承認待ちの一覧に、案と下書きの時刻を出す (`approval-times`)

振る舞いを足す変更。Issue #374 に応える。今ある欄の意味と並びは変えない。store のマイグレーションは無い (おすすめの案の場合)。

## なぜ

ほかの人の PR のレビューをエージェントに見直してもらっても、`approval list` / `list_approvals` の件の時刻 (`created_at`) は動かない。head が同じまま案や下書きを直したかどうかは、1 件ずつ開かないと分からない。時刻そのものは store にあるので、一覧に出す。

## 何を変えるか

1. `yugao approval list --json` と MCP の `list_approvals` の `review_pr` の件の `review` に、`proposed_at` (種類の案を最後に置いた時刻) と `drafts_updated_at` (今ある下書きを最後に変えた時刻) を足す。無いときは欄を出さない。`schema_version` は変えない (design.md 2 章)。
2. `--json` なしの `approval list` と、TUI のダッシュボードの `4 承認待ち` の 2 行目にも、同じ時刻を出す (4 章)。
3. `docs/cli.md` の `created_at` の説明を、実際の動きに合わせる (5 章)。

## やらないこと

- `created_at` の値と並び順を変えること。
- `review_pr` のほかの種類の件 (`respond_pr` など) に同じ欄を足すこと (`edit_pr` と `link_pr` の `created_at` は、もう案を置いた時刻になっている)。
- 下書きを捨てた時刻を残す仕組み (列や表) を足すこと。捨てたことは下書きの数が減ることで分かる (design.md 9 章の 1)。
- 時刻での並べ替え・絞り込み。

## 影響

- `internal/store/readonly_approval.go`・`internal/domain/review` (候補の型)・`internal/app/approval_list.go`・`internal/readmodel` (`approval_list.go`・`review_marks.go`)・`internal/cli/approval.go`・`internal/tui/dash_reviews.go`
- 文書 `docs/cli.md`・`docs/mcp.md`・`docs/tui.md` と英語版
