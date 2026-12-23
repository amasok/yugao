# 承認待ちの一覧で、レビューの種類の案・下書きの件数・古い案を見せる (`approval-marks`)

振る舞いを足す変更。Issue #302 に応える。store のマイグレーションは無い。

## なぜ

- エージェントがほかの人の PR のレビューを 10 件以上まとめて用意すると、一覧では題を頼りに見分けることになる。どれが承認の案で、どれに受け入れ待ちの下書きが残っているかは、1 件ずつ開かないと分からない。
- 作者が push して使われなくなった案も、確認の画面を開くまで分からない。
- `approval list --json` と `list_approvals` には PR の番号が無く、外の画面で `api #123` と出せない。
- TUI の「4 承認待ち」には、`approval list` に出るほかの人の PR のレビューの行が、組と頼みごとのほかは出ていない (今の `readmodel.DashRows` は自分の変更だけを並べる)。印を出すには、まず行が要る。

## 何を変えるか

1. **「4 承認待ち」に、ほかの人の PR のレビューの行を出す** (design.md 1 章): 案か下書きがあるか、送り出しが保留・失敗のもの。
2. **その行を 2 行にする** (2 章): 2 行目に `案: 承認 ・ 受け入れ待ち 2 ・ 済み 3`、古い案なら `⚠ 案が古い`。組の中のレビューの件にも同じ 2 行目を出す。
3. **種類の案で絞る** (3 章): `/` に `proposal:` (`approve`・`comment`・`changes`・`none`) を足す。
4. **`approval list` と `list_approvals` に欄を足す** (5 章): `pr_number` と、`review_pr` の件の `review`。`schema_version` は変えない。人向けの表示にも同じものを出す。

## やらないこと

- 種類を選ぶ決まりを変えること。選ぶのは今までどおり確認の画面での人で、承認の案は初めの値にならない。
- 並べ替え、`f` の画面の欄、理由の文を一覧に出すこと。
- `yugao web` の一覧を変えること (design.md 6 章)。
- 一覧のために git や GitHub を読むこと。

## 影響

- `internal/domain/review` (`ApprovalCandidate`)・`internal/store` (`readonly_approval.go`・`proposal.go`)・`internal/app` (`approval_list.go`・`review_send.go`)・`internal/readmodel` (`approval_list.go`・`dash.go`・`cross.go`)
- `internal/wire` (`cross.go`)・`internal/tui` (`dash_*.go`)・`internal/cli` (`approval.go`)・`internal/mcpserver` (道具の説明)
- 文書 `docs/tui.md`・`docs/cli.md`・`docs/mcp.md`・`docs/agents.md` と英語版
