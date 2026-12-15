## MODIFIED Requirements

### Requirement: 約束した JSON の形
`yugao status --json` は、`schema_version` (今は 1)・`mode` (`repo` / `folder`)・`read_at`・`note`・`totals`・`repos` を持つ JSON を出し、`repos` の要素と `rows` の要素は横断の画面の行と同じキーと値の集合にする (MUST)。`repos` の要素には、登録の `owner/name` が `scope` として 1 つに決まるとき (spec `repo-scope`) だけ `scope` を付ける。`schema_version` が同じあいだは、キーを消さない・名前を変えない・意味と値の集合を変えない。`totals.needs_you` は、印が「あなたの番」「保留」「失敗」の行の数の和にする。
根拠: 実装で書く (design.md 4 章、mcp-repos の design-mcp.md 2.2)

#### Scenario: 承認待ちの数
- **WHEN** あなたの番が 1 件、保留が 1 件、エージェントの番が 1 件の store で `yugao status --json` を動かす
- **THEN** `totals.needs_you` が 2、`totals.user` が 1、`totals.held` が 1、`totals.agent` が 1 になる

#### Scenario: 形の版
- **WHEN** `yugao status --json` を動かす
- **THEN** 出力の `schema_version` が 1 で、キーの集合 (入れ子を含む) と `status`・`turn`・`state`・`mark` などの値の集合が、テストで固定した表とちょうど同じ

#### Scenario: 行の scope
- **WHEN** `acme/api` と、`owner/name` の無いパスだけの項目を登録して、リポジトリの外で `yugao status --json` を動かす
- **THEN** `api` の行に `scope: "acme/api"` が付き、パスだけの項目の行には `scope` が無い
