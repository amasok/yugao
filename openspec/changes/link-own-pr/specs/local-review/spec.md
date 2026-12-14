## MODIFIED Requirements

### Requirement: ほかの人の PR の変更
yugao は、ほかの人の PR を `role = theirs` の変更として持ち、1 つの PR に開いた変更を 1 つにし、PR の作者が viewer の PR では `theirs` の変更を作らない (MUST)。作者が viewer の PR は、エージェントの `start_review` では取り込みの案 (自分の変更と未承認の案) にし、TUI では「自分の PR は、自分の変更として扱います」で断る。`theirs` の変更では、説明の更新・レビュアーの案・PR を出す・merge・早送り・結び付け直し・取り込みの案と承認を「ほかの人の PR では使えません」で断り、ローカルのコメント・返信・渡す・頼む・閉じるは第 1 段階のまま使える。差分は `merge-base(base, head)...head` で、第 1 段階の差分の作り方と位置の決まりのまま。根拠: 実装で書く (design-theirs.md 1 章、link-own-pr の design.md 3 章)

#### Scenario: 自分の PR を始めようとする
- **WHEN** TUI のほかの人の PR の道で、作者が viewer の PR の番号で始めようとする
- **THEN** 変更は作られず「自分の PR は、自分の変更として扱います」と出る

#### Scenario: 自分の PR をエージェントが始める
- **WHEN** エージェントが MCP の `start_review` に、作者が viewer の PR の番号を渡す
- **THEN** `theirs` の変更はできず、`role = mine` の `open` の変更と未承認の取り込みの案ができる

#### Scenario: 説明を直そうとする
- **WHEN** `theirs` の変更で `update_description` を呼ぶ
- **THEN** 「ほかの人の PR では使えません」で断られ、何も変わらない
