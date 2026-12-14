## MODIFIED Requirements

### Requirement: 承認待ちの一覧を読むだけのコマンドと道具
yugao は `yugao approval list [--json] [--repo <鍵>] [--schema-version 1|2]` と MCP の道具 `list_approvals` を持ち、TUI で承認が要る変更 (自分の変更は横断の画面の「あなたの番」「保留」「失敗」の行と同じもの、ほかの人の変更は開いていてユーザーの番か保留・失敗のあるもの) について、確認の画面ごとに 1 件を出す (MUST)。ただし `edit_pr` の件は「承認待ちの一覧の書き換えの案と版」に従う。リポジトリの外では全体の登録のすべてを、リポジトリの中と MCP ではそのリポジトリだけを読む。出力は `schema_version`・`read_at`・`approvals` を持ち、CLI の `--json` と MCP は同じ型を返す。
根拠: 実装で書く (approval-list の design.md 1・4 章、pr-edit の design-ui.md 4 章)

#### Scenario: 2 つのリポジトリの承認待ち
- **WHEN** 登録した `acme/api` にユーザーの番の `open` の変更、`acme/web` に取り込み済みのほかの人の PR のユーザーの番の変更がある状態で、リポジトリの外で `yugao approval list --json` を動かす
- **THEN** `approvals` に `acme/api` の `publish_pr` と `acme/web` の `review_pr` が `state: "awaiting_approval"`・`opens: true`・`checked_git: false` で出る

#### Scenario: エージェントの番の変更は出ない
- **WHEN** エージェントの番の変更と送り出し中の変更だけがあり、書き換えの案がないリポジトリで `yugao approval list --json` を動かす
- **THEN** `approvals` は空

#### Scenario: CLI と MCP で同じ
- **WHEN** 同じリポジトリで、同じ表示の言語で、MCP の `list_approvals` とその中の `yugao approval list --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持つ

## ADDED Requirements

### Requirement: 承認待ちの一覧の書き換えの案と版
`approval list` と `list_approvals` は、書き換えの案のある PR を出した後の自分の変更を、番を問わず `edit_pr` の件として出す (MUST)。出力の `schema_version` は既定で 2 とし、1 を求められたら `edit_pr` の件を出さずに、その数を `hidden` に出す。MCP の `list_approvals` の `schema_version` は省いて呼べる。
根拠: 実装で書く (pr-edit の design-ui.md 4 章)

#### Scenario: エージェントの番の変更の書き換えの案
- **WHEN** エージェントの番の `published` の変更に CLI で書き換えの案を置き、`yugao approval list --json` を動かす
- **THEN** その変更の `edit_pr` の件が出て、`created_by` が `agent:cli`

#### Scenario: 版 1 を求める受け手
- **WHEN** 書き換えの案のある変更があるリポジトリで `yugao approval list --json --schema-version 1` を動かす
- **THEN** `schema_version` が 1 で、`edit_pr` の件は出ず、`hidden` が 1

### Requirement: 承認の中身の出力の版 2 と書き換えの画面
`approval show --json` と MCP の `get_approval` の出力は `schema_version` 2 とし、`screens[].kind` に `edit_pr` (`tui_key` は `E`)、`sends[].op` に `update_pr` を持つ (MUST)。`edit_pr` の画面は、書き換えの案があるか、書き換えの操作が保留・失敗のときだけ出し、送る 1 件に before (store の写し、`external: true`)・after・変える欄・案の書き手を出す。`--schema-version 1` (MCP の `schema_version: 1`) では `edit_pr` の画面を出さず、外した数を `hidden_screens` に出す。1 と 2 のほかは断る。
根拠: 実装で書く (pr-edit の design-ui.md 3 章)

#### Scenario: 書き換えの画面
- **WHEN** PR を出した後の自分の変更に本文の書き換えの案を置き、`yugao approval show --json` を動かす
- **THEN** `schema_version` が 2 で、`screens` に `kind: "edit_pr"`・`tui_key: "E"` の画面があり、`sends[0].op` が `update_pr`、`sends[0].edit.set_body` が真

#### Scenario: 版 1 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 1` を動かす
- **THEN** `schema_version` が 1 で、`screens` に `edit_pr` がなく、`hidden_screens` が 1
