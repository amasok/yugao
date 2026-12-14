## MODIFIED Requirements

### Requirement: リポジトリでないフォルダで開くと横断の画面になる
TUI (`yugao` / `yugao tui`) は、store に触る前に起動した場所を決め、git が「リポジトリではない」と答えたとき (どのフォルダでも) と、上のフォルダがリポジトリでも起動したフォルダの直下にリポジトリがあるときに限り、止まらずに、登録したすべてのリポジトリの横断の画面 (全体の横断の画面) を開く (MUST)。bare のリポジトリの中 (作業ツリーなし) では、そのリポジトリの worktree を選ぶ画面を開く。そのほかの git の失敗では、わけを出して止まる。作業ツリーの中 (bare につないだ worktree を含む) ではそのリポジトリの一覧を開く。CLI (`status`・`repos` を除く) と MCP は、リポジトリの外と bare の中では止まる。MCP は `[mcp] repos` があれば外でも起動する。
根拠: 実装で書く (ghq-anywhere の design.md 2.1、design-bare.md 4 章、mcp-repos の design.md 4 章)

#### Scenario: 初めて org のフォルダで開く
- **WHEN** 何も登録していない状態で、リポジトリを 3 つ直下に持つ、リポジトリでないフォルダで `yugao` を開く
- **THEN** 全体の横断の画面が開き、「まだ登録したリポジトリがありません」と `a` の案内が出る

#### Scenario: どこで開いても同じ
- **WHEN** 2 つの ghq の root の下のリポジトリと ghq の外のリポジトリを登録し、ホーム・`/tmp`・ghq の root・org のフォルダのそれぞれで `yugao` を開く
- **THEN** どれも同じ全体の横断の画面が開き、登録した 3 つの行が出る

#### Scenario: リポジトリの中では今までどおり
- **WHEN** 登録したリポジトリの作業ツリーの中で `yugao` を開く
- **THEN** 横断の画面ではなく、そのリポジトリの変更の一覧が開く

#### Scenario: ホームのフォルダが dotfiles のリポジトリ
- **WHEN** 上のフォルダがリポジトリで、直下にリポジトリを 2 つ持つフォルダで `yugao` を開く
- **THEN** 全体の横断の画面が開き、上のリポジトリの `.git/yugao` はできない

#### Scenario: bare の中で開く
- **WHEN** `repo/.git` が bare で worktree `repo/main`・`repo/feat` がある `repo` で `yugao` を開く
- **THEN** `main` と `feat` を並べた worktree を選ぶ画面が開き、`repo/.git/yugao` はできない

#### Scenario: git の失敗では開かない
- **WHEN** `safe.directory` で git に断られるリポジトリの中で `yugao` を開く
- **THEN** 横断の画面は開かず、今までどおりわけを出して止まる

#### Scenario: CLI は変えない
- **WHEN** リポジトリでないフォルダで `yugao review list` を動かす
- **THEN** 今までどおり「git のリポジトリの中で実行してください」で止まる

#### Scenario: status は登録したリポジトリを読む
- **WHEN** リポジトリでないフォルダで `yugao status --json` を動かす
- **THEN** 止まらずに、全体の登録のリポジトリを `mode: "folder"` で出す

#### Scenario: MCP はリポジトリの外で起動するのは許したときだけ
- **WHEN** `[mcp] repos` が無い状態と、ある状態で、リポジトリでないフォルダで `yugao mcp` を起動する
- **THEN** 無いときは今までどおり止まり、あるときは起動する
