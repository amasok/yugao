## MODIFIED Requirements

### Requirement: 承認の画面を利用者のブラウザで開く道具
MCP の `open_approval_page` (`change`、`[mcp] repos` があれば `repo` も) は、サーバーのリポジトリ (か `repo` のリポジトリ) の承認待ちの変更の画面を、動いている横断の `yugao web` が利用者のブラウザで開くよう頼むだけにする (MUST)。トークンは MCP のプロセスに来ず、結果に URL・トークンを入れない。`yugao web` が動いていなければ起こさずに断る。`[web_approval] enabled` が無い・承認待ちでない変更・`scope` が決まらない (登録が無い・重なる) ときは断る。bare の形の登録も、git を動かさずに読むので枝を決めずに扱う。1 つのサーバーで 1 分に 1 回まで (リポジトリをまたいで数える)。書き込みの回数には数えない。
根拠: 実装で書く (web-anywhere の design-open.md 5 章、mcp-repos の design.md 9 章、mcp-repos-bare の design.md 4.1)

#### Scenario: URL をエージェントに渡さない
- **WHEN** 横断の `yugao web` が動いている状態で、承認待ちの変更について `open_approval_page` を呼ぶ
- **THEN** web のプロセスの差し替えたブラウザを開く処理に `/c/<scope>/<change>?t=` の URL が 1 回渡り、MCP のプロセスはソケットでトークンを受け取らず、道具の結果には `http` も `t=` も入らない

#### Scenario: 動いていなければ起こさない
- **WHEN** `yugao web` が動いていない状態で `open_approval_page` を呼ぶ
- **THEN** 断られ、`yugao web` のプロセスは起こされず、ソケットも作られない

#### Scenario: 許したリポジトリの画面
- **WHEN** `acme/api` の中で起動し `acme/web` を `[mcp] repos` で許した MCP サーバーで、`acme/web` の承認待ちの変更について `open_approval_page` を `repo: "acme/web"` で呼ぶ
- **THEN** 開くよう頼む画面は `/c/acme%2Fweb/<change>` で、`repo` なしで同じ変更を渡すと断られる

### Requirement: 設定で許したリポジトリを repo で扱う
`[mcp] repos` (`config.toml`、`owner/name` の一覧) が起動のときに空でなければ、すべての道具と prompt `ask_review` は引数 `repo` (spec `repo-scope` の `scope`) を持つ (MUST)。省けばサーバーのリポジトリ。渡すと、`repos` にあり登録で 1 項目に決まるもの (かサーバーのリポジトリ自身) だけを扱い、その store に書く。`repos` と登録は呼び出しのたびに読み直す。使えない名前は、store も git も読まずにどれも同じ文で断り、形の違う値は引数のエラーにして値を文に入れない。書き手は `agent:mcp:<名前>` のまま。bare の形の登録は、枝の worktree で開く (要件「bare の形の登録は枝の worktree で開く」)。
根拠: 実装で書く (mcp-repos の design.md 2・3 章、ADR 0115、mcp-repos-bare の design.md 4 章)

#### Scenario: 許したリポジトリに書く
- **WHEN** `acme/api` と `acme/web` を登録して `[mcp] repos = ["acme/api", "acme/web"]` とし、`acme/api` の中で起動した MCP サーバーで `repo: "ACME/Web"` を付けて `start_review` と `reply` を呼ぶ
- **THEN** 変更とコメントは `web` の store に書かれ、`api` の store は変わらず、コメントの書き手は `agent:mcp:<名前>`

#### Scenario: 許していないリポジトリ
- **WHEN** `acme/secret` を登録しているが `repos` に書いていない状態で、`repo: "acme/secret"` を付けて `get_review` を呼ぶ
- **THEN** `repos` に無い名前・登録の無い名前と同じ文で断られ、`secret` の `.git/yugao` は作られず、そのリポジトリで git は動かない

#### Scenario: 呼び出しのあいだに外した
- **WHEN** 起動したあとで `repos` から `acme/web` を消し、`repo: "acme/web"` で `get_review` を呼ぶ
- **THEN** 同じ文で断られる

#### Scenario: bare と手元に無いもの
- **WHEN** `repos` に bare の形で登録した `acme/infra` と、`path` の無い `acme/new` を書き、それぞれを `repo` に渡して、`get_review` を `change` なしで呼ぶ
- **THEN** `acme/infra` は「head・change・thread を渡してください」の引数のエラー、`acme/new` は「手元にない」で断られる

### Requirement: 許したリポジトリの一覧の道具
`[mcp] repos` があるとき、MCP サーバーは読むだけの道具 `list_repos` (引数なし) を持ち、`repos` のうち使えるリポジトリの `scope` と、`missing` (手元に無い)・`bare` (bare の形の登録。`repo` では、git を動かす道具に `head`・`change`・`thread` のどれかが要る) だけを `schema_version` 1 で返す (MUST)。パス・登録の数・許していない登録があるか・`repos` に書いたのに使えない名前・枝や worktree は返さない。store も git も GitHub も読まず、書き込みの回数に数えない。
根拠: 実装で書く (mcp-repos の design-mcp.md 2.1、Issue #170 の質問 8、mcp-repos-bare の design.md 5 章)

#### Scenario: 使えるものだけ
- **WHEN** `repos = ["acme/api", "acme/old", "acme/dup"]` で、`acme/old` は登録が無く、`acme/dup` は 2 つの項目で登録している状態で `list_repos` を呼ぶ
- **THEN** `repos` は `[{"scope":"acme/api"}]` だけで、出力のどこにも `acme/old`・`acme/dup`・パスが出ず、標準エラーに `acme/old` と `acme/dup` を使わない旨が 1 回ずつ出る

#### Scenario: bare の登録
- **WHEN** `repos = ["acme/infra"]` で、`acme/infra` を形 1 (`infra/.git` が bare) で登録し worktree が 2 つある状態で `list_repos` を呼ぶ
- **THEN** `repos` は `[{"scope":"acme/infra","bare":true}]` で、worktree の名前・枝・パスは出ない

## ADDED Requirements

### Requirement: bare の形の登録は枝の worktree で開く
`repo` が bare の形 (形 1・2・3) で登録したリポジトリを指すとき、git を動かす道具は、`start_review` は `head`、ほかは `change` (スレッドを受ける道具は `thread`) で枝を決め、登録の置き場所 (形 1・2 は `P` の直下も) で見つけた worktree のうちその枝を checkout しているものを、共通ディレクトリを登録で見つけた bare に固定して開く (MUST)。枝を決める引数が無ければ引数のエラー、その枝の worktree が無い・2 つある・形 3 で置き場所が決まっていないときは断り、どの結果にもパスと worktree の名前を入れない。detached HEAD の worktree は相手にせず、bare の `worktrees/*/gitdir` や `git worktree list` からは探さない。
根拠: 実装で書く (mcp-repos-bare の design.md 4 章、design-mcp.md 1・2 章、Issue #188)

#### Scenario: 枝の worktree で始める
- **WHEN** `[mcp] repos = ["acme/infra"]` で、形 1 の `infra` (`infra/.git` が bare) に worktree `infra/main` と、置き場所に書いた `infra` の親の下の `infra-wt-feat` (枝 `feat`) がある状態で、`start_review` を `repo: "acme/infra", head: "feat"` で呼ぶ
- **THEN** `infra-wt-feat` で開いて `infra/.git/yugao/yugao.db` に変更が書かれ、続けて `get_review` を `change` にその id を渡して呼ぶと同じ変更が返る

#### Scenario: 枝を渡さない
- **WHEN** 同じ状態で `get_review` を `repo: "acme/infra"` だけで呼ぶ
- **THEN** 引数のエラーで断られ、git は動かない

#### Scenario: 枝の worktree が無い
- **WHEN** 同じ状態で `start_review` を `repo: "acme/infra", head: "no-such"` で呼ぶ
- **THEN** 「この枝を checkout している worktree が、登録した置き場所にありません」で断られ、結果に `infra` の親のパスも worktree の名前も入らない

#### Scenario: 同じ枝の worktree が 2 つ
- **WHEN** `git worktree add --force` で枝 `feat` の worktree を 2 つ作った状態で `start_review` を `repo: "acme/infra", head: "feat"` で呼ぶ
- **THEN** どちらでも開かずに断られる

#### Scenario: 記録が登録の外を指す
- **WHEN** sandbox が `infra/.git/worktrees/x/gitdir` を、置き場所に書いていないフォルダの worktree を指すように書き、その worktree の枝を `head` に渡して `start_review` を呼ぶ
- **THEN** その worktree は見つからず「worktree がありません」で断られる

#### Scenario: 探したあとにすり替えた
- **WHEN** 枝 `feat` の worktree を見つけてから開くまでのあいだに、その `.git` をほかのリポジトリの `worktrees/<id>` を指すように書き換える
- **THEN** 開かずに「このリポジトリは今使えません」で断られ、ほかのリポジトリの store は開かれない

#### Scenario: store を書き換えて別の枝を引かせる
- **WHEN** sandbox が `infra` の store の変更の `head` を別の枝 `other` に書き換え、その変更の id を `change` に渡して `get_review` を呼ぶ
- **THEN** 開くのは `infra` の `other` の worktree (無ければ断る) だけで、ほかのリポジトリの store も git も使わない

### Requirement: bare の形の登録のほかの人の PR と読む道具
`repo` が bare の形の登録を指すとき、ほかの人の PR (`start_review` の `pr` だけ、`role: theirs` の変更) は、bare の `HEAD` の枝の worktree、無ければ探した順で最初の worktree で開き、どれも無ければ断る (MUST)。`get_status`・`list_approvals`・`open_approval_page` は枝を決めずに、git を動かさず store を読むだけで扱う。
根拠: 実装で書く (mcp-repos-bare の design.md 4.1・4.2、Issue #188 のコメントの 2)

#### Scenario: ほかの人の PR
- **WHEN** bare の `HEAD` が `main` で worktree `infra/main` がある状態で `start_review` を `repo: "acme/infra", pr: 42` で呼ぶ
- **THEN** `infra/main` で開いて PR #42 を取り込み、`infra/main` が無ければ探した順で最初の worktree で開き、worktree が 1 つも無ければ断る

#### Scenario: 読む道具は枝なしで読む
- **WHEN** 形 1 で登録した `acme/infra` を許した状態で、`get_status` と `list_approvals` を `repo: "acme/infra"` だけで呼ぶ
- **THEN** `infra/.git/yugao/yugao.db` を読んで返し、git は動かない
