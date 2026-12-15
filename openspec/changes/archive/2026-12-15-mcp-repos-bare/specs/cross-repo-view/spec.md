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
- **WHEN** ふつうの `api` に `yugao repos set-worktrees --repo acme/api .worktrees /Users/u/wt` を打つ
- **THEN** 断られ、`repos.toml` は変わらない

## ADDED Requirements

### Requirement: bare の worktree は直下と書いた置き場所から探す
bare の形 1・2 の worktree は `P` (登録の `path`) と書いた置き場所の直下から、形 3 は書いた置き場所の直下から探す (MUST)。絶対パスの置き場所は `/`・ホーム・設定のフォルダ (とその中・それを含むもの) とリンクを通る道を使わない。使うのは要件「worktree は読むだけで、確かめたものだけを使う」を通ったものだけ。絶対パスの置き場所では、シンボリックリンクの子をたどらず、`.git` の gitfile がその bare の `worktrees/<id>` を指すと書いている名前だけを候補にし、ほかのリポジトリ・ほかの bare の worktree は対象外にも数えない。置き場所ごとの誤りは、その置き場所だけを外す。確かめる数は全部の置き場所で 50、時間は 1 秒まで。同じフォルダは 1 回だけ出す。TUI の選ぶ画面・PR 予定・MCP はこの探し方を使う。
根拠: 実装で書く (mcp-repos-bare の design.md 3 章、Issue #188)

#### Scenario: P の隣の worktree
- **WHEN** 形 1 の `infra` (`acme/infra` の下) に worktree `infra/main` があり、`acme` の下に `infra-wt-feat` (infra の worktree) とふつうのリポジトリ 150 個があり、`infra` の置き場所に `acme` のフォルダを書いて、横断の画面で `infra` の行の `enter` を押す
- **THEN** 選ぶ画面に `main` と `infra-wt-feat` が出て、ふつうのリポジトリは出ず対象外にも数えられない

#### Scenario: 置き場所をリンクにする
- **WHEN** `infra` の置き場所に書いたフォルダを、ほかの場所へのシンボリックリンクに置き換えて横断の画面を開く
- **THEN** その置き場所は探さず、`infra` の直下の worktree だけが出る

#### Scenario: 直下と書いた場所が同じ
- **WHEN** 形 1 の `infra` の置き場所に `.` と `infra` の絶対パスを書く
- **THEN** `infra` の直下の worktree はそれぞれ 1 回だけ出る

### Requirement: 絶対パスの置き場所では bare を指す名前だけを確かめる
絶対パスの置き場所では、シンボリックリンクの子をたどらず、`.git` の gitfile がその bare の `worktrees/<id>` を指すと書いている名前だけを候補にして確かめ、ほかのリポジトリ・ほかの bare の worktree は対象外にも数えない (MUST)。確かめる数は全部の置き場所で 50、時間は 1 秒まで。
根拠: 実装で書く (mcp-repos-bare の design.md 3 章の 5)

#### Scenario: ほかの bare の worktree
- **WHEN** `infra` の置き場所に書いた `acme` の下に、別の bare の `web` の worktree `web-wt-x` がある
- **THEN** `web-wt-x` は `infra` の選ぶ画面に出ず、対象外にも数えられず、`web` の store は開かれない

