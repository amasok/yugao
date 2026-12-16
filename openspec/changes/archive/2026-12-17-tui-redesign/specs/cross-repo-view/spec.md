## REMOVED Requirements

### Requirement: リポジトリを選ぶ画面 (画面 1)
**Reason**: ダッシュボード (`review-dashboard`) に置き換える。リポジトリを選ぶのは絞り込みの 1 つの欄にする (tui-redesign の design-dashboard.md 7 章)。
**Migration**: 行と数は絞り込みのリポジトリの欄へ、登録の操作は「リポジトリの管理」(`R`) へ移す。

### Requirement: PR と変更の画面 (画面 2)
**Reason**: ダッシュボードのセクション (レビュー待ち・自分の PR・ローカルの変更) に置き換える。
**Migration**: 段の行はセクションの行に、状態の行は行の印と `enter` の確かめに移す。

### Requirement: 概要から画面 2 に戻る
**Reason**: 概要はレビューの画面のタブになり、`esc` でダッシュボードに戻る。
**Migration**: 「レビューの画面のタブ」の `esc` と、移動の履歴 (`H`) で同じ所に戻る。

### Requirement: 一覧に出すもの (第 1・第 2 段階)
**Reason**: ダッシュボードのセクションと表に置き換える。失敗・保留・送り出し中・番・閉じた PR の印は、表の行の印として残す (tui-redesign の design-dashboard.md 2 章)。
**Migration**: `review-dashboard` の「ダッシュボードのセクションと PR の表」。

### Requirement: 段に見出しを付け、畳める
**Reason**: 段はダッシュボードのセクションのタブになり、畳む必要がなくなる。
**Migration**: `1`〜`4`・`h`/`l` でセクションを替える。

### Requirement: リポジトリと作者で絞る
**Reason**: ダッシュボードの絞り込み (`f`・`/`・`F`) に置き換える。
**Migration**: `repo:`・`author:` の語と `f` の画面のリポジトリ・作成者の欄。

### Requirement: チームに依頼をチームごとに分ける
**Reason**: ダッシュボードの絞り込みの宛先の欄 (チームを選ぶ) に置き換える。チームの読み方 (問い合わせの回数を増やさない・名前の形を確かめる) は変えない。
**Migration**: `to:@<org>/<team>` と `f` の画面の宛先の欄。

### Requirement: まとめの画面
**Reason**: ダッシュボードのセクションと絞り込み (`is:closed` を含む) で同じものを出せる (tui-redesign の決めること 3)。
**Migration**: 閉じた変更は `is:closed`、`O`・`N` はダッシュボードの行で扱う。

## MODIFIED Requirements

### Requirement: リポジトリでないフォルダで開くと横断の画面になる
TUI (`yugao` / `yugao tui`) は、store に触る前に起動した場所を決め、git が「リポジトリではない」と答えたときと、上のフォルダがリポジトリでも起動したフォルダの直下にリポジトリがあるときに限り、止まらずに、登録したすべてのリポジトリの PR と変更を並べたダッシュボード (`review-dashboard`) を開く (MUST)。bare の中 (作業ツリーなし) と作業ツリーの中 (bare につないだ worktree を含む) では、絞り込み `repo:<そのリポジトリ>` を付けたダッシュボードを開く。そのほかの git の失敗では、わけを出して止まる。CLI と MCP の振る舞いは今のまま (シナリオ)。
根拠: 実装で書く (ghq-anywhere の design.md 2.1、design-bare.md 4 章、mcp-repos の design.md 4 章、cross-repo-first の design.md 2・5 章)

#### Scenario: 初めて org のフォルダで開く
- **WHEN** 何も登録していない状態で、リポジトリを 3 つ直下に持つ、リポジトリでないフォルダで `yugao` を開く
- **THEN** ダッシュボードが開き、「まだ登録したリポジトリがありません」と `R` (リポジトリの管理) の案内が出る

#### Scenario: どこで開いても同じ
- **WHEN** 2 つの ghq の root の下のリポジトリと ghq の外のリポジトリを登録し、ホーム・`/tmp`・ghq の root・org のフォルダのそれぞれで `yugao` を開く
- **THEN** どれも同じダッシュボードが開き、絞り込みのリポジトリの欄に登録した 3 つが出る

#### Scenario: リポジトリの中では今までどおり
- **WHEN** 登録したリポジトリの作業ツリーの中で `yugao` を開く
- **THEN** `repo:<そのリポジトリ>` で絞ったダッシュボードが開き、ほかのリポジトリの行は出ず、`F` で絞り込みを外すとほかのリポジトリの行も出る

#### Scenario: 登録していないリポジトリの中
- **WHEN** 登録していないリポジトリの作業ツリーの中で `yugao` を開き、`esc` を押す
- **THEN** そのリポジトリで絞ったダッシュボードのままで、「登録していません (R で登録すると…)」が出て、`repos.toml` は変わらない

#### Scenario: ホームのフォルダが dotfiles のリポジトリ
- **WHEN** 上のフォルダがリポジトリで、直下にリポジトリを 2 つ持つフォルダで `yugao` を開く
- **THEN** ダッシュボード が開き、上のリポジトリの `.git/yugao` はできない

#### Scenario: bare の中で開く
- **WHEN** `repo/.git` が bare で worktree `repo/main`・`repo/feat` がある `repo` で `yugao` を開く
- **THEN** `repo` のダッシュボード が worktree を選ばずに開き、`repo/.git/yugao` はできない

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
