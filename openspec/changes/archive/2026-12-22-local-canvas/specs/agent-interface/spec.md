## ADDED Requirements

### Requirement: コミットの時刻とファイルを変えたコミットを読む
`get_review` と `yugao review show --json` のコミットには、コミットした時刻 `at` を付け、`get_diff` と `yugao diff --json` の範囲が `since_review` か `thread` (修正コミット。ほかの人の PR のスレッドのあとの差分は除く) のファイルには、その範囲でファイルを最後に変えたコミット `commit` (`oid` と `subject`) を付ける (MUST)。読めないときは欄を省く。`commit` の大きさも `get_diff` の 1 回の出力の上限に数える。
根拠: #262、local-canvas の design-review.md 1.3・4.1

#### Scenario: CLI と MCP で同じ
- **WHEN** 渡したあとに 2 つのファイルを 1 つずつのコミットで変えた変更で、`get_diff` を `range: "since_review"` で、`yugao diff --json` を同じ範囲で呼ぶ
- **THEN** 2 つの出力のファイルごとの `commit` は同じで、それぞれを変えたコミットを指す

#### Scenario: 全体の範囲
- **WHEN** `get_diff` を範囲 `all` で呼ぶ
- **THEN** ファイルに `commit` は無い

### Requirement: worktree の無い修正の頼みごとを受け取る
`take_request` (CLI の `yugao agent take`) は、PR の前の変更の `fix` に、変更のブランチの名前 `branch` と対象のローカルのスレッドを返し、`worktree` を返さない (MUST)。道具の説明に、worktree の無い修正はそのブランチに直接コミットし、コミットごとに `Yugao-Thread` の行を書き、commit なしで終えることと、ローカルのスレッドの指摘は `list_messages` の `thread` で読むことを書く。
根拠: #262、local-canvas の design-ask.md 4.3

#### Scenario: 受け取ったものから直す場所が分かる
- **WHEN** ブランチ `feat/due-date` の PR の前の変更の `fix` を agent が受け取る
- **THEN** 答えの `branch` は `feat/due-date` で、`worktree` は無く、対象のスレッドが場所と発言の数 `messages` と一緒に返り、その id で `list_messages` を呼ぶと人の指摘が読める
