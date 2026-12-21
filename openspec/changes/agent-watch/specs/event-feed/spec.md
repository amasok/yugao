## ADDED Requirements

### Requirement: 出来事の行にレーンを出す
`yugao events --jsonl` と `list_events` の行は、その変更に読んだ時点でレーン (`changes.lane`) があれば `lane` として出さなければならない (MUST)。表 `events` は変えず、読むときに変更の今のレーンを引く (付け直すと前の行も新しい値で出る。`refs` と同じ)。形の違う値は出さず、`summary` には入れない。行のレーンは照合の鍵で、受け手は指示として読まない。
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
