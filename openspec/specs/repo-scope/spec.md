# repo-scope Specification

## Purpose

yugao の外に出すリポジトリの鍵 `scope` の決まり。登録の `github` の `owner/name` だけから作り、重なった登録・`owner/name` の無い登録は使わず、手元のパスを外に出さない。`approval list`・`list_approvals` と、のちの外の画面が同じ鍵でリポジトリを指すための約束。

## Requirements

### Requirement: 外に出すリポジトリの鍵は登録の owner/name
yugao は、CLI の JSON・MCP の結果・URL のパス (`web_path`) など、外の画面やエージェントに出す「リポジトリを指す鍵」(`scope`) を、全体の登録 (`repos.toml`、無い間は `folders.toml` から作ったもの) の項目の `github` (`owner/name`) だけから作る (MUST)。store の `repo_meta`・`.git/config`・remote の URL からは作らない。比べるときは大文字と小文字を区別しない。手元のパス (登録の鍵 `Entry.Key()`・`path`・共通ディレクトリ・ホーム) は、この鍵を使う出力の JSON・MCP・URL・理由の文に出さない。ほかの出力 (`list_repos`・`repos list --json`) の `scope` もこの決まりに従う。
根拠: 実装で書く (approval-list の design.md 2 章)

#### Scenario: パスを出さない
- **WHEN** ホームの下の `ghq/github.com/acme/api` を `acme/api` として登録し、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** 出力の `scope` と `web_path` は `acme/api` から作られ、出力のどこにもホームのパスと登録のパスが出ない

#### Scenario: store に書いた owner/name を使わない
- **WHEN** 登録していないリポジトリの store の `repo_meta` を `acme/api` に書き換え、その中で `yugao approval list --json` を動かす
- **THEN** `scope` は空で、`web_path` は出ない

### Requirement: 同じ owner/name の登録は使わない
yugao は、同じ `owner/name` (大文字と小文字を区別しない) の登録の項目が 2 つ以上あるとき、どの項目もその鍵で使わず、その鍵の行を 1 つだけ「登録が重なっています」として出す (MUST)。重なった項目のパスと store の中身は出さない。同じ共通ディレクトリを指す 2 つの項目も同じに扱う。`owner/name` のない項目は鍵を作らず、数だけを出す。
根拠: 実装で書く (approval-list の design.md 2.1)

#### Scenario: 重なった登録
- **WHEN** `acme/api` と `ACME/api` を別のパスで登録し、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** `repos` に `acme/api` の行が 1 つだけ `status: "duplicate"` で出て、どちらの store の変更も `approvals` に出ない

#### Scenario: owner/name のない登録
- **WHEN** パスだけの項目を 1 つ登録して `yugao approval list --json` を動かす
- **THEN** `unscoped` が 1 で、そのフォルダの名前は出力に出ない

### Requirement: 登録の owner/name と store の送り先が違えば出さない
yugao は、`scope` のあるリポジトリで、store の `repo_meta` の `owner/name` が `scope` と違う (大文字と小文字を区別せずに比べる) とき、そのリポジトリの変更を `scope` の下に出さず、リポジトリの行を「GitHub の名前が登録と違います」(`mismatch`) にする (MUST)。`repo_meta` がまだ無い store は比べない。
根拠: 実装で書く (approval-list の design.md 2.1、cross-repo-view の spec の同じ断り方)

#### Scenario: store の送り先の書き換え
- **WHEN** `acme/api` として登録したリポジトリの store の `repo_meta` を `evil/x` に書き換え、承認待ちの変更がある状態で、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** `acme/api` の行が `status: "mismatch"` で、その変更の件は `approvals` に出ない

### Requirement: web_path の形
yugao は、変更の承認の画面を指すパスを `/c/<scope を URL のパスの 1 段としてエスケープしたもの>/<change_id を同じくエスケープしたもの>` の形で作り、`scope` が決まらないときと bare の形の登録 (作業ツリーなしでは開けない) では作らない (MUST)。
根拠: 実装で書く (approval-list の design.md 2.2)

#### Scenario: スラッシュのエスケープ
- **WHEN** `scope` が `acme/api`、`change_id` が `c_8h2kq9` の件を出す
- **THEN** `web_path` は `/c/acme%2Fapi/c_8h2kq9` で、2 段目と 3 段目をパスの段として戻すと `acme/api` と `c_8h2kq9` になる
