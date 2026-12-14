## MODIFIED Requirements

### Requirement: 状態を読むだけのコマンド
yugao は `yugao status [--json]` を持ち、起動した場所のリポジトリ (bare の worktree を含む。リポジトリの外では全体の登録のすべて) の変更ごとの番・状態・送り出しの状態・未解決と返事がまだのスレッドの数と、全体の数を出す (MUST)。どの指定でも store を作らない・移さない・直さない、登録のファイルを書かない、取ってこない、書き手を持たない。`--reviews` なしでは加えて、ファイルを作らない・変えない (SQLite の `-shm`・`-wal` のほか)、GitHub に問い合わせない。`--reviews` のとき書くのは `others-read.json` だけ。store は読むだけで開き、状態 (`nodata`・`older`・`newer`・`missing`) と bare の印を出す。
根拠: 実装で書く (status-json の design.md 1〜3 章、ghq-anywhere の design-cli.md 1 章)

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
- **WHEN** `acme/api` (読める)・`acme/web` (手元にない)・`acme/infra` (bare、store なし)・`docs` (`path`、古い版) を登録して、ホームで `yugao status --json` を動かす
- **THEN** `mode` が `folder` で、`repos` に 4 つが登録の順に `ok`・`missing`・`nodata` (`bare: true`)・`older` で出て、`api` の変更が `rows` に出て、ghq は動かない

#### Scenario: 登録のないフォルダ
- **WHEN** `repos.toml` も `folders.toml` もない状態で、リポジトリの外で `yugao status --json` を動かす
- **THEN** `repos` が空で、`note` に登録がないことが出て、終了コード 0 になる

## ADDED Requirements

### Requirement: 全体の登録を読み書きする CLI
yugao は `yugao repos` を持ち、`list [--json]` (全体の登録と、それぞれの手元の場所・形・状態) と `search <owner> [--json]` (GitHub の owner のリポジトリ。同じ owner は state のフォルダの `repos-read.json` で 60 秒あけ、エージェントの GitHub の読みの回数に数える) は読むだけで、`add`・`remove`・`set-worktrees`・`get` は標準入力と標準出力が端末で、変える中身を出して利用者が `y` を打ったときだけ書く・取ってくる (MUST)。端末でなければ何も書かず終了コード 2 で止まる。出力の文字列は termsafe を通す。
根拠: 実装で書く (ghq-anywhere の design-cli.md)

#### Scenario: エージェントのシェルから登録しない
- **WHEN** 標準入力をパイプにして `yugao repos add acme/web` と `yugao repos get acme/web` を動かす
- **THEN** どちらも終了コード 2 で止まり、`repos.toml` は変わらず、`ghq` は動かない

#### Scenario: 一覧を読む
- **WHEN** `acme/api` (手元) と `acme/web` (手元にない) を登録して `yugao repos list --json` を動かす
- **THEN** `repos` に 2 つが `state` が `ok` と `missing` で出て、ファイルは何も変わらない

#### Scenario: 検索の間隔
- **WHEN** `yugao repos search acme` を 2 回続けて動かす
- **THEN** 偽の GitHub への問い合わせは 1 回目の分だけで、2 回目は「60 秒あけてください」で止まる
