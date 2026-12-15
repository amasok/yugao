## ADDED Requirements

### Requirement: 状態の出力にリポジトリごとの集計を出す
`yugao status --json` と MCP の `get_status` は、各リポジトリに、TUI の画面 1 と同じ集計 `summary` (自分の変更の印ごとの数・返事がまだ・依頼の数・返事あり・新しい push・自分の PR・PR 予定・組 (`attention`: `act`・`you`・`later`・`state`・`nothing` の文字列)) を、TUI と同じ関数で作って出す (MUST)。GitHub から読む数は `--reviews` (`reviews: true`) のときだけ、PR 予定の数は `--planned` (`planned: true`) のときだけ入れ、入れないときは「読んでいない」と分かる形にする。集計のために GitHub への問い合わせを足さない。文の出力は変えない。
根拠: 実装で書く (cross-repo-first の design.md 6 章)

#### Scenario: TUI と同じ数
- **WHEN** `api` にあなたの番の変更が 2 つ、あなたに依頼の PR が 1 つある状態で、`yugao status --json --reviews` と `get_status {reviews: true}` を動かす
- **THEN** どちらも `api` の `summary` にあなたの番 2・依頼 1 が入り、TUI の画面 1 の `api` の行と同じ数になる

#### Scenario: GitHub を読まないとき
- **WHEN** `yugao status --json` を `--reviews` なしで動かす
- **THEN** `summary` の依頼の数は「読んでいない」になり、偽の GitHub に問い合わせは届かない
