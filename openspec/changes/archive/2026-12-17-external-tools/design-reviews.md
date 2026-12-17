# 設計: `yugao events --follow --reviews` (GitHub の新着の見回り)

全体・store の出来事・カーソル・セキュリティ・決めることは design.md。ここは `--reviews` だけ (tasks.md の段階 3)。

- `--reviews` は `--follow` と一緒のときだけ使える (無ければ「--reviews は --follow と一緒に使います」で終了コード 2)。GitHub の行は store に残さず、カーソルも付けないため、一度だけの読みでは前回と比べられない。
- 見回り: 今の `status --reviews` と同じ読み (`app.NewGatedOthers`、同じ範囲は 60 秒に 1 回・エージェントの読みと合わせて 1 時間 30 回・`others-read.json`)。間隔は `--interval` (既定 5 分、2 分〜60 分)。
- 上限との釣り合い: 1 回の読みの問い合わせは `1 + ceil(リポジトリの数 / 10) + owner の数` (`app.readingQueries`、少なくとも 3) で、エージェントの読み (`agent-sync.json` の 1 時間 30 回) に数える。5 分ごとだと 1 時間に 36 回以上になり、見回りだけで上限を越えて agent の `sync_reviews`・`get_status` の分も食う。そこで、見回りが 1 時間に使うのを上限の半分 (15 回) までにする: 間隔を `max(--interval, ceil(60 分 × 1 回の問い合わせ / 15))` に延ばし、延ばしたときは始めに `kind: "interval"` の行 (`interval_sec`・`requested_sec`・summary「登録の数から、見回りの間隔を 12 分にします」。カーソルは付けない) を 1 行出す。登録を読み直して数が変わったら、次の間隔から合わせ、間隔が変わったときだけ `interval` の行をもう 1 行出す (決めること 5。#197 で決定)。
- 最初の読みは「基準」にして、行を出さない (過去を出さない)。基準より後の読みで、これまでに見た一覧と比べて次を出す:

| `kind` | 出す時 | 欄 |
|---|---|---|
| `review_requested` | 自分かチームに頼まれた PR が、前回の一覧に無かった | `repo`・`number`・`title`・`author`・`to` (`me`・`team`)・`team` |
| `pr_opened` | 登録したリポジトリのほかの人の開いた PR が、前回の一覧に無かった | `repo`・`number`・`title`・`author` |
| `my_pr_activity` | 自分の PR のレビューの数かコメントの数が、前回より増えた | `repo`・`number`・`title`・`reviews`・`comments` (増えた数) |
| `wait` | 上限に当たって読めなかった | `retry_after_sec` |
| `interval` | 登録の数から見回りの間隔を延ばした (始めと、間隔が変わったとき) | `interval_sec`・`requested_sec` |

- `my_pr_activity` の数: 今の検索 (`internal/github/others.go` の `othersSearchQuery` の `mine`) に `reviews { totalCount }`・`comments { totalCount }` を足して読む (問い合わせの回数は変わらない)。自分のレビュー・コメントも数に入る (人に「TUI で見てください」と知らせる用途には足りる。design.md の決めること 3)。中身は読まない。
- 一部だけ読めた回: 回数を保つために後ろの owner を切った読み (`cutOwner`)、owner ごとの検索の失敗、検索の `first: 100` に入りきらなかったもの (`issueCount` が行の数より多い) がある。比べに使う「見た PR の組」は、前の組と今回読めたものを合わせたものにし、組から外すのは、その範囲 (scope と検索) を今回すっかり読めて、そこに無かったときだけにする。読めなかった範囲は前の組をそのまま持ち越すので、戻ってきた PR を出し直さない。
- 見た PR の組とレビュー・コメントの数は、プロセスのメモリにだけ持つ。プロセスを止めて始め直すと、その間の GitHub の新着は出ない。始め直したときに今の一覧が要るなら、`yugao status --reviews --json` を 1 回読む (docs/cli.md に書く)。
- `wait`: 上限のときは `retry_after_sec` だけ待ってから読み直す (`--interval` より長ければそちら)。同じ待ちが続く間は 1 回だけ出す。GitHub のほかの誤り (認証など) は行にせず、標準エラーに 1 行出して次の間隔で読み直す。
- 一度に出す GitHub の行は、1 回の読みで 100 行まで (超えたら `kind: "more"` の 1 行で数だけ)。
