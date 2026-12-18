## MODIFIED Requirements

### Requirement: GitHub の新着を見回る
`--follow --reviews` のときだけ、`status --reviews` と同じ読みと上限で、`--interval` (既定 5 分、2〜60 分) ごとに GitHub を読み、最初の読みを基準にして、それまでに見た一覧と比べて `review_requested`・`pr_opened`・`my_pr_activity` の行を出す (MUST)。`my_pr_activity` はレビューとコメントの増えた数だけで、中身を出さない。GitHub の行は 1 行ごとのカーソルを持たず、store にも残さない。`--follow` なしの `--reviews` は終了コード 2 で断る。
根拠: Issue #197 (external-tools の design-reviews.md)・#215

#### Scenario: 基準のあとに頼まれた
- **WHEN** `--follow --reviews` を始め、2 回目の読みまでに bob の PR acme/web#318 のレビューを自分に頼まれる
- **THEN** 1 回目の読みでは GitHub の行が出ず、2 回目の読みで `review_requested`・`repo: "acme/web"`・`number: 318`・`to: "me"` の 1 行が出る

#### Scenario: 自分の PR に指摘
- **WHEN** 自分の PR acme/api#61 にレビュー 1 つとコメント 2 つが付く
- **THEN** `my_pr_activity`・`reviews: 1`・`comments: 2` の 1 行が出て、指摘の本文はどの欄にも無い

## ADDED Requirements

### Requirement: MCP で GitHub の新着をカーソルで読む
`list_events` は `reviews: true` のとき、1 回の呼び出しで始めに 1 度だけ、同じ `repo` の `get_status` の `reviews: true` と同じ読みと上限で GitHub を読み、カーソルの GitHub の部分 (`_gh.<16 進 12 字>`) が指す前回の一覧 (基準) と比べて、CLI の `events --follow --reviews` と同じ形の新着の行を store の行より先に返す (MUST)。比べたあとの一覧は新しい `id` で足し、返す `cursor` と store の行の `cursor` にその `id` を付ける。GitHub の行に 1 行ごとのカーソルは付けず、store には何も書かない。
根拠: Issue #215 (hub-feed の design.md 2.1〜2.4)

#### Scenario: 基準のあとに頼まれた
- **WHEN** hub が `list_events` を `reviews: true`・`since` なしで呼び、返った `cursor` を残し、そのあと bob の PR acme/web#318 のレビューを自分に頼まれ、61 秒後に残した `cursor` で呼ぶ
- **THEN** 1 回目は `kind: "gap"`・`github: true` の 1 行だけ、2 回目は `review_requested`・`repo: "acme/web"`・`number: 318`・`to: "me"` の 1 行が返り、返った `cursor` の GitHub の部分は 1 回目と違う

### Requirement: GitHub の基準はサーバーのメモリに持つ
`list_events` の基準は MCP サーバーのメモリにだけ、範囲 (`repo`) ごとに 4 つまで持ち、5 つ目で一番古いものを捨てる (MUST)。使った基準も捨てずに残す。基準が無いとき (GitHub の部分が無い・知らない `id`・別の範囲の `id`・起動し直した) は、読んだものを基準にして、新着を出さずに `kind: "gap"`・`github: true` の 1 行を出す。
根拠: Issue #215 (hub-feed の design.md 2.3)

#### Scenario: 同じカーソルで呼び直す
- **WHEN** 新着を受け取れなかった hub が、61 秒後に前の `cursor` でもう 1 度呼ぶ
- **THEN** 同じ `review_requested` の行がもう 1 度返る

#### Scenario: 起動し直したサーバー
- **WHEN** MCP サーバーを起動し直したあと、前のサーバーが返した `cursor` で `reviews: true` を呼ぶ
- **THEN** GitHub の新着の行は無く、`gap`・`github: true` の 1 行と、カーソルより後の store の出来事が返る

#### Scenario: 4 つを越えた基準
- **WHEN** 同じ範囲で、基準の無いカーソルから 5 回続けて (間隔を空けて) 呼び、1 回目に返った `cursor` で 6 回目を呼ぶ
- **THEN** 6 回目は `gap`・`github: true` の行になる

### Requirement: GitHub を読めなかった回と待つ間
`list_events` の `reviews: true` は、上限で読まなかったときは `kind: "wait"` と `retry_after_sec`、ほかの理由で読めなかったときは `kind: "unavailable"` と `reason` (`unavailable`・`failed`) の 1 行を出し、基準とカーソルの GitHub の部分を変えず、store の行はそのまま返す (MUST)。`wait_sec` の間は store の出来事だけを待ち、GitHub を読み直さない。新着か `gap` の行があれば待たない。
根拠: Issue #215 (hub-feed の design.md 2.1・2.4)

#### Scenario: 上限
- **WHEN** 前の読みから 60 秒たたないうちに `reviews: true`・`wait_sec: 0` で呼び、その間に store に `approval_sent` が 1 つ増えていた
- **THEN** `kind: "wait"`・`retry_after_sec` の 1 行と `approval_sent` の行が返り、偽の GitHub には問い合わせが届かず、返った `cursor` の GitHub の部分は渡したものと同じ

#### Scenario: 待つ間に GitHub を読み直さない
- **WHEN** `reviews: true`・`wait_sec: 300` で呼び、新着が無く、120 秒後に store に出来事が 1 つ増える
- **THEN** その出来事が返るまでに、偽の GitHub への問い合わせは 1 回の読みの分だけ

### Requirement: GitHub の行は切らない
`list_events` の `limit` と 512 KiB の切り詰めは store の行だけに効き、GitHub の行は切らない (MUST)。CLI の `yugao events --since` は、カーソルの GitHub の部分を受け付けて捨て、出すカーソルに付けない。`reviews` を省いた `list_events` は、`since` の GitHub の部分を返す `cursor` にそのまま運ぶ。
根拠: Issue #215 (hub-feed の design.md 2.2・2.4)

#### Scenario: limit が 1
- **WHEN** 新着が 3 つあり store に出来事が 2 つある状態で、`reviews: true`・`limit: 1` で呼ぶ
- **THEN** GitHub の 3 行と store の 1 行が返り、`more: true`

#### Scenario: MCP のカーソルを CLI に渡す
- **WHEN** `list_events` の `reviews: true` が返した `cursor` (`_gh.<id>` で終わる) を `yugao events --since` に渡す
- **THEN** 形の誤りにならず、そのカーソルより後の store の出来事が出て、出るカーソルに `gh` の部分が無い
