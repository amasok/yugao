## ADDED Requirements

### Requirement: 自動で store を移している間の quit
`[store] migrate = "auto"` で store を移している間に `yugao tui quit` を受けた TUI は、`ctrl+c` と同じに扱う (MUST): 今移している 1 つが終わったら、残りを移さずに終わる。このときは「最後の操作から 2 秒」を見ない (「書きかけが無ければ外から閉じる」の例外)。書きかけ・送信中のものがあるときは、今までどおり何もしない。
根拠: Issue #377 (store-auto-migrate の design.md 3 章)

#### Scenario: 移している間に quit が届く
- **WHEN** 2 つの store を自動で移している 1 つ目の途中の TUI に、キーを押した直後に `yugao tui quit` を送る
- **THEN** 1 つ目が移り終わったら TUI は終わり、2 つ目は移さない

#### Scenario: 書きかけがある
- **WHEN** 自動で移している間に入力欄へ字を書いた TUI に `yugao tui quit` を送る
- **THEN** TUI は終わらず、書いた字も変わらない
