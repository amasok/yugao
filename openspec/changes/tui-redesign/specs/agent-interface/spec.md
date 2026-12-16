## ADDED Requirements

### Requirement: 会話・下書き・頼みごと・openspec の道具
MCP サーバーは、道具 `get_openspec`・`list_drafts`・`list_messages`・`post_message`・`wait_for_request`・`take_request`・`finish_request` を出し、CLI は同じものを `yugao openspec list|show`・`yugao draft list`・`yugao agent messages|say|requests|take|finish` で出し、出力を readmodel の同じ形にする (MUST)。`[mcp] repos` があるときは今の道具と同じく `repo` を受ける。書き込みの道具は今の書き込みの回数の上限に数え、`wait_for_request` と読む道具は数えない。`--tool-prefix` の名前の付け替えと案内の文の道具名も同じ決まりにする。
根拠: 実装で書く (tui-redesign の design.md 6 章、design-agent.md 3.1)

#### Scenario: CLI と MCP が同じ形
- **WHEN** 同じ変更について `yugao draft list --json` と `list_drafts` を呼ぶ
- **THEN** 2 つの出力は同じ JSON の形と値になる

#### Scenario: 頼みごとを待つ
- **WHEN** agent が `wait_for_request` を呼んで待っている間に、人が TUI で `@v` を頼む
- **THEN** `wait_for_request` がその頼みごとの id と種類と一言を返す

### Requirement: 人だけの操作を agent の道具に出さない
MCP サーバーと CLI は、提案を受け入れる・捨てる・頼みごとを作る・スレッドを見た印を付ける・ローカルのメモにする・送る前の確認の承認・push を出さない (MUST)。agent ができるのは、提案を置く・会話に書く・頼みごとを受け取って終える・自分の提案を取り下げる (`finish_request` の `withdraw`) だけにし、`app` のエージェントの面 (`AgentReview`・`AgentQuery`・`AgentSync`) のメソッドの一覧で固定する。
根拠: 実装で書く (design.md 6 章・7.3)

#### Scenario: 道具の一覧
- **WHEN** MCP の `tools/list` を読む
- **THEN** 受け入れ・捨てる・頼む・見た印・承認・push の道具は無い

### Requirement: agent の終えた申告を確かめていない文として出す
yugao は、`finish_request` の申告 (`note`、4 KiB まで) を termsafe を通して「agent の申告」と添えて出し、テストが通った・直したなどの申告で受け入れや承認の判断を変えない (MUST)。`@f` の `commit` は yugao が git のオブジェクトで確かめた結果だけを使う。
根拠: 実装で書く (design.md 7.3、design-agent.md 5.2)

#### Scenario: テストが通ったという申告
- **WHEN** agent が `note` に「テスト通った」と書いて `finish_request` を呼ぶ
- **THEN** 承認待ちと送る前の確認に「agent の申告: テスト通った」と出て、yugao はテストを動かさない
