## ADDED Requirements

### Requirement: MCP と CLI に利用者のコマンドを動かす口を出さない
MCP サーバーとエージェント向けの CLI は、`[open] command` のコマンドを動かす道具・コマンドと、その設定を読む・変える道具・コマンドを持ってはならない (MUST NOT)。`yugao tui open` で動いている TUI に概要を開かせても、コマンドは動かない (動くのは、利用者が TUI の概要で `O` を押したときだけ)。
根拠: Issue #395 (open-command の design.md 5.1・6 章)

#### Scenario: 道具の一覧
- **WHEN** `[open] command` が効いているまま `yugao mcp` の道具の一覧と `yugao --help` のコマンドの一覧を読む
- **THEN** コマンドを動かすものも、その設定を扱うものも無い

#### Scenario: 外から概要を開く
- **WHEN** `[open] command` が効いている TUI に、`yugao tui open` で PR のある変更の概要を開かせる
- **THEN** 概要は開くが、コマンドは動かない
