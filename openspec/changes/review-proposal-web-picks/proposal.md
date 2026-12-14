# エージェントのレビューの種類の案と、Web の確認の画面での選び (`review-proposal-web-picks`)

振る舞いを足す変更。Issue #168 (本文と、Issue のコメントで決まった質問 1〜7。すべて推奨案: 1:B、2:B、3:B、4:A、5:推奨のとおり、6:足す、7:B) に応える。7:B のとおり、前半 (段 a・b) と後半 (段 c・d) に分け、別の PR にする。ほかの人の PR のレビュー (`openspec/changes/archive/2026-12-06-review-others/`)、承認の中身 (`openspec/changes/archive/2026-12-07-approval-show/`)、ブラウザの承認 (`openspec/changes/archive/2026-12-07-web-approval/`、ADR 0112)、レビュアーの案 (`openspec/changes/archive/2026-12-05-request-reviewers/`) の上に作る。

## なぜ

- ほかの人の PR のレビューで、エージェントは行のコメントと本文を下書きできるが、種類 (コメント・承認・変更の要求) と送り方 (すぐ送る・下書きに積む) の案を出せない。毎回 TUI の `v`・`p` で選び直している。
- `yugao web` の確認の画面は、merge の方法・レビューの種類・送る返信・draft・レビュアーが TUI の初めの選びのままで、変えるには TUI に移る。承認の場所が 2 か所に分かれる。

## 何を変えるか

### 前半 (段 a・b): エージェントのレビューの案

1. **案を置く口**: MCP の `propose_review` (17 個目の道具) と CLI の `yugao review propose`。ほかの人の PR の変更 (`theirs`) だけに、種類 `event` と送り方 `send_mode` の案 (片方だけでもよい) と理由 `reason` (1 KiB まで) を置く。全体を置き換え、`discard: true` (CLI は `--discard`) で消す。GitHub には何も送らない。書き手はエージェントだけ (新しい Op `propose_review`)。
2. **案は初期値にとどまる**: TUI の確認の画面 (`S`)・`approval show`・`yugao web` は、案を初めの値にして「agent の案」の印を付ける。ただし `APPROVE` は初めの値にせず (質問 1 の B)、「agent は承認を勧めています」と出すだけで、人が `v` で選ぶ。案は案を置いたときの head に結び、head が変わったら初めの値にしない。
3. **`approval show --json`**: `submit_review` の `sends[]` に `proposed_event`・`proposed_send_mode`・`proposed_by`・`proposed_reason` を足す (鍵の追加なので `schema_version` は 1 のまま)。
4. **マイグレーション 15**: 表 `review_proposals` を作る (outbox は作り直さない)。
5. 文書: mcp.md の「種類は人だけが選ぶ」を「エージェントは案を出せる。案は初めの値にとどまり、選んで承認するのは人」に改める。

### 後半 (段 c・d): Web の確認の画面での選び

6. `yugao web` の確認の画面に、TUI と同じ選びを出す: 項目ごとの含める・外す・送るときに解決 (`space`・`x`)、種類 (`v`)、送り方 (`p`)、レビュアーの含める・外す (今の候補だけ。足すのは TUI、質問 2 の B)、Asana のリンク (`t`)、draft (`D`)、merge の方法。
7. 選びの変更は `POST /api/screens/pick` (守りは今の `POST` と同じ)。変更だけでは何も送らず、store にも書かない (サーバーのメモリに画面ごとに持つ、質問 4 の A)。GitHub は読み直さず (質問 3 の B)、開いたときの読みに選びを当てて画面と指紋を作り直す。
8. 承認の前の作り直し (`WebScreenAgain`) に選びを渡し、作り直した画面に同じ選びを当てて、指紋と見せた中身を比べる (今の決まりのまま)。選びを変えると、出していた challenge は捨てる。
9. ADR 0115 を足し、ADR 0112 の表の「Web の送るものの選び ×」を改める。

詳しくは design.md (全体・前半・順番・決めること) と design-web.md (後半)。

## やらないこと

- 本文の編集 (`e`) を Web で行うこと。レビュアーを名前で足すこと (`+`) を Web で行うこと。
- Web の選びを store に書くこと (TUI と共有しない)。Web に `pick_reply` などの書き込みを許すこと。
- エージェントが承認できる口。案を承認に使う口。案を GitHub に送る口。
- 自分の PR の変更への種類の案 (自分の PR にはレビューの種類がない)。merge の方法・レビュアー以外の案。
- 案を本文の文言から読み取ること。
- TUI の確認の画面の見た目・キーを変えること (印と注記を足すだけ)。
- `approval show` の `schema_version` を上げること。
