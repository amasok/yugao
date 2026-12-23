## ADDED Requirements

### Requirement: 組の承認の前に APPROVE の件数を出す
TUI の組の画面は、`y` の 1 回目の要点に `APPROVE` で送る件数と、そのうちエージェントの案のままの件数を、2 回目の `y` の案内のすぐ上に注意の色で出さなければならない (MUST)。人が選んだ `APPROVE` も数え、pending に積むものは数えず、0 件なら出さない。案のままの件には `[agent の案]` と理由を付ける。画面が低くても、この行と案内は隠さない。
根拠: Issue #303 (approve-proposal の design.md 4 章)

#### Scenario: 3 件の組
- **WHEN** 設定が有効で、`APPROVE` の案 2 件とコメントの案 1 件の組の画面で `y` を 1 回押す
- **THEN** 「APPROVE で送る: 2 件 (うち agent の案のまま 2 件)」が出て、偽の GitHub にはまだ何も届かない

#### Scenario: 2 回の y の間に書き換わる
- **WHEN** `y` の 1 回目のあとに 1 件の案の理由と、組の行の指紋が store で書き換わり、`y` をもう一度押す
- **THEN** 1 件も承認されない

#### Scenario: 低い画面
- **WHEN** 10 件の組を高さ 20 の端末で開いて `y` を 1 回押す
- **THEN** 件数の行と「もう一度 y で承認」が見えていて、省いた要点の数が出る
