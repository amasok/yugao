# status-report Specification

## Purpose

変更ごとの番・状態・送り出しの状態とスレッドの数を、TUI の外 (CLI の `yugao status [--json]` と MCP の `get_status`) から読むだけで出す振る舞いの基準。何も書かず・作らず・移さず、GitHub にも問い合わせない。JSON の形 (`schema_version` つき) を外の画面に約束する。コンテキストは「表示」と「ローカルの保存」(docs/design/context-map.md)。今の実装は `internal/readmodel/status.go`、`internal/app/status.go`、`internal/wire/status.go`、`internal/cli/status.go`、`internal/mcpserver` の `get_status`。Issue #30 の変更 `status-json` (archive) で作った。

## Requirements

### Requirement: 状態を読むだけのコマンド
yugao は `yugao status [--json]` を持ち、起動した場所のリポジトリ (リポジトリでないフォルダでは、横断の画面で登録したリポジトリ) の変更ごとの番・状態・送り出しの状態・未解決と返事がまだのスレッドの数と、全体の数を出す (MUST)。このコマンドは何も書かない: store を作らない・移さない・直さない (SQLite が既にある `.git/yugao` の中に作る `-shm`・`-wal` のほか、ファイルを作らない・変えない)、`folders.toml` を書かない、GitHub に問い合わせない、書き手を持たない。store は横断の画面と同じ読むだけの開き方で開き、store のないリポジトリは `nodata`、版の違う store は `older` / `newer` として出す。
根拠: 実装で書く (design.md 1〜3 章)

#### Scenario: store のないリポジトリ
- **WHEN** yugao を使ったことのないリポジトリの中で `yugao status --json` を動かす
- **THEN** `repos[0].status` が `nodata` で終了コード 0 になり、`.git/yugao` はできない

#### Scenario: 版の古い store を移さない
- **WHEN** 古い版の yugao で作った store のあるリポジトリで `yugao status --json` を動かす
- **THEN** `repos[0].status` が `older` になり、store の `user_version` は変わらず、`backups/` はできない

#### Scenario: GitHub に問い合わせない
- **WHEN** 偽の GitHub を向けた状態で `yugao status` を動かす
- **THEN** 偽の GitHub には何も届かない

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
