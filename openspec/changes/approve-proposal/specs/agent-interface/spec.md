## ADDED Requirements

### Requirement: 承認の案を初めの値にする設定をエージェントに触らせない
MCP の道具と CLI のコマンドは、`[review] approve_proposal` を変える口を持ってはならない (MUST NOT)。`propose_review` と `yugao review propose` の説明は、`APPROVE` の案がユーザーの設定で許したときだけ初めの値になり、どちらでも承認するのはユーザーであることを書く。案の結果に設定の値は出さない。
根拠: Issue #303 (approve-proposal の design.md 1・5 章)

#### Scenario: 設定によらず同じ結果
- **WHEN** 設定が有効なときと無効なときに、同じ `APPROVE` の案を `propose_review` で置く
- **THEN** 時刻のほかは同じ結果が返り、設定の値はどこにも出ない
