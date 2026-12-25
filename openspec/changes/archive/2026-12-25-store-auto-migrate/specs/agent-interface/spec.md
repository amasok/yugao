## ADDED Requirements

### Requirement: MCP に store を移す道具と設定を変える口を出さない
MCP サーバーは、store を新しい版に移す道具と、`[store] migrate` を変える・読む道具を持ってはならない (MUST NOT)。設定 `[store] migrate = "auto"` が効いていても、`[mcp] repos` で許したほかのリポジトリの版の古い store は、移さずに断る。
根拠: Issue #377 (store-auto-migrate の design.md 5.2)

#### Scenario: 道具の一覧
- **WHEN** 設定が効いているまま `yugao mcp` の道具の一覧を読む
- **THEN** store を移す道具も、設定を扱う道具も無い

#### Scenario: 許したリポジトリの古い store
- **WHEN** 設定が効いているまま、`repo` に版の古い store を持つ許したリポジトリを渡して読む道具を呼ぶ
- **THEN** 断られ、その `yugao.db` は呼ぶ前と同じバイト列のまま
