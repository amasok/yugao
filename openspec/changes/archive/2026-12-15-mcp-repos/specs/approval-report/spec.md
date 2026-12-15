## MODIFIED Requirements

### Requirement: 承認待ちの一覧を読むだけのコマンドと道具
yugao は `yugao approval list [--json] [--repo <鍵>] [--schema-version 1|2]` と MCP の道具 `list_approvals` (`schema_version`、`[mcp] repos` があれば `repo` も) を持ち、TUI で承認が要る変更 (横断の画面の「あなたの番」「保留」「失敗」の行と、開いていてユーザーの番か保留・失敗のあるほかの人の変更) について、確認の画面ごとに 1 件を出す (MUST)。`edit_pr` の件は「承認待ちの一覧の書き換えの案と版」に従う。リポジトリの外では全体の登録のすべてを、中と MCP ではそのリポジトリ (MCP の `repo` では許したもの) だけを読む。出力は `schema_version`・`read_at`・`approvals` を持ち、CLI と MCP で同じ型。
根拠: 実装で書く (approval-list の design.md 1・4 章、pr-edit の design-ui.md 4 章、mcp-repos)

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
