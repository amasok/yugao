## MODIFIED Requirements

### Requirement: 承認待ちの一覧を読むだけのコマンドと道具
yugao は `yugao approval list [--json] [--repo <鍵>] [--lane <レーン>] [--schema-version 1|2|3]` と MCP の `list_approvals` (`schema_version`・`lane`、`[mcp] repos` があれば `repo`) を持ち、TUI で承認が要る変更 (あなたの番・保留・失敗の自分の変更と、開いていて同じ状態のほかの人の変更) について、確認の画面ごとに 1 件を出す (MUST)。外では全体の登録のすべてを、中と MCP ではそのリポジトリだけを読む。出力は `schema_version`・`read_at`・`approvals` を持ち、CLI と MCP で同じ型。`edit_pr` の件と `lane` はそれぞれの要件に従う。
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

### Requirement: 承認待ちの一覧の書き換えの案と版
`approval list` と `list_approvals` は、書き換えの案のある PR を出した後の自分の変更を、番を問わず `edit_pr` の件として出す (MUST)。artifact を付ける案か、保留・失敗の `put_artifact` のある自分の変更は、番を問わず、変更ごとに 1 件の `artifact_pr` の件として出す (MUST)。出力の `schema_version` は既定で 3 とし、1 を求められたら `edit_pr` と `artifact_pr` の件を、2 を求められたら `artifact_pr` の件を出さずに、その数を `hidden` に出す。MCP の `list_approvals` の `schema_version` は省いて呼べる。
根拠: 実装で書く (pr-edit の design-ui.md 4 章)、Issue #387 (pr-artifacts の design-write.md 8 章)

#### Scenario: エージェントの番の変更の書き換えの案
- **WHEN** エージェントの番の `published` の変更に CLI で書き換えの案を置き、`yugao approval list --json` を動かす
- **THEN** その変更の `edit_pr` の件が出て、`created_by` が `agent:cli`

#### Scenario: 版 1 を求める受け手
- **WHEN** 書き換えの案のある変更があるリポジトリで `yugao approval list --json --schema-version 1` を動かす
- **THEN** `schema_version` が 1 で、`edit_pr` の件は出ず、`hidden` が 1

#### Scenario: 案が 2 つある変更
- **WHEN** artifact を付ける案が 2 つある変更があるリポジトリで `yugao approval list --json` を動かす
- **THEN** `schema_version` が 3 で、その変更の `artifact_pr` の件が 1 件だけ出る

#### Scenario: 版 2 を求める受け手
- **WHEN** 同じリポジトリで `yugao approval list --json --schema-version 2` を動かす
- **THEN** `artifact_pr` の件は出ず、`hidden` が 1

### Requirement: 承認の中身の出力の版 2 と書き換えの画面
`approval show --json` と MCP の `get_approval` の出力は既定で `schema_version` 3 とし、`screens[].kind` に `edit_pr` (`tui_key` は `E`)、`sends[].op` に `update_pr` を持つ (MUST)。`edit_pr` の画面は、書き換えの案があるか、書き換えの操作が保留・失敗のときだけ出し、送る 1 件に before (store の写し、`external: true`)・after・変える欄・案の書き手を出す。`--schema-version 1` (MCP の `schema_version: 1`) では `edit_pr` の画面を出さず、外した数を `hidden_screens` に出す。1・2・3 のほかは断る。
根拠: 実装で書く (pr-edit の design-ui.md 3 章)、Issue #387 (pr-artifacts の design-write.md 8 章)

#### Scenario: 書き換えの画面
- **WHEN** PR を出した後の自分の変更に本文の書き換えの案を置き、`yugao approval show --json` を動かす
- **THEN** `schema_version` が 3 で、`screens` に `kind: "edit_pr"`・`tui_key: "E"` の画面があり、`sends[0].op` が `update_pr`、`sends[0].edit.set_body` が真

#### Scenario: 版 1 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 1` を動かす
- **THEN** `schema_version` が 1 で、`screens` に `edit_pr` がなく、`hidden_screens` が 1

## ADDED Requirements

### Requirement: 承認の中身に artifact を付ける画面を出す
`approval show --json` と MCP の `get_approval` は、版 3 で、artifact を付ける案か、保留・失敗の `put_artifact` があるとき、`screens[].kind` に `artifact_pr` (`tui_key` は `a`) を 1 つ出し、`sends[]` に案ごとの `put_artifact` (名前・種類・置き換える番号・送る本文) を出す (MUST)。版 1・2 では `artifact_pr` の画面と `put_artifact` の操作を出さず、外した数を `hidden_screens`・`hidden_ops` に出す。設定 `[github] artifacts = false` のときは、`artifact_pr` の画面と `approval list` の件を出さず、数にも入れない。記録された `put_artifact` の承認は、種類・名前・状態だけを出す。
根拠: Issue #387 (pr-artifacts の design-write.md 8 章)

#### Scenario: 設定で artifacts を切っている
- **WHEN** artifact を付ける案のある変更で `config.toml` に `[github] artifacts = false` を書き、`yugao approval show --json` を動かす
- **THEN** `screens` に `artifact_pr` がなく、案の名前も本文も出ない

#### Scenario: artifact を付ける案の画面
- **WHEN** PR を出した後の自分の変更に artifact を付ける案を置き、`yugao approval show --json` を動かす
- **THEN** `screens` に `kind: "artifact_pr"`・`tui_key: "a"` の画面があり、`sends[0].op` が `put_artifact`

#### Scenario: 版 2 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 2` を動かす
- **THEN** `screens` に `artifact_pr` がなく、`hidden_screens` が 1
