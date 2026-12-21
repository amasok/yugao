## ADDED Requirements

### Requirement: 出来事の行にレーンを出す
yugao は、出来事を書くとき、その変更にレーン (`changes.lane`) があれば同じ Tx でそのレーンを `events` の行に持ち、`yugao events --jsonl` と `list_events` の行に `lane` として出さなければならない (MUST)。レーンを付ける操作と出来事が同じ Tx なら、付けたあとのレーンを持つ。あとで変更のレーンが変わっても、書いた行のレーンは変えない。読んだ値が形に合わなければ空として出し、`summary` には入れない。
根拠: Issue #250 (agent-watch の design.md 14 章、決めること Q12)

#### Scenario: 頼みごとの行のレーン
- **WHEN** レーン `prj-a` の変更に人が `@` で頼み、`yugao events --jsonl` を読む
- **THEN** `kind: "agent_request"` の行に `"lane":"prj-a"` があり、一言は無い

#### Scenario: レーンの付いた TUI で頼む
- **WHEN** レーンの無い変更に、`yugao tui --lane prj-b` の TUI で人が頼む
- **THEN** 変更のレーンが `prj-b` になり、その `agent_request` の行も `"lane":"prj-b"`

#### Scenario: レーンの無い変更
- **WHEN** レーンの無い変更が承認待ちになる
- **THEN** `approval_queued` の行に `lane` は無い
