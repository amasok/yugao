## MODIFIED Requirements

### Requirement: 承認待ちの一覧を読むだけのコマンドと道具
yugao は `yugao approval list [--json] [--repo <鍵>] [--lane <レーン>] [--schema-version 1|2]` と MCP の `list_approvals` (`schema_version`・`lane`、`[mcp] repos` があれば `repo`) を持ち、TUI で承認が要る変更 (あなたの番・保留・失敗の自分の変更と、開いていて同じ状態のほかの人の変更) について、確認の画面ごとに 1 件を出す (MUST)。外では全体の登録のすべてを、中と MCP ではそのリポジトリだけを読む。出力は `schema_version`・`read_at`・`approvals` を持ち、CLI と MCP で同じ型。`edit_pr` の件と `lane` はそれぞれの要件に従う。
根拠: 実装で書く (approval-list の design.md 1・4 章、pr-edit の design-ui.md 4 章、mcp-repos、approval-lane の design.md 5 章)

#### Scenario: 2 つのリポジトリの承認待ち
- **WHEN** 登録した `acme/api` にユーザーの番の `open` の変更、`acme/web` に取り込み済みのほかの人の PR のユーザーの番の変更がある状態で、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** `approvals` に `acme/api` の `publish_pr` と `acme/web` の `review_pr` が `state: "awaiting_approval"`・`opens: true`・`checked_git: false` で出る

#### Scenario: エージェントの番の変更は出ない
- **WHEN** エージェントの番の変更と送り出し中の変更だけがあり、書き換えの案がないリポジトリで `yugao approval list --json` を動かす
- **THEN** `approvals` は空

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じリポジトリで、同じ表示の言語で、MCP の `list_approvals` とその中の `yugao approval list --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

#### Scenario: 許したリポジトリの承認待ち
- **WHEN** `acme/api` の中で起動し `acme/web` を `[mcp] repos` で許した MCP サーバーで、`list_approvals` を `repo: "acme/web"` で呼ぶ
- **THEN** 出力は `acme/web` の中で `yugao approval list --json` を動かしたときと `read_at` のほかは同じで、`acme/api` の件は出ない
