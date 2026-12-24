## MODIFIED Requirements

### Requirement: 確認の画面を開かないとき
TUI は、つながらない、`gh` がない・ログインしていない、push 先の URL が最初に `start_review` したときに記録した `owner/name` を指さない、base の remote 追跡の ref がない、番がエージェント、PR を出したあと、のどれかのときは、理由を出して確認の画面を開かない (MUST)。番がエージェントのときは、確かめて取り戻してから開ける (review-tui の「エージェントの番でも確かめて進める」)。終わっていない送り出しの操作があるときも開かない。ただし `held`・`failed` の操作から「承認し直す」で開くときは、`pending`・`sending` の操作がなければ開く。
根拠: 実装で書く (design.md 3.7・7.2、turn-return の design.md 4 章)

#### Scenario: gh にログインしていない
- **WHEN** `gh auth token` が失敗する状態で、概要で `P` を押す
- **THEN** 「GitHub にログインしていません。`gh auth login` を実行してください」と出し、確認の画面を開かない

#### Scenario: remote が始めたときと違う
- **WHEN** `start_review` のあとに `git remote set-url origin` で別の `owner/name` を指すようにして、概要で `P` を押す
- **THEN** 「remote が始めたときと違います」と出し、確認の画面を開かない

#### Scenario: 確認の画面を開いている間に渡される
- **WHEN** 確認の画面を開いている間に、別の TUI でその変更をエージェントに渡し、確認の画面で承認する
- **THEN** 「エージェントの番です」と断り、GitHub には何も届かない
