# agent-interface の差分

## ADDED Requirements

### Requirement: ファイルの「見た」は agent には読むだけにする
全体の範囲の `get_diff` と CLI の JSON の出力は、ファイルごとに、人が見たか (`seen`)・見たあとに変わったか (`changed`) を `seen` の欄で返し、どちらでもないときと、ほかの範囲では欄を省く (MUST)。MCP と CLI には、「見た」を付ける・外す道具を出さず、書けるのは TUI の人だけにする。`get_diff` の説明に、人の手元の目印で承認ではないことを書く。
根拠: 実装で書く (diff-reading の design.md 5 章・design-seen.md 5 章、#432)

#### Scenario: まだ見ていないファイルが分かる
- **WHEN** 人が 3 ファイルのうち 2 つに「見た」を付け、そのうち 1 つが変わったあとに、agent が `get_diff` を呼ぶ
- **THEN** 変わっていない 1 つは `seen: "seen"`、変わった 1 つは `seen: "changed"`、残りは `seen` の欄が無い

#### Scenario: agent は付けられない
- **WHEN** MCP の `tools/list` と CLI のコマンドの一覧を読む
- **THEN** ファイルの「見た」を付ける・外す道具とコマンドは無い
