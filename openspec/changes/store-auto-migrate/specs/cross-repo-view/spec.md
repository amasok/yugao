## MODIFIED Requirements

### Requirement: 版の古い store は、確かめてから移して入る
横断の画面は、「版が違います (古い yugao のデータ)」の行の `enter` で、今の版と移す先の版・古い yugao で開けなくなること・`backups/` に写しを残すことを出して確かめ、`y` のときだけ移してからそのリポジトリの画面に入る (MUST)。一覧を作るとき・取り込むときは移さず、新しい版の store の行では入らない。確かめずに移すのは、設定 `[store] migrate = "auto"` が効いているときの、起動のあとの 1 回だけ。
根拠: 実装で書く (design.md 8.5、ADR 0111)、Issue #377 (store-auto-migrate の design.md 3 章)

#### Scenario: 確かめて移す
- **WHEN** 古い版の store の行で `enter` を押し、確かめの画面で `y` を押す
- **THEN** `backups/` に移す前の写しができ、store が今の版になり、そのリポジトリの一覧が開く

#### Scenario: やめる
- **WHEN** 古い版の store の行で `enter` を押し、確かめの画面で `n` を押す
- **THEN** 横断の画面に戻り、`yugao.db` は開く前と同じバイト列のままで、`backups/` もできない

#### Scenario: 新しい版は移さない
- **WHEN** 新しい版の store の行で `enter` を押す
- **THEN** 確かめの画面は出ず、「新しい yugao で開いてください」と出る

#### Scenario: 設定が無ければ自動で移さない
- **WHEN** `[store] migrate` の設定が無いまま、古い版の store を持つ登録が 2 つある `yugao tui` を開く
- **THEN** どちらの `yugao.db` も開く前と同じバイト列のままで、行は「版が違います (古い yugao のデータ)」のまま

## ADDED Requirements

### Requirement: 設定で、起動のあとに版の古い store を続けて移す
`yugao tui` は、設定 `[store] migrate = "auto"` が効いているとき、登録したリポジトリの最初の読みのあとに 1 回だけ、版の古い store を 1 つずつ順に、手で `y` を押したときと同じ確かめと写しを通して移さなければならない (MUST)。1 つ移せなくてもほかは続け、終わったら移した数を 1 行で知らせ、移せなかったものは「版が違います」の行のまま残して、リポジトリの管理の行にわけを出す。bare の形の登録と、今の版の写しが `backups/` にもうある store は、自動では移さない。写しを作れなければ移さない。
根拠: Issue #377 (store-auto-migrate の design.md 3・4 章)

#### Scenario: 2 つとも移る
- **WHEN** 設定が効いていて、古い版の store を持つ登録が 2 つある `yugao tui` を開く
- **THEN** どちらも今の版になり、それぞれの `backups/` に移す前の写しができ、「2 個の store を移しました」と出る

#### Scenario: 片方をほかの yugao が使っている
- **WHEN** 片方の store の書き込みのロックをほかのプロセスが持ったまま開く
- **THEN** そちらは元の版のまま行に残って「ほかの yugao が使っています」と出て、もう片方は移る

#### Scenario: 同じ版の写しがある
- **WHEN** 版 34 の store の `backups/` に `yugao-v34-` で始まる写しがある状態で開く
- **THEN** その store は移されず、写しも増えず、行にわけが出て、`enter` → `y` では移せる

#### Scenario: 繰り返さない
- **WHEN** 自動で移せなかった登録があるまま、`ctrl+r` で読み直す
- **THEN** もう一度は試さない

### Requirement: 自動で移す設定は利用者の config.toml だけから効かせる
yugao は、`[store] migrate = "auto"` を、持ち主が利用者でほかの人が書けず、そこまでのリンクをたどれて、その道筋が登録したリポジトリと worktree の中を通らない `config.toml` から読んだときだけ効かせなければならない (MUST)。通らないとき・値が誤っているときは `"ask"` として動き、わけを出す。`yugao mcp`・`yugao web`・`approval list`・`status`・`events` は、この設定があっても store を移さない。
根拠: Issue #377 (store-auto-migrate の design.md 2・5 章)

#### Scenario: ほかの人が書ける設定
- **WHEN** グループが書ける `config.toml` に `[store] migrate = "auto"` を書いて `yugao tui` を開く
- **THEN** store は移されず、設定を使わないわけが出る

#### Scenario: リポジトリの中へのリンク
- **WHEN** `config.toml` が登録したリポジトリの中のファイルへのリンクで、そこに `migrate = "auto"` がある
- **THEN** store は移されず、設定を使わないわけが出る

#### Scenario: 読むだけの道は移さない
- **WHEN** 設定が効いているまま、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 古い版の store は移されず、そのリポジトリは「版が違います」のまま出る

### Requirement: 端末から版の古い store をまとめて移す
`yugao repos migrate --all` は、登録したリポジトリの版の古い store を、`yugao tui` の自動と同じ確かめ・写し・移さないものの決まりで順に移し、リポジトリごとに 移した・もう新しい・移せない (わけ) を出さなければならない (MUST)。設定 `[store] migrate = "auto"` が効いていなければ、端末で `y` と答えたときだけ移し、端末でなければ何も移さずに断る。確かめを飛ばすフラグは持たない。`--json` では `result` (`migrated`・`current`・`not_migrated`) と決まった言葉の `reason` を出し、版の古い store が残れば 0 でない終了コードで終える。
根拠: Issue #377 (store-auto-migrate の design.md 6 章)

#### Scenario: 設定があればスクリプトから移せる
- **WHEN** 設定が効いていて、端末でない所から `yugao repos migrate --all --json` を動かす
- **THEN** 古い版の store が移り、`repos` の各件に `result` が出て、終了コードは 0

#### Scenario: 設定が無く端末でもない
- **WHEN** 設定が無いまま、端末でない所から `yugao repos migrate --all` を動かす
- **THEN** どの store も開く前と同じバイト列のままで、終了コードは 2

#### Scenario: 1 つ移せない
- **WHEN** 2 つのうち片方のロックをほかのプロセスが持ったまま動かす
- **THEN** 片方は `migrated`、もう片方は `not_migrated` で `reason` が `busy`、終了コードは 1
