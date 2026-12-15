## MODIFIED Requirements

### Requirement: PR 予定の worktree の場所は利用者の設定に持つ
worktree の場所は `repos.toml` の項目ごとの `worktrees` と、その既定の `[planned] worktrees` だけから決め、リポジトリの中の設定 (`.git/config`・`.git/worktrees` の記録) からは決めない (MUST)。項目の `worktrees` は 8 か所まで (1 か所なら文字列で書く)。ふつうの形は相対の 1 か所、bare の形 1・2 は相対か絶対パス、`name.git` は絶対パスだけ (探し方は要件「bare の worktree は直下と書いた置き場所から探す」)。書くのは TUI の `p`・`P` と、端末で確かめた `yugao repos set-worktrees` だけで、MCP には書く口を作らない。場所の無いリポジトリでは「PR 予定」を出さず、リポジトリの中を探さない。
根拠: 実装で書く (ghq-anywhere の design-tui.md 4 章、design-bare.md 2・3 章、mcp-repos-bare の design.md 1〜3 章)

#### Scenario: PR 予定の場所を設定する
- **WHEN** 横断の画面の `api` の行で `p` を押し、入力欄に `.worktrees` を入れて `enter` を押す
- **THEN** `repos.toml` の `acme/api` の項目に `worktrees = ".worktrees"` が入り、ほかの項目は変わらず、リポジトリの中のファイルは変わらない

#### Scenario: 設定が無ければ探さない
- **WHEN** `worktrees` も既定も無い、ふつうのリポジトリを登録して横断の画面を開く
- **THEN** そのリポジトリの「PR 予定」は出ず、`api/.worktrees` の中のファイルは開かれない

#### Scenario: 形 3 の記録だけではたどらない
- **WHEN** 場所を決めていない `api.git` (bare) の `worktrees/x/gitdir` が別の場所の worktree を指している状態で横断の画面を開く
- **THEN** その worktree は PR 予定にも worktree を選ぶ画面にも出ず、「worktree の場所が決まっていません」と出る

#### Scenario: 置き場所を 2 つ書く
- **WHEN** 形 1 の `infra` の行で `p` を押し、`/Users/u/ghq/github.com/acme, .worktrees` を入れて `enter` を押す
- **THEN** `repos.toml` の `acme/infra` の項目に `worktrees = ["/Users/u/ghq/github.com/acme", ".worktrees"]` が入る

#### Scenario: ふつうの形に 2 つ書く
- **WHEN** ふつうの `api` に `yugao repos set-worktrees --repo acme/api .worktrees ../wt` を打つ
- **THEN** 断られ、`repos.toml` は変わらない

## ADDED Requirements

### Requirement: bare の worktree は直下と書いた置き場所から探す
bare の形 1・2 の worktree は、`P` (登録の `path`) の直下と項目に書いた置き場所の直下から、形 3 は書いた置き場所の直下から、`Lstat` と小さなファイルの読みだけで探す (MUST)。絶対パスの置き場所は `/`・ホームそのもの・設定のフォルダとその中を断り、途中にシンボリックリンクがあれば使わない。使うのは、要件「worktree は読むだけで、確かめたものだけを使う」の確かめを通ったものだけ (`gitdir` はその置き場所のその worktree に戻る)。絶対パスの置き場所では、`.git` が通常のファイルの名前だけを候補にし、ほかのリポジトリやフォルダは対象外にも数えない。確かめる数は全部の置き場所で 50、時間は 1 秒まで。同じフォルダは 1 回だけ出す。TUI の選ぶ画面・PR 予定・MCP はこの探し方を使う。
根拠: 実装で書く (mcp-repos-bare の design.md 3 章、Issue #188)

#### Scenario: P の隣の worktree
- **WHEN** 形 1 の `infra` (`acme/infra` の下) に worktree `infra/main` があり、`acme` の下に `infra-wt-feat` (infra の worktree) とふつうのリポジトリ 150 個があり、`infra` の置き場所に `acme` のフォルダを書いて、横断の画面で `infra` の行の `enter` を押す
- **THEN** 選ぶ画面に `main` と `infra-wt-feat` が出て、ふつうのリポジトリは出ず対象外にも数えられない

#### Scenario: ほかの bare の worktree
- **WHEN** 同じ `acme` の下に、別の bare の `web` の worktree `web-wt-x` がある
- **THEN** `web-wt-x` は `infra` の選ぶ画面に出ず、対象外に数えられ、`web` の store は開かれない

#### Scenario: 置き場所をリンクにする
- **WHEN** `infra` の置き場所に書いたフォルダを、ほかの場所へのシンボリックリンクに置き換えて横断の画面を開く
- **THEN** その置き場所は探さず、`infra` の直下の worktree だけが出る

#### Scenario: 直下と書いた場所が同じ
- **WHEN** 形 1 の `infra` の置き場所に `.` と `infra` の絶対パスを書く
- **THEN** `infra` の直下の worktree はそれぞれ 1 回だけ出る
