## ADDED Requirements

### Requirement: 表示の言語を環境と設定で決める
yugao は表示の言語を、環境変数 `YUGAO_LANG`、設定の `[ui] language`、`LC_ALL`・`LC_MESSAGES`・`LANG` (空でない最初の 1 つ) の順に見て決める (MUST)。値の言語の部分 (`_`・`-`・`.`・`@` の前) が `ja` なら日本語、それ以外と、どれもないときは英語にする。設定の `language` は `auto`・`ja`・`en`・空だけを受け付け、ほかの値は設定のエラーにする。設定の誤りで止まる入り口 (TUI・Web の承認) のほかは、設定ファイルが読めないときも、環境変数とロケールで言語を決める。決めた言語は TUI・CLI・MCP・Web の承認で同じにする。
根拠: Issue #46 (design-mechanism.md 2 章)

#### Scenario: 日本語のロケール
- **WHEN** `LANG=ja_JP.UTF-8` で、`YUGAO_LANG` と `[ui] language` がない
- **THEN** TUI・CLI・MCP・Web の承認の表示は日本語

#### Scenario: ロケールがない
- **WHEN** `LC_ALL`・`LC_MESSAGES`・`LANG` がどれもなく、設定もない
- **THEN** 表示は英語

#### Scenario: 設定で日本語にする
- **WHEN** `LANG=en_US.UTF-8` で、設定に `[ui] language = "ja"` がある
- **THEN** 表示は日本語

#### Scenario: 環境変数が設定に勝つ
- **WHEN** 設定に `[ui] language = "ja"` があり、`YUGAO_LANG=en` で動かす
- **THEN** 表示は英語

#### Scenario: 知らない値
- **WHEN** 設定に `[ui] language = "fr"` があり、`yugao tui` を開く
- **THEN** yugao は `ui.language` の値が誤りであることを示して止まる

#### Scenario: エージェントの入り口は設定の誤りで止まらない
- **WHEN** 設定に `[ui] language = "fr"` があり、`LANG=ja_JP.UTF-8` で `yugao status` を動かす
- **THEN** 止まらず、設定なしとしてロケールで決めた日本語で出す

### Requirement: 人に見せる文を選んだ言語で出す
TUI の画面の文言 (キーの案内・ヘルプ・状態の行・確認の画面)、CLI の人向けの出力とエラー、MCP の結果の文とエラー、`--json` と MCP の結果の人向けの文の項目、Web の承認の画面は、選んだ言語で出す (MUST)。domain・app・adapter のエラーは、表示するところで選んだ言語の文にする。GitHub のデータ (PR の題・本文・コメント・差分・ファイル名) と、利用者とエージェントが書いた下書きは訳さない。`--json` と MCP の結果のキーと種類の値は、言語で変えない。CLI のヘルプと、MCP の道具の説明・instructions・プロンプトの説明は、言語によらず英語にする。保存した文は書いた時点の言語のまま出す。
根拠: Issue #46 (design.md 4・5 章)

#### Scenario: 英語の TUI
- **WHEN** 英語で TUI を開き、ASCII の名前のブランチと PR だけがある
- **THEN** 一覧・概要・差分・確認の画面・ヘルプ・フッターに日本語の文字がない

#### Scenario: データは訳さない
- **WHEN** 英語で、日本語の題とコメントを持つ PR を TUI で開く
- **THEN** 題とコメントは日本語のまま出て、見出しとキーの案内は英語

#### Scenario: エラーも同じ言語
- **WHEN** 英語で、承認できない変更を承認しようとする
- **THEN** エラーの文は英語で、日本語の文字がない

#### Scenario: JSON のキーと種類の値は変わらない
- **WHEN** 日本語と英語で、同じリポジトリに `yugao status --json` と `yugao approval show --json` を動かす
- **THEN** 2 つの出力は、人向けの文の項目と読んだ時刻を除いて、同じキーと同じ値を持つ

#### Scenario: MCP の道具の説明
- **WHEN** 日本語と英語で `yugao mcp` を起こし、道具の一覧を読む
- **THEN** 2 つの道具の説明と instructions は同じで、日本語の文字がない

### Requirement: GitHub に送るものは言語で変わらない
yugao が GitHub に送る本文 (返信の `Fixed in` の行、PR の本文の `Asana:` の行と印を含む) と、承認の指紋は、表示の言語によらず同じにする (MUST)。yugao が足す文は英語のままにする。
根拠: Issue #46 (design.md 4.1)

#### Scenario: 言語を変えて送る
- **WHEN** 日本語の TUI で承認して保留になった返信を、英語の TUI で送り直す
- **THEN** 承認し直しにならず、承認の署名の検査も通り、GitHub に届く本文は日本語のプロセスから送ったときと同じで、`Fixed in` の行は英語

### Requirement: 文言は両方の言語を持つ
画面やエラーの文言は、日本語と英語の組として書く (MUST)。テストは、すべての組に両方の言語があり、英語に日本語の文字がなく (データの例の引用を除く)、2 つの言語で引数の数と種類が同じことを確かめる。移し終えたパッケージでは、組の外に日本語の文字列を書けないことをテストで確かめる。Web の承認のページの組も同じく確かめる。
根拠: Issue #46 (design-mechanism.md 1 章)

#### Scenario: 英語を書き忘れる
- **WHEN** 英語の文を空にした組を足す
- **THEN** テストが、その組の日本語の文を示して失敗する

#### Scenario: 引数がずれる
- **WHEN** 日本語に `%d`、英語に `%s` を書いた組を足す
- **THEN** テストが失敗する

### Requirement: 英語でも画面の幅に収まる
英語の TUI の主な画面 (一覧・概要・差分・確認の画面) は、幅 80・高さ 24 で、どの行も端末の幅を超えず、フッターのキーの案内が切れずに出る (MUST)。
根拠: Issue #46 (design.md 7 章)

#### Scenario: 幅 80 の端末
- **WHEN** 英語で、幅 80・高さ 24 の端末で一覧・概要・差分・PR を出す確認の画面を開く
- **THEN** どの行も幅 80 以下で、フッターの案内の末尾が `…` で切れていない
