## ADDED Requirements

### Requirement: 一言で頼む
yugao は、頼みごとの種類 `ask` を、開いたどの変更 (PR の前の自分の変更・自分の PR・他人の PR) にも積めるようにしなければならない (MUST)。`ask` はスレッドを取らず、一言は 1 バイト〜2 KiB の UTF-8 で空は断る。同じ変更に開いた `ask` は 1 つまで。レーンの付いた TUI で頼んだときは (`ask` に限らず)、変更のレーンが空ならその TUI のレーンを付ける。
根拠: Issue #243・#242 (agent-watch の design-ask.md 5 章・design-wait.md 3.3、決めること Q4・Q5)

#### Scenario: PR の前の変更に一言で頼む
- **WHEN** 人が PR を出す承認を待っている自分の変更 (PR の前) で `@` を開き、`a` で「コミットを 2 つに分けて」と頼む
- **THEN** `kind: "ask"` の頼みごとが積まれ、`wait_for_request` で返り、`events` の `agent_request` の行は `request_kind: "ask"` で一言を持たない

#### Scenario: 空の一言
- **WHEN** 人が `a` を選んで一言を書かずに頼む
- **THEN** 「一言を書いてください」で断り、行は増えない


## MODIFIED Requirements

### Requirement: agent に頼みごとをする
yugao は、人が自分の PR では返信案 (`reply`)・指摘を直す (`fix`)、他人の PR では PR 全体のレビュー (`review`) を対象のスレッドと 2 KiB までの一言を添えて、どの変更でも `ask` を頼めるようにし、`agent_requests` に積む (MUST)。頼めるのは書き手 `user:*` だけで、1 つの変更に開いた頼みごと (`queued`・`taken`) は 3 つまで。対象のスレッドは agent に渡したことにする。agent は頼みごとを受け取り (`taken`)、終えたこと (`done`・`failed`・`withdrawn`) と 4 KiB までの申告を書け、理由を添えて `queued` に戻せるが、頼みごとを作れない。結果の文と戻した理由は申告として出す。
根拠: 実装で書く (design-agent.md 3・4 章)、Issue #242・#243 (agent-watch の design-wait.md 3.3・4 章、design-ask.md 5 章、決めること Q4・Q5)

#### Scenario: 返信案を頼んで受け取る
- **WHEN** 人が自分の PR で `@r` を選び、未返信のスレッド 2 つと一言を添えて頼み、MCP の agent が `take_request` のあとに `draft_reply` を 2 つ置いて `finish_request` を呼ぶ
- **THEN** ダッシュボードの承認待ちに返信案が 2 つ受け入れ待ちで出て、偽の GitHub には何も届いていない

#### Scenario: agent が頼みごとを作ろうとする
- **WHEN** CLI の `agent:cli` が頼みごとを作る操作を試みる
- **THEN** そのような命令は無く、`agent_requests` に行は増えない

#### Scenario: 戻された頼みごと
- **WHEN** agent が頼みごとを `release`・`note: "prj-b の担当です"` で戻す
- **THEN** 4 承認待ちの頼みごとの行に「戻されました (agent の申告: prj-b の担当です)」と出る
