## ADDED Requirements

### Requirement: 概要に承認の指紋を出す
TUI の概要の送り出しの行は、記録された最後の承認全体の指紋 (承認の操作の `(seq, kind, digest)` を seq の順に並べた JSON の SHA-256) の先頭 12 桁を出す (MUST)。`yugao approval show` と `get_approval` の `recorded.fingerprint` と同じ値で、外の画面と TUI の承認を見比べるためのもの。署名 (HMAC) は出さない。
根拠: 実装で書く (approval-show の design.md 5 章、design-output.md 3 章)

#### Scenario: 保留の承認の指紋
- **WHEN** 返信 2 つの承認が保留になっている変更の概要を開き、同じ変更で `yugao approval show --json` を動かす
- **THEN** 概要の「指紋」の 12 桁が、出力の `recorded.fingerprint` の先頭 12 桁と同じ
