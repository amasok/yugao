# PR を出した後の題と本文の書き換えを、承認を通して送る (`edit_pr`・`update_pr`)

振る舞いを足す変更。Issue #166 (本文・追記と、Issue のコメントで決まった質問 1〜9。すべて推奨案) に応える。承認の核 (ADR 0100、`internal/app/approval_core.go`)・送り出しの表 (`opHandlers`、#142)・merge の承認 (`openspec/changes/archive/2026-12-04-review-response/` の 5.5・6.6)・承認の中身 (`openspec/changes/archive/2026-12-07-approval-show/`)・承認待ちの一覧 (`openspec/changes/archive/2026-12-14-approval-list/`) の上に作る。今の振る舞いは `openspec/specs/`。

## なぜ

- PR を出した後に、ひも付けるタスクが決まる・付け替える・2 つ目を足すことがある。今の `update_description` (MCP) と `review describe` (CLI) は PR を出した後は `ErrDescriptionPublished` で断り、TUI の `e` も PR を出す前だけ。結局 GitHub の画面か `gh pr edit` で直すことになり、yugao の承認を通らない。
- 同じホストの自作のダッシュボードが、決まった形の書き換え (本文の末尾にタスクの URL を 1 行) を、エージェントを通さずに CLI から積みたい。積むだけで、送るのは今までどおり人の承認 (TUI・Web) の後。

## 何を変えるか

1. **書き換えの案** (新しい表 `pr_edits`、質問 1 の B): PR を出した後の自分の変更に、題と本文の案を 1 つ置く。書き手 (`agent:mcp:<名前>`・`agent:cli`・`user:tui`) と、案を作ったときに見た GitHub の題と本文の要約 (`seen_*`、質問 4 の A) を持つ。出したときの `changes` の題と本文は書き換えない。
2. **案を置く口**: MCP の `update_description` と CLI の `review describe` が、PR を出した後の自分の変更では、送らずに案を置く。渡したものだけを案に入れ、渡さない方は GitHub のまま (質問 2 の A)。`discard: true` (CLI は `--discard`) で案を消す。ほかの人の PR では今までどおり断る。ユーザーが TUI で書いた案は、エージェントからは置き換えも消しもできない。
3. **今の題と本文を読む口** (質問 3 の A): 取り込みで `pr_snapshots` に GitHub の題と本文を写し、`get_review`・`review show --json` の `pr.title`・`pr.body` に `external: true` で出す。
4. **確認の画面 `edit_pr`** (TUI の `E`・`yugao web`。質問 9): 開くときに GitHub の題と本文を読み (before)、案から送る値 (after) を作り、差分を出す。画面の `e` でユーザーが直してよい (案の書き手は `user:tui`)。次のときは開かない: 案を作った後に GitHub で変わった (質問 4)、GitHub の題か本文に、画面で確かめられない文字がある (質問 6 の B)、ほかの承認が終わっていない (質問 7)、PR が開いていない。番は問わない。
5. **本文の印** (質問 5 の A): 案の中の `<!-- yugao:op=… -->` に見えるものは取り除き、before にある yugao の印は after の末尾に引き継ぐ。
6. **承認と送り出し**: 承認の種類 `edit_pr`、操作 `update_pr` (GraphQL `updatePullRequest`、変える欄だけ)。指紋はリポジトリ・PR の node id・viewer・変える欄・before・after・案の書き手。送る直前に GitHub を読み直し、after と同じなら送ったとみなし、before と違えば `保留`。応答が切れたら、次の送り出しで読み直して照合する (本文に印を入れない)。
7. **ほかの承認との関係** (質問 7): `edit_pr` の終わっていない操作があるあいだ、ほかの画面を開かない。逆も同じ。承認を積むときに、ほかの種類の承認を捨てない。
8. **`approval show` の `schema_version` を 2 に** (質問 8 の A): `screens[].kind` に `edit_pr`、`sends[].op` に `update_pr`。`--schema-version 1` (MCP の `get_approval` の `schema_version`) では `edit_pr` の画面を出さず、外した数を上の階層の `hidden_screens` に出す。#169 (`link_pr`) と同じリリースで 1 回だけ上げる。`status --json` は v1 のまま (`approval` は `?`)。
9. **マイグレーション 13**: `pr_edits` を作り、`pr_snapshots` に題と本文の列を足し、outbox を作り直して CHECK に `('edit_pr','update_pr')` を足す。

詳しくは design.md (データ・案・画面・承認・送り出し・段・決めること) と design-ui.md (TUI・Web・CLI・MCP の形とモック、出力、テスト)。

## やらないこと

- Web での題と本文の編集 (#168 でも扱わない)。Web は承認だけ。
- PR を出す前の題と本文の振る舞いを変えること (`changes` の列のまま)。
- 本文の末尾に 1 行足すだけの専用の操作。全体の置き換えと差分で足りる。
- 閉じた・merge 済みの PR の書き換え。
- ほかの人の PR の書き換え。
- エージェントが承認できる口。MCP と CLI は案を置くだけ。
- `status --json` の `schema_version` を上げること。
