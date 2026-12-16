## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`open_approval_page`・`propose_review` の 18 と、「会話・下書き・頼みごと・openspec の道具」の 7 つの、合わせて 25 の道具を出し、`[mcp] repos` があれば `list_repos` を足す (MUST)。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、本変更)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 25 の道具 (`repos` があれば 26) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch`・`accept`・`discard` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を開くだけの `open_approval_page` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 25 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

### Requirement: 自分の番を待つ
`wait_for_review` (CLI の `yugao review wait`) は、指定した変更の番がエージェントになるまで最大 `timeout_sec` 秒 (既定 300、1〜1800) 待ち、番がエージェントになったら `status: "your_turn"` とラウンドと、開いているスレッドと対応済みのスレッドを全部、`needs_agent` の印を付けて返す (MUST)。どの結果にも、その変更の待っている頼みごと (`queued`) の数 `requests` を付け、頼みごとが来たときも `status: "request"` で待つのをやめる。時間切れなら `status: "timeout"` を返し (CLI は終了コード 3)、変更が閉じた状態なら `closed` を返す。範囲の外の `timeout_sec` は断る。PR を出した変更での待ち方は、「PR を出したあとの待ち方」に書く。
根拠: 実装で書く (ADR 0104、第 2 段階の design 7.1)

#### Scenario: ユーザーが渡すのを待つ
- **WHEN** エージェントが `wait_for_review` を `timeout_sec: 600` で呼び、その 20 秒後にユーザーが TUI で 2 つの指摘を渡す
- **THEN** 2 秒以内に `your_turn` が返り、その 2 つのスレッドは `needs_agent: true` で含まれる

#### Scenario: 誰も渡さない
- **WHEN** エージェントが `wait_for_review` を `timeout_sec: 5` で呼び、誰も渡さない
- **THEN** 5 秒ほどで `status: "timeout"` が返り、変更は何も変わらない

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

### Requirement: 新しい道具は渡していない他者の文を出さない
`list_messages`・`list_drafts`・`get_openspec` (と同じ CLI) は、利用者が渡していない他者の文を出さない (MUST)。`list_messages` は設定のコマンドの答え (`agent:ask`) を出さず、`list_drafts` は渡したスレッドと会話のスレッドのものだけを出し (ほかは数だけ)、`get_openspec` の見つけた所は PR の説明と渡したスレッドのコメントだけを出す。
根拠: 実装で書く (tui-redesign の design.md 6 章)

#### Scenario: 渡していないコメントの文
- **WHEN** 渡していないスレッドのコメントに `openspec/changes/add-x/` があり、agent が `get_openspec` を呼ぶ
- **THEN** 変更 `add-x` の名前は出るが、見つけた所 (誰のコメントの何行目) とコメントの文は出ない

### Requirement: 頼みごとは 1 つの agent だけが受け取って終える
`take_request` は `queued` の頼みごとを 1 つの agent にだけ渡して `taken` にし、`finish_request` は受け取った書き手が `taken` のときだけ受け付ける (MUST)。取り消した (`canceled`) 頼みごとの `finish_request` は断る。
根拠: 実装で書く (design-store.md 4 章)

#### Scenario: 2 つの agent が同時に受け取る
- **WHEN** 2 つの MCP の agent が同じ頼みごとに同時に `take_request` を呼ぶ
- **THEN** 1 つだけが材料を受け取り、もう 1 つは「ほかの agent が受け取りました」で断られる
