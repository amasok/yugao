## ADDED Requirements

### Requirement: PR 予定の worktree の場所は利用者の設定に持つ
worktree の場所は `folders.toml` のフォルダごとの `worktrees` (登録したリポジトリの中の相対パス) だけから決め、リポジトリの中の設定 (`.git/config`・`.git/worktrees` の一覧) からは決めない (MUST)。書くのは TUI の `p` だけで、`a`・`x` と同じロックと置き換えで書き、CLI と MCP には書く口を作らない。`worktrees` が無いフォルダでは「PR 予定」の段を出さず、リポジトリの中を探さない。
根拠: 実装で書く (cross-planned の design.md 1 章・4.3)

#### Scenario: PR 予定の場所を設定する
- **WHEN** 横断の画面で `p` を押し、入力欄の `.worktrees` のまま `enter` を押す
- **THEN** `folders.toml` のそのフォルダに `worktrees = ".worktrees"` が入り、登録したリポジトリの名前と `owner/name` は変わらず、リポジトリの中のファイルは変わらない

#### Scenario: 設定が無ければ探さない
- **WHEN** `worktrees` の無いフォルダで横断の画面を開く
- **THEN** 「PR 予定」の段は出ず、`api/.worktrees` の中のファイルは開かれない

### Requirement: PR 予定は変更の無い worktree のブランチ
横断の画面は、登録したリポジトリ `R` の `R/<worktrees>` の直下の worktree のうち、そのブランチに `R` の store で自分の変更 (`role = 'mine'`) が 1 つも無いものを「PR 予定」の段に出す (MUST)。store を開くのは `R/.git` からだけで、worktree のパスや gitfile の指す先からは開かない。store の無いリポジトリでは worktree のすべてを出し、版が違う・読めない store のリポジトリでは行を出さない。
根拠: 実装で書く (cross-planned の design.md 3・4.1 章)

#### Scenario: 変更の無いブランチだけを出す
- **WHEN** `worktrees = ".worktrees"` のフォルダで、`api` に worktree `a`・`b`・`c` があり、`b` のブランチにだけ yugao の変更がある状態で横断の画面を開く
- **THEN** 「PR 予定」の段に `a` と `c` のブランチが出て、`b` は出ない

### Requirement: worktree は読むだけで、確かめたものだけを使う
yugao は worktree を `Lstat` と大きさを限った小さなファイルの読みだけで見つけ、git を動かさず何も作らない (MUST)。使うのは、gitfile が `R/.git/worktrees/<id>` を指し、その `commondir` が `R/.git` に、`gitdir` がその worktree に戻り、`HEAD` が名前の決まりに合う `refs/heads/<branch>` で、どれもシンボリックリンクでなく持ち主が今の利用者のものだけ。外れたものは数だけを出す。
根拠: 実装で書く (cross-planned の design.md 2・6 章)

#### Scenario: 別のリポジトリを指す gitfile
- **WHEN** `api/.worktrees/x/.git` の gitdir が `web/.git/worktrees/x` を指す (または `commondir` が `web/.git` を指す) 状態で横断の画面を開く
- **THEN** `x` は出ずに対象外に数えられ、`web` の store は PR 予定のために開かれない

#### Scenario: 書き換えられた HEAD
- **WHEN** worktree の `HEAD` を、制御文字を含むブランチ名・`refs/tags/v1`・1 MiB のファイル・シンボリックリンクにする
- **THEN** どれもその worktree は出ずに対象外かブランチなしに数えられ、ほかの worktree は出る

### Requirement: PR 予定の行から確かめてレビューを始める
PR 予定の行の `enter` は head・base・題を出す確かめの画面を開き、`y` のときだけ、worktree を確かめ直してブランチが画面と同じことを確かめ、変更の行と同じ組み立てで登録したリポジトリの画面に入ってから、書き手 `user:tui` でそのブランチの変更を始めてその概要を開く (MUST)。GitHub には問い合わせない。ブランチが変わった・コミットが無い・版が古いときは始めずにわけを出し、既に変更があるときはその概要を開く。store の無いリポジトリでは、確かめの画面に `.git/yugao` を作ることを出し、`y` のときだけ作る (変更の行から入るときの「作らずに断る」は変えない)。
根拠: 実装で書く (cross-planned の design.md 4.2)

#### Scenario: 始める
- **WHEN** PR 予定の `api` の `add-cache` の行で `enter`、`y` を押す
- **THEN** `api` の store に `head_branch` が `add-cache`・書き手が `user:tui` の変更ができ、その概要が開き、worktree の中のファイルは変わらない

#### Scenario: 確かめのあとにブランチが変わった
- **WHEN** 確かめの画面を出したあとに worktree の `HEAD` を別のブランチに書き換えてから `y` を押す
- **THEN** 変更はできず「ブランチが変わりました」と出て、段が読み直される
