## MODIFIED Requirements

### Requirement: 頼まれたレビューの読みはプロセスをまたいで間隔を守る
`yugao status --reviews` は、同じ範囲 (読む `owner/name` の集まり、入り口 `cli`・`mcp` ごと) を、どのプロセスのものも含めて前の読みから 60 秒以内・GitHub の上限で休む間 (1 分から倍に、15 分まで)・残りが 2 割を切った間は読まず、`reviews.state` を `wait` にして `retry_after_sec` を出す (MUST)。そのために `$XDG_STATE_HOME/yugao/others-read.json` (リポジトリの外、0600、64 KiB まで) に、範囲の鍵の sha256 ごとの時刻・休む時刻と長さ・GitHub の残り・入り口ごとの「組織のチームの読みを断られた時刻」だけをロックの中で書く。確かめられない・書けないときは問い合わせずに `unavailable`。1 回の読みは 20 秒で打ち切る。
根拠: 実装で書く (design.md 3 章、cross-organize の design-read.md 4 章)

#### Scenario: 続けて呼ぶ
- **WHEN** 同じフォルダで `yugao status --json --reviews` を 2 回続けて動かす
- **THEN** 2 回目の `reviews.state` は `wait` で `retry_after_sec` が 1 以上、偽の GitHub に届くのは 1 回目の分だけ

#### Scenario: 上限を受けたあと
- **WHEN** 偽の GitHub が上限を返したあと、別のプロセスで別のフォルダの `yugao status --json --reviews` を動かす
- **THEN** 偽の GitHub には何も届かず、`reviews.state` は `wait`

#### Scenario: 間隔のファイルがシンボリックリンク
- **WHEN** `others-read.json` をほかのファイルへのシンボリックリンクにして `yugao status --json --reviews` を動かす
- **THEN** リンクの先は書かれず、`reviews.state` は `unavailable` で、偽の GitHub には何も届かない

## ADDED Requirements

### Requirement: 状態の出力で自分の PR とチームの分けを読む
`yugao status --reviews` は、横断の画面と同じ読み (問い合わせの回数・間隔のファイルを変えない) から、まだ yugao にない自分の PR を `reviews.mine` (repo・number・title・head・base・draft・updated_at・worktree) と `reviews.counts.mine` に、各 PR の viewer の入っている依頼されたチームを `viewer_teams` に、それを確かめられたかを `reviews.viewer_teams_known` に足し、文の出力では「自分の PR (まだ yugao にない)」の段とチームの小見出しを出す (MUST)。キーは足すだけで `schema_version` は 1 のまま。自分の PR から始める口は作らず、文に「始めるには TUI」と書く。
根拠: 実装で書く (cross-organize の design.md 6 章、design-read.md 2・4 章)

#### Scenario: 自分の PR を読む
- **WHEN** 登録のフォルダで、`api` に結ばれていない viewer の PR #98 がある状態で `yugao status --json --reviews` を動かす
- **THEN** `reviews.mine` に #98 が head と base とともに出て、`reviews.counts.mine` が 1 で、偽の GitHub に届く問い合わせの回数は今と同じ

#### Scenario: TUI と同じ行
- **WHEN** 同じ偽の GitHub で横断の画面と `yugao status --json --reviews` を読む
- **THEN** 自分の PR とチームの分けは同じ PR になる

### Requirement: 状態の出力をリポジトリと作者で絞る
`yugao status` は `--repo <登録の名前>` (フォルダで動かしたとき) と `--author <login|@me>` で、横断の画面と同じ決まりで出力を絞り、JSON に `filter` を足す (MUST)。絞り込みは GitHub の読みを変えない。絞り込みは JSON の上限で切る前に行い、`reviews.counts` は絞ったあとの数、絞る前の数は `filter.before` に出す。登録にない名前の `--repo`・リポジトリの中での `--repo` (いつも)・形の違う `--author` は、何も読まずに終了コード 2 で止める。
根拠: 実装で書く (cross-organize の design.md 6 章、design-read.md 6 章)

#### Scenario: 作者で絞る
- **WHEN** 登録のフォルダで `yugao status --json --reviews --author alice` を動かす
- **THEN** `reviews.prs` は `alice` の PR だけで、`repos` の自分の変更と `reviews.mine` は空で、`filter.author` が `alice`

#### Scenario: 上限の外の PR も絞れる
- **WHEN** ほかの人の PR が 300 件あり、`alice` の PR が新しい順の 250 番目にある状態で `yugao status --json --reviews --author alice` を動かす
- **THEN** `reviews.prs` に `alice` の PR が出て、`filter.before` に絞る前の数が出る

#### Scenario: リポジトリの中の --repo
- **WHEN** 登録したリポジトリの中で、そのリポジトリの名前を付けて `yugao status --repo api` を動かす
- **THEN** 何も読まずに「--repo はフォルダで使います」と出て、終了コード 2

#### Scenario: 形の違う作者
- **WHEN** `yugao status --author 'a b'` を動かす
- **THEN** 何も読まず、偽の GitHub に何も届かず、終了コード 2
