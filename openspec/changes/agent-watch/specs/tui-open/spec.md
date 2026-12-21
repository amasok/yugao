## ADDED Requirements

### Requirement: 開く先のタブを選ぶ
`yugao tui open <target> --tab agent` と MCP の `open_in_tui` の `tab: "agent"` は、その変更を agent タブで開く先として届けなければならない (MUST)。値は `agent` だけで、ほかの値・`target` なし・`--approval`・`--approvals`・`--approvals-lane` (`approval`・`approvals`・`approvals_lane`)・`web: true` と一緒は、何も届けずに断る (CLI は終了コード 2、MCP は引数のエラー)。受けた TUI は今と同じく表示を移さず印を出し、`ctrl+o` でその変更の agent タブに移る。`tab` を知らない TUI に届けたときは、別の画面で開かせず `refused`・`detail: "old_tui"` で答える。
根拠: Issue #245 (agent-watch の design-status.md 12 章、決めること Q11)

#### Scenario: agent タブで開く
- **WHEN** 動いている TUI に `yugao tui open acme/api:add-limiter --tab agent` を送り、TUI で `ctrl+o` を押す
- **THEN** 変更 `add-limiter` のレビューの画面が agent タブで開く

#### Scenario: 確認の画面と一緒
- **WHEN** `yugao tui open acme/api:add-limiter --tab agent --approval` を動かす
- **THEN** 何も届けずに終了コード 2 で終わる
