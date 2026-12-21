## ADDED Requirements

### Requirement: 会話の発言を待つ
`list_messages` (と `yugao agent messages`) は `wait_sec` (CLI は `--wait`、0〜600) が 0 より大きいとき、`after` (省けば呼んだ時点の最後の発言) より後に書き手がユーザー (`user:*`) で種類が `say` か `request` の発言が来るまで待たなければならない (MUST)。`after: "start"` は会話の頭から。来たら `status: "said"` と `after` より後の発言と次に渡す `cursor` を、時間切れは `status: "timeout"`・`messages: []`・進めない `cursor` (会話が空なら `start`) を返す。範囲の外・無い `after` は待たずに引数のエラー。待つ数は `wait_for_review` と同じ枠 (同時に 4 つ)。
根拠: Issue #241 (agent-watch の design-wait.md 2 章、決めること Q1・Q2)

#### Scenario: ユーザーの発言で返る
- **WHEN** agent が `list_messages` を `wait_sec: 300` で呼び、10 秒後に人が TUI の agent タブで `i` から発言する
- **THEN** 2 秒以内に `status: "said"` でその発言が返り、`cursor` はその発言の id

#### Scenario: 頼みごとでも返る
- **WHEN** 待っている間に、人がその変更に `@` で頼む
- **THEN** `kind: "request"` の発言が返る

#### Scenario: エージェントの発言では返らない
- **WHEN** 待っている間に、別の agent が `post_message` で書き、そのまま時間切れになる
- **THEN** `status: "timeout"`・`messages: []` が返り、`cursor` は呼んだときの位置のまま

#### Scenario: 待たない呼び方は今のまま
- **WHEN** `wait_sec` なしで `list_messages` を呼ぶ
- **THEN** 答えに `status`・`cursor` は無く、今と同じ形

#### Scenario: 範囲の外
- **WHEN** `wait_sec: 601` か、無い `after` で呼ぶ
- **THEN** 待たずに引数のエラーになる

### Requirement: 頼みごとを変更とレーンで絞って待つ
`wait_for_request` (と `yugao agent wait`) は `change` (CLI は引数) と `lane` (CLI は `--lane`) を任意で受け、指定したときはその変更の・そのレーンが完全一致する変更の `queued` の頼みごとだけで返らなければならない (MUST)。両方なら両方に合うもの。無い変更・形の違うレーンは待たずに引数のエラーにする。起動の `yugao mcp --lane` は絞りに使わない。省けば今と同じくリポジトリの `queued` 全部。
根拠: Issue #242 (agent-watch の design-wait.md 3 章)

#### Scenario: ほかの変更の頼みごとが残っている
- **WHEN** 変更 A に `queued` の頼みごとが残った状態で、agent が `wait_for_request` を `change: "B"`・`timeout_sec: 60` で呼び、20 秒後に人が B に頼む
- **THEN** 20 秒ほど待ってから、B の頼みごとだけが返る

#### Scenario: レーンで絞る
- **WHEN** レーン `prj-a` の変更と `prj-b` の変更に頼みごとが `queued` で、`wait_for_request` を `lane: "prj-a"` で呼ぶ
- **THEN** `prj-a` の変更の頼みごとだけがすぐ返る

### Requirement: 受け取った頼みごとを戻す
`finish_request` (と `yugao agent finish`) は `result: "release"` を受け、受け取った書き手の `taken` の頼みごとを `queued` に戻し、受け取った時刻を消し、`note` を戻した理由として残さなければならない (MUST)。戻された頼みごとは、`change`・`lane` で絞らない `wait_for_request` には返さない。`note` が空・`commit` と一緒・受け取ってから下書きか提案を置いたときは断る。戻しても出来事は出さない。`fix` の worktree とそのコミットは残す。
根拠: Issue #242 (agent-watch の design-wait.md 4 章、決めること Q3)

#### Scenario: 担当でない頼みごとを戻す
- **WHEN** agent A が受け取った頼みごとを `result: "release"`・`note: "prj-b の担当です"` で終え、そのあと agent B が `take_request` を呼ぶ
- **THEN** B が受け取れ、`events` の行は増えていない

#### Scenario: 絞らない待ちには返らない
- **WHEN** 頼みごとが戻されたあと、agent が絞らずに `wait_for_request` を `timeout_sec: 5` で呼ぶ
- **THEN** その頼みごとは返らず `timeout` になり、`change` を付けて呼ぶと返る

#### Scenario: 下書きを結んだあと
- **WHEN** agent が `draft_reply` を `request` 付きで置いたあとで `release` する
- **THEN** 「作ったものがある頼みごとは戻せません」で断られ、頼みごとは `taken` のまま

### Requirement: 待っているエージェントを記録する
待つ呼び出し (`wait_for_request`・`wait_for_review`・`list_messages` の `wait_sec` と同じ CLI) は、書き手・リポジトリ・絞りのレーンと変更・待ち始めと期限・待ち終えた時刻を、yugao の state のフォルダの `agent-watch.json` に残さなければならない (MUST)。store には書かない。同じ書き手と絞りは 10 秒に 1 回まで、64 件まで。書けなくても待つ呼び出しの答えは変えず、記録は表示だけに使う。`get_status` の `watchers: true` と `yugao status --watchers` は、その記録を状態 (`watching`・`replying`) つきで読むだけで返す。
根拠: Issue #244 (agent-watch の design-status.md 10 章、決めること Q6・Q8)

#### Scenario: 待っている間の記録
- **WHEN** `yugao mcp` (クライアントの名前 `claude-code`) の agent が `wait_for_request` を `lane: "prj-a"` で呼んでいる間に、`yugao status --watchers --json` を動かす
- **THEN** `writer: "agent:mcp:claude-code"`・`lane: "prj-a"`・`state: "watching"` の行が出て、store の `data_version` は変わっていない

#### Scenario: 壊れた記録のファイル
- **WHEN** `agent-watch.json` が 1 MiB のファイルか、シンボリックリンクになっている
- **THEN** 見張りは無いものとして読み、待つ呼び出しはふつうに答える

## MODIFIED Requirements

### Requirement: 人だけの操作を agent の道具に出さない
MCP サーバーと CLI は、提案を受け入れる・捨てる・頼みごとを作る・スレッドを見た印を付ける・会話を既読にする・ローカルのメモにする・送る前の確認の承認・push を出さない (MUST)。agent ができるのは、提案を置く・会話に書く・頼みごとを受け取って終える・受け取った頼みごとを戻す (`finish_request` の `release`)・自分の提案を取り下げる (`finish_request` の `withdraw`) だけにし、`app` のエージェントの面 (`AgentReview`・`AgentQuery`・`AgentSync`) のメソッドの一覧で固定する。
根拠: 実装で書く (design.md 6 章・7.3)、Issue #242・#246 (agent-watch の design-wait.md 4 章・design-status.md 11.5)

#### Scenario: 道具の一覧
- **WHEN** MCP の `tools/list` を読む
- **THEN** 受け入れ・捨てる・頼む・見た印・既読・承認・push の道具は無い

### Requirement: 頼みごとは 1 つの agent だけが受け取って終える
`take_request` は `queued` の頼みごとを 1 つの agent にだけ渡して `taken` にし、`finish_request` は受け取った書き手が `taken` のときだけ受け付ける (MUST)。取り消した (`canceled`) 頼みごとの `finish_request` は断る。`release` で `queued` に戻った頼みごとは、また 1 つの agent だけが受け取れる。
根拠: 実装で書く (design-store.md 4 章)、Issue #242 (agent-watch の design-wait.md 4 章)

#### Scenario: 2 つの agent が同時に受け取る
- **WHEN** 2 つの MCP の agent が同じ頼みごとに同時に `take_request` を呼ぶ
- **THEN** 1 つだけが材料を受け取り、もう 1 つは「ほかの agent が受け取りました」で断られる

#### Scenario: 戻した頼みごとを同時に受け取る
- **WHEN** `release` で戻した頼みごとに、2 つの agent が同時に `take_request` を呼ぶ
- **THEN** 1 つだけが受け取る
