## ADDED Requirements

### Requirement: 状態の道具で PR 予定を読む
MCP の `get_status` は引数 `planned` (真偽、省くと偽) が真のとき、その MCP サーバーのリポジトリの PR 予定の worktree を、CLI の `yugao status --json --planned` と同じ形の `planned` のキーで返す (MUST)。何も書かず、書き込みの回数にも GitHub の読みの回数にも数えず、GitHub に問い合わせない。ほかのリポジトリの worktree は返さない。PR 予定からレビューを始める道具は足さず、今の `start_review` に `head` を渡して始める。
根拠: 実装で書く (cross-planned の design.md 5 章)

#### Scenario: CLI と同じ行
- **WHEN** 同じリポジトリで `get_status` を `planned: true` で呼び、`yugao status --json --planned` を動かす
- **THEN** 2 つの `planned` は同じキーと同じ値を持ち、偽の GitHub には何も届かない

#### Scenario: PR 予定から始める
- **WHEN** `get_status` の `planned.rows` に出た `add-cache` を `start_review` の `head` に渡す
- **THEN** `add-cache` の変更が始まり、次の `get_status` の `planned.rows` に `add-cache` は出ない
