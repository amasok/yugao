# status-report Specification

## Purpose

変更ごとの番・状態・送り出しの状態とスレッドの数を、TUI の外 (CLI の `yugao status [--json]` と MCP の `get_status`) から読むだけで出す振る舞いの基準。何も書かず・作らず・移さず、`--reviews` (MCP では `reviews: true`) なしでは GitHub にも問い合わせない。`--reviews` のときは、登録したリポジトリのレビューを頼まれた PR を GitHub から読むだけで出す (書くのは state のフォルダの間隔のファイルだけ。Issue #66 の変更 `status-reviews` (archive))。JSON の形 (`schema_version` つき) を外の画面に約束する。コンテキストは「表示」と「ローカルの保存」(docs/design/context-map.md)。今の実装は `internal/readmodel/status.go`、`internal/app/status.go`、`internal/wire/status.go`、`internal/cli/status.go`、`internal/mcpserver` の `get_status`。Issue #30 の変更 `status-json` (archive) で作った。

## Requirements

### Requirement: 状態を読むだけのコマンド
yugao は `yugao status [--json]` を持ち、起動した場所のリポジトリ (リポジトリでないフォルダでは、横断の画面で登録したリポジトリ) の変更ごとの番・状態・送り出しの状態・未解決と返事がまだのスレッドの数と、全体の数を出す (MUST)。どの指定でも store を作らない・移さない・直さない、`folders.toml` を書かない、書き手を持たない。`--reviews` なしでは加えて、ファイルを作らない・変えない (SQLite が既にある `.git/yugao` の中に作る `-shm`・`-wal` のほか)、GitHub に問い合わせない。`--reviews` のとき書くのは `others-read.json` だけ。store は横断の画面と同じ読むだけの開き方で開き、store のないリポジトリは `nodata`、版の違う store は `older` / `newer` として出す。
根拠: 実装で書く (status-json の design.md 1〜3 章)

#### Scenario: store のないリポジトリ
- **WHEN** yugao を使ったことのないリポジトリの中で `yugao status --json` を動かす
- **THEN** `repos[0].status` が `nodata` で終了コード 0 になり、`.git/yugao` はできない

#### Scenario: 版の古い store を移さない
- **WHEN** 古い版の yugao で作った store のあるリポジトリで `yugao status --json` を動かす
- **THEN** `repos[0].status` が `older` になり、store の `user_version` は変わらず、`backups/` はできない

#### Scenario: GitHub に問い合わせない
- **WHEN** 偽の GitHub を向けた状態で、`--reviews` を付けずに `yugao status` を動かす
- **THEN** 偽の GitHub には何も届かず、出力に `reviews` のキーはなく、state のフォルダに何もできない

#### Scenario: 登録したリポジトリを読む
- **WHEN** `api` (読める)・`web` (store なし)・`docs` (古い版) を登録したリポジトリでないフォルダで `yugao status --json` を動かす
- **THEN** `mode` が `folder` で、`repos` に 3 つが登録の順に `ok`・`nodata`・`older` で出て、`api` の変更が `rows` に出る

#### Scenario: 登録のないフォルダ
- **WHEN** 何も登録していない、リポジトリでないフォルダで `yugao status --json` を動かす
- **THEN** `repos` が空で、`note` に登録がないことが出て、終了コード 0 になる

### Requirement: 約束した JSON の形
`yugao status --json` は、`schema_version` (今は 1)・`mode` (`repo` / `folder`)・`read_at`・`note`・`totals`・`repos` を持つ JSON を出し、`repos` の要素と `rows` の要素は横断の画面の行と同じキーと値の集合にする (MUST)。`schema_version` が同じあいだは、キーを消さない・名前を変えない・意味と値の集合を変えない。`totals.needs_you` は、印が「あなたの番」「保留」「失敗」の行の数の和にする。
根拠: 実装で書く (design.md 4 章)

#### Scenario: 承認待ちの数
- **WHEN** あなたの番が 1 件、保留が 1 件、エージェントの番が 1 件の store で `yugao status --json` を動かす
- **THEN** `totals.needs_you` が 2、`totals.user` が 1、`totals.held` が 1、`totals.agent` が 1 になる

#### Scenario: 形の版
- **WHEN** `yugao status --json` を動かす
- **THEN** 出力の `schema_version` が 1 で、キーの集合 (入れ子を含む) と `status`・`turn`・`state`・`mark` などの値の集合が、テストで固定した表とちょうど同じ

### Requirement: 状態の出力でも store の中身を信用しない
`yugao status` は、各 store の中身を sandbox から書き換えられたものとして扱い、横断の画面と同じ確かめ (開く前後の種類・持ち主・権限・すり替え・大きさ) を通ったものだけを読み、文字列を termsafe で洗って 256 文字で切り、数を 0〜9,999 (超えたら 10,000) に収め、決まった集合にない値を `"?"` にして出す (MUST)。PR の URL・説明・コメントの本文・差分は出さない。1 つのリポジトリが読めなくても、ほかのリポジトリは出す。
根拠: 実装で書く (design.md 7 章、#15 の design 5.1・5.2)

#### Scenario: 書き換えられた store
- **WHEN** 題に制御文字と向きを変える文字、`turn` に `boss`、未解決の数に負の値を書き込んだ store で `yugao status --json` を動かす
- **THEN** 題から制御文字と向きを変える文字が除かれ、`turn` は `"?"`、`unresolved` は 0 になる

#### Scenario: シンボリックリンクの store
- **WHEN** `yugao.db` をほかのファイルへのシンボリックリンクにしたリポジトリを含むフォルダで `yugao status --json` を動かす
- **THEN** そのリポジトリは `unreadable` になってリンクの先は開かれず、ほかのリポジトリは出る

### Requirement: 頼まれたレビューとほかの人の PR を読むだけで出す
`yugao status --reviews` は今の出力に `reviews` を足し、登録 (`folders.toml`) の `owner/name` のリポジトリ (リポジトリの中ではその登録だけ) の、viewer 以外の開いている PR を、横断の画面と同じ読み方 (query だけ) で `direct`・`team`・`none` の順に出す (MUST)。各行は store の `theirs` の変更の id (`reviewing_change`) も持つ。`reviews.state` は `ok`・`wait`・`unavailable`・`failed` で、`ok` でなければ `prs` は空でわけを持つ。`.git/config` と `repo_meta` は読む先に使わない。読んだ PR はどこにも書かない。`schema_version` は 1 のままで、`reviews` のキーも約束に入れる。出力できれば終了コードは 0。
根拠: 実装で書く (design.md 1・2・4・5 章)

#### Scenario: 3 つに分けて出す
- **WHEN** `api` に viewer が直接指定された PR、`web` に viewer の入っているチームが指定された PR、`infra` に指定のない PR がある登録のフォルダで `yugao status --json --reviews` を動かす
- **THEN** `reviews.state` が `ok` で、`prs` が `direct`・`team`・`none` の順に 1 行ずつ出て、偽の GitHub には query だけが届き mutation は届かない

#### Scenario: レビュー中の PR
- **WHEN** `api` の store に PR #52 の `theirs` の開いた変更があり、`yugao status --json --reviews` を動かす
- **THEN** #52 の行の `reviewing_change` がその変更の id になる

#### Scenario: 読む先をすり替える
- **WHEN** 登録が `octo/hello` のリポジトリの中で、`.git/config` の remote と store の `repo_meta` を別のリポジトリに書き換えて `yugao status --json --reviews` を動かす
- **THEN** 偽の GitHub に届く query の宛先は `octo/hello` のまま

#### Scenario: 登録のないリポジトリ
- **WHEN** 横断の画面で登録していないリポジトリの中で `yugao status --json --reviews` を動かす
- **THEN** `reviews.state` が `unavailable` でわけが出て、偽の GitHub には何も届かず、終了コード 0

### Requirement: 頼まれたレビューの読みはプロセスをまたいで間隔を守る
`yugao status --reviews` は、同じ範囲 (読む `owner/name` の集まり) を、どのプロセスのものも含めて前の読みから 60 秒以内には読まず、GitHub の上限で休む間 (1 分から倍に、15 分まで) と残りが 2 割を切った間も読まず (範囲は入り口 `cli`・`mcp` ごとに分ける)、そのときは `reviews.state` を `wait` にして `retry_after_sec` を出す (MUST)。そのために、`$XDG_STATE_HOME/yugao/others-read.json` (リポジトリの外、0600、64 KiB まで) に、範囲の鍵の sha256 ごとの時刻と、休む時刻とその長さと、GitHub の残りだけをロックの中で書く。このファイルを確かめられない・書けないときは GitHub に問い合わせずに `unavailable` にする。1 回の読みは 20 秒で打ち切る。
根拠: 実装で書く (design.md 3 章)

#### Scenario: 続けて呼ぶ
- **WHEN** 同じフォルダで `yugao status --json --reviews` を 2 回続けて動かす
- **THEN** 2 回目の `reviews.state` は `wait` で `retry_after_sec` が 1 以上、偽の GitHub に届くのは 1 回目の分だけ

#### Scenario: 上限を受けたあと
- **WHEN** 偽の GitHub が上限を返したあと、別のプロセスで別のフォルダの `yugao status --json --reviews` を動かす
- **THEN** 偽の GitHub には何も届かず、`reviews.state` は `wait`

#### Scenario: 間隔のファイルがシンボリックリンク
- **WHEN** `others-read.json` をほかのファイルへのシンボリックリンクにして `yugao status --json --reviews` を動かす
- **THEN** リンクの先は書かれず、`reviews.state` は `unavailable` で、偽の GitHub には何も届かない

### Requirement: 頼まれたレビューの文字列を信用しない
`reviews` の題・login・チーム・わけは GitHub から来たものとして termsafe で洗い、題とチームは 256 文字、login は 64 文字、わけは 200 文字で切り、チームは 1 行に 10 個まで、行は 200 まで (超えた数は `more`) にする (MUST)。`reviewing_change` は store から来たものとして洗って 64 文字で切る。チームの依頼を確かめられない (検索の失敗・`read:org` がない・件数の超過) ときは、チームに依頼された PR を `none` に `team_unsure: true` で出し、`team_note` に TUI と同じわけを出し、`state` は `ok` のままにする。PR の本文・コメント・URL は出さない。
根拠: 実装で書く (design.md 7・8 章)

#### Scenario: 書き換えられた題
- **WHEN** 題に制御文字と向きを変える文字と 1,000 文字、チームを 50 個持つ PR を偽の GitHub が返す
- **THEN** 題は洗われて 256 文字に切れ、`teams` は 10 個になる

#### Scenario: チームを確かめられない
- **WHEN** 検索が権限のエラーを返す偽の GitHub で、チームが指定された PR がある状態で `yugao status --json --reviews` を動かす
- **THEN** その PR は `ask` が `none`・`team_unsure` が `true` で出て、`team_note` にわけが出て、`reviews.state` は `ok`

### Requirement: 状態の出力で PR 予定を読む
`yugao status` は `--planned` を付けたときだけ、横断の画面と同じ読み方で PR 予定を `planned` のキーに足し、付けないときは今のまま (MUST)。範囲は今の `status` と同じで、フォルダではそのフォルダの `worktrees` で登録したリポジトリすべてを横断の画面と同じ並びと上限で読み、リポジトリの中では共通ディレクトリで照らし合わせた登録のフォルダの `worktrees` を使う (worktree の中でも元のリポジトリ)。登録・`worktrees` が無いときは `state` を `unavailable` にして worktree を探さない。何も書かず、GitHub に問い合わせない。`worktree` は相対パスだけを出す。
根拠: 実装で書く (cross-planned の design.md 5 章)

#### Scenario: PR 予定を読む
- **WHEN** `worktrees = ".worktrees"` を設定したフォルダで、変更の無い worktree `add-cache` のある `api` の中で `yugao status --json --planned` を動かす
- **THEN** `planned.state` が `ok` で、`planned.rows` に `{"repo":"api","branch":"add-cache","worktree":".worktrees/add-cache"}` が出て、偽の GitHub には何も届かない

#### Scenario: 付けないときは今のまま
- **WHEN** 同じリポジトリで `yugao status --json` を動かす
- **THEN** 出力に `planned` のキーが無く、worktree の中のファイルは開かれない

#### Scenario: 設定が無い
- **WHEN** `worktrees` の無いフォルダに登録したリポジトリで `yugao status --json --planned` を動かす
- **THEN** `planned.state` が `unavailable` で `rows` が空、終了コードは 0

#### Scenario: フォルダで読む
- **WHEN** `worktrees = ".worktrees"` で `api`・`web` を登録したリポジトリでないフォルダで `yugao status --json --planned` を動かす
- **THEN** `mode` が `folder` で、`planned.rows` に `api` と `web` の PR 予定が登録の順に出る
