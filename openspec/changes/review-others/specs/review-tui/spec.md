## ADDED Requirements

### Requirement: ほかの人の PR を一覧から始める
TUI のリポジトリの画面は、一覧の `O` でこのリポジトリの viewer 以外が開いた PR を GitHub から読んで並べ、行の `enter` で「head を取ってきます (チェックアウトしません)」の確かめを出し、`y` で `theirs` の変更を作って概要を開く (MUST)。一覧の `theirs` の変更は自分の変更と別の段に、作者と PR の番号の印で出す。概要は PR の作者・題・本文を外部の印つきで出す。
根拠: 実装で書く (design-theirs.md 3.2)

#### Scenario: 一覧から始める
- **WHEN** 一覧で `O` を押し、octocat の PR #34 の行で `enter`、`y` を押す
- **THEN** `theirs` の変更ができて概要が開き、作者 `○ github:octocat` と本文に外部の印が付く

### Requirement: 差分の画面から行の下書きを書く
TUI は、`theirs` の変更の差分の画面の `W` で、選んでいる行・範囲に GitHub に送る下書きの入力欄を開く (MUST)。
根拠: 実装で書く (design-review.md 1 章)

#### Scenario: 範囲に下書き
- **WHEN** 差分の画面で 3 行を選んで `W` を押し、本文を書いて保存する
- **THEN** その範囲のローカルのスレッドと、書き手 `user:tui` の下書きができる

### Requirement: 自分のスレッドの修正の差分を並べる
TUI の対応の画面は、`theirs` の変更の viewer が立てた GitHub のスレッドで、相手の返信の下に、スレッドの最初のコメントの `originalCommit` から今の head までの、そのファイルの差分を出す (MUST)。ファイルの絞り込みは手元の差分の解析結果のパスとの一致で行い、GitHub から来たパスを git の引数に渡さない。64 KiB を超えたら `F` で全部を出す。元のコミットが手元になければ、そう出す。
根拠: 実装で書く (design-review.md 4.2)

#### Scenario: 修正を見る
- **WHEN** 作者が返信して push したスレッドで `enter` を押す
- **THEN** 返信の下に、スレッドのファイルの `originalCommit` からの差分だけが出る
