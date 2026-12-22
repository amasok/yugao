## ADDED Requirements

### Requirement: スレッドの会話を書いて読む
MCP の `post_message`・`list_messages` と CLI の `yugao agent say`・`yugao agent messages` は、`thread` (`--thread`) を受け、`post_message` はその発言をスレッドに結び (行はスレッドの位置から yugao が入れ、`path`・`line` と一緒は断る)、`list_messages` はそのスレッドの発言だけを返す (MUST)。agent が名指せるのは、下書きを置けるスレッドと同じ決まりで届くスレッド (ローカルのスレッドは、見えるコメントか人の会話の発言があるもの) だけで、ほかは無いスレッドと同じ答えにし、`thread` を付けない `list_messages` でも届かないスレッドに結んだ発言は出さずに数だけを返す。道具の数は変えない。
根拠: review-layout の design-thread.md 2・5 章・design-local.md 4 章 (#248)

#### Scenario: スレッドで答える
- **WHEN** agent が `post_message` を `thread` と本文で呼び、続けて `list_messages` を同じ `thread` で呼ぶ
- **THEN** 返る発言はそのスレッドのものだけで、書いた発言の `thread` がその id、`path`・`line` がスレッドの位置

#### Scenario: 渡していないスレッド
- **WHEN** agent が人の渡していない GitHub のスレッドの id で `list_messages` を呼ぶ
- **THEN** 無いスレッドの id と同じエラーが返り、そのスレッドの発言は返らない

#### Scenario: 絞らない読みでも届かないスレッドの発言を出さない
- **WHEN** 人が渡していない GitHub のスレッドに結んだ発言があり、agent が `thread` を付けずに `list_messages` を呼ぶ
- **THEN** その発言の本文と行は返らず、`hidden` にその数が入る

#### Scenario: CLI と MCP が同じ形
- **WHEN** 同じスレッドについて `yugao agent messages --thread <id> --json` と `list_messages` の `thread` を呼ぶ
- **THEN** 2 つの出力は同じ JSON の形と値になる

### Requirement: 対応案を置く
`draft_reply` (CLI の `yugao thread draft-reply <thread> --plan-file P`) は `plan` (1 バイト〜16 KiB) を受け、スレッドの対応案 (直し方の方針、GitHub に送らない) を置くか、受け入れ待ちの自分の対応案を書き直す (MUST)。`body` と `plan` のどちらかが要り、両方なら 1 つのトランザクションで置く。返信の下書きを置けないスレッドでも対応案は置ける。人が受け入れた対応案は書き換えられない。`list_drafts`・`list_threads` は対応案を種類 `plan` で、版の番号と一緒に返す。
根拠: review-layout の design-thread.md 4 章 (#248)

#### Scenario: 返信案と対応案を一度に
- **WHEN** agent が GitHub のスレッドに `body` と `plan` を付けて `draft_reply` を呼び、`list_drafts` を呼ぶ
- **THEN** そのスレッドの `thread_reply` と `plan` の 2 つの受け入れ待ちの案が返る

#### Scenario: 受け入れた対応案
- **WHEN** 人が受け入れた対応案のスレッドに、agent が `plan` を付けて `draft_reply` を呼ぶ
- **THEN** 「受け入れた案は書き換えられません」で断り、文は変わらない

#### Scenario: どちらも無い
- **WHEN** agent が `body` も `plan` も付けずに `draft_reply` を呼ぶ
- **THEN** 引数のエラーで断り、何も書かない

### Requirement: 会話だけのローカルのスレッドを読める
`list_threads` (CLI の `yugao thread list`) は、コメントが無く会話の発言だけのローカルのスレッドも出し、各スレッドの agent に見える発言の数を `messages` (0 なら出さない) に入れる (MUST)。
根拠: review-layout の design-local.md 4 章 (2026-12-21 の見直し)

#### Scenario: 会話だけのローカルのスレッド
- **WHEN** 人が PR を出す前の自分の変更で行に `c` で書き、agent が `list_threads` を呼ぶ
- **THEN** そのスレッドがコメント 0・`messages: 1` で出て、`list_messages` の `thread` でその発言を読める

## MODIFIED Requirements

### Requirement: 会話の発言を待つ
`list_messages` (と `yugao agent messages`) は `wait_sec` (CLI は `--wait`、0〜600) が 0 より大きいとき、`after` (省けば呼んだ時点の最後、`"start"` は頭) より後に、ユーザー (`user:*`) の `say`・`request` か、人が対応案を受け入れた・直して受け入れた記録 (`proposal_kind` が `plan`) が来るまで待たなければならない (MUST)。来たら `status: "said"`・その後の発言・次の `cursor`、時間切れは `status: "timeout"`・`messages: []`・進めない `cursor` (空なら `start`) を返す。範囲の外・無い `after` は引数のエラー。待つ数は `wait_for_review` と同じ枠 (4 つ)。
根拠: Issue #241 (agent-watch の design-wait.md 2 章)、review-layout の design-local.md 4 章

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

#### Scenario: 対応案の受け入れで起きる
- **WHEN** agent が `list_messages` を `wait_sec: 60` で待っている間に、人がローカルのスレッドの対応案を `a` で受け入れる
- **THEN** 待ちが `status: "said"` で返り、`messages` に `thread` と `proposal_kind: "plan"` の付いた受け入れの記録が入る

#### Scenario: 対応案を捨てても起きない
- **WHEN** agent が `list_messages` を `wait_sec: 2` で待っている間に、人が対応案を `x` で捨てる
- **THEN** 待ちは `timeout` で返る
