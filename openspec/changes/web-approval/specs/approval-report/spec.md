## ADDED Requirements

### Requirement: 記録された承認の入口を出す
`approval show` と `get_approval` は、記録された最後の承認の書き手 (`user:tui` / `user:web`) を `recorded.approved_by` に出す (MUST)。値は store の列から読み、署名を確かめていないこと (`recorded.signature_checked: false`) は変えない。集合にない値は `"?"` にする。TUI の概要の送り出しの行は、`user:web` の承認に「Web で承認」の印を出す。
根拠: 実装で書く (web-approval の design.md 7 章)

#### Scenario: Web で承認した変更
- **WHEN** `yugao web` で承認した変更について、`yugao approval show --json` と MCP の `get_approval` を呼ぶ
- **THEN** どちらも `recorded.approved_by` が `user:web` で、`recorded.signature_checked` は偽
