## ADDED Requirements

### Requirement: 承認の中身にエージェントのレビューの種類の案を出す
`yugao approval show --json` と MCP の `get_approval` は、ほかの人の PR のレビューの画面の `submit_review` の送るものに、変更の今の head に結ばれたエージェントの案があるとき、`proposed_event`・`proposed_send_mode`・`proposed_by` (store の列の書き手)・`proposed_reason` (切って termsafe を通したもの) を足して出す (MUST)。`event`・`send_mode` は案を当てた初めの値で、案が承認のときも `event` は承認にしない。案が無い・前の head への案のときは鍵を出さない。鍵を足すだけで `schema_version` は変えない。
根拠: 実装で書く (review-proposal-web-picks の design.md 4・6 章)

#### Scenario: 案が出る
- **WHEN** エージェントが `propose_review` で `event: "APPROVE"`・`reason: "直っている"` を置いてから `yugao approval show pr:42 --json` を動かす
- **THEN** `submit_review` の送るものの `proposed_event` が `APPROVE`、`event` が `COMMENT`、`proposed_by` がその書き手、`proposed_reason` が `直っている` で、`schema_version` は変わらない

#### Scenario: 理由の制御文字
- **WHEN** 理由に `\u001b[31m` と向きを変える文字を含む案を置いてから `get_approval` を呼ぶ
- **THEN** `proposed_reason` にそれらの文字は出ない
