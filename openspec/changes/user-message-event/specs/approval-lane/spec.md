## MODIFIED Requirements

### Requirement: 承認待ちにする呼び出しで変更にレーンを付ける
エージェントが変更を承認待ちにする呼び出し (`request_review`・`update_description`・`propose_review`・`start_review` の `pr`、CLI の `review request`・`review describe`・`review propose`) は、レーンを変更に記録しなければならない (MUST)。レーンは引数 `lane` (CLI は全体のフラグ `--lane`)、無ければ起動の `yugao mcp --lane` (CLI は環境変数 `YUGAO_LANE`) で決まる。決まったレーンが空でなければ変更のレーンをそれにし、空なら今のまま残す。人 (TUI・web) の操作は、レーンの付いた TUI から頼む・発言する・対応案を受け入れる・承認待ちにするときに空のレーンを埋めるほかは、変更のレーンを変えない。
根拠: Issue #221 (approval-lane の design.md 3.2・3.3・4.2 章、決めること 1)・#242・#263

#### Scenario: 起動のレーンで頼む
- **WHEN** `yugao mcp --lane prj-a` の MCP で `request_review` を呼ぶ
- **THEN** 変更のレーンは `prj-a` になり、`list_approvals` のその件の `lane` は `prj-a`

#### Scenario: 引数で上書きする
- **WHEN** `yugao mcp --lane prj-a` の MCP で `update_description` を `lane: "prj-b"` で呼ぶ
- **THEN** 変更のレーンは `prj-b`

#### Scenario: レーンなしで頼み直す
- **WHEN** レーン `prj-b` の変更に、起動のレーンの無い MCP で `lane` を付けずに `request_review` を呼ぶ
- **THEN** 変更のレーンは `prj-b` のまま
