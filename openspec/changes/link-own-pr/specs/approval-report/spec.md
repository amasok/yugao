## ADDED Requirements

### Requirement: 承認の中身に取り込みの案の画面を出す
`approval show --json` と MCP の `get_approval` の版 2 は、生きている取り込みの案 (`open` の変更の未承認の案) がある変更に `kind: "link_pr"` (`tui_key` は `L`) の画面を、案の値を `link` に、`left_to_tui` に `viewer`・`pr_author`・`pr_head` を、`checked_on_github: false` で出し、その変更の `publish_pr` は開かず `why_not` に承認待ちを出す (MUST)。版 1 では `link_pr` を出さず `hidden_screens` に数える。`approval list` と `list_approvals` も同じ判定と版の扱いにする。GitHub に問い合わせない。
根拠: 実装で書く (link-own-pr の design-ui.md 3 章)

#### Scenario: 案の画面
- **WHEN** エージェントが自分の PR #42 の取り込みの案を作り、`yugao approval show --json` を動かす
- **THEN** `screens` に `kind: "link_pr"`・`opens: true`・`pr_number: 42` の画面があり、`publish_pr` は `opens: false`

#### Scenario: 版 1 では出さない
- **WHEN** 同じ変更で `yugao approval show --json --schema-version 1` を動かす
- **THEN** `screens` に `link_pr` がなく、`hidden_screens` が 1

### Requirement: 取り込みの案の承認の記録を出す
`approval show --json` と MCP の `get_approval` の版 2 は、変更の最後の承認が取り込みの案の承認なら `recorded` を `kind: "link_pr"` (書き手・時刻・指紋、`ops` は空) にし、版 1 では今のまま outbox の最後の承認を出す (MUST)。
根拠: 実装で書く (link-own-pr の design.md 5.5)

#### Scenario: 承認の記録
- **WHEN** 案を Web で承認した後に `yugao approval show --json` を動かす
- **THEN** `recorded.kind` が `link_pr`、`recorded.approved_by` が `user:web`、`recorded.ops` が空
