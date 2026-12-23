## ADDED Requirements

### Requirement: Web の本人確認の前に APPROVE の件数を出す
`yugao web` は、本人確認の前の確認の一番上に、`APPROVE` で送る件数と、そのうちエージェントの案のままの件数を出し、案のままの件には印と理由を出さなければならない (MUST)。値は `begin` の応答だけから描き、0 件なら出さない。
根拠: Issue #303 (approve-proposal の design.md 4 章)

#### Scenario: 案のままと自分で選んだもの
- **WHEN** 設定が有効で、`APPROVE` の案のままの画面 1 つと、自分で `APPROVE` を選んだ画面 1 つを選んで承認を始める
- **THEN** 「APPROVE で送る: 2 件 (うち agent の案のまま 1 件)」が出て、印と理由は 1 つ目にだけ付く

#### Scenario: 確認のあとに案が変わる
- **WHEN** `begin` のあと、本人確認の前に、案のままの画面の案が store で書き換わる
- **THEN** `finish` はその画面を承認せず、偽の GitHub に何も届かない
