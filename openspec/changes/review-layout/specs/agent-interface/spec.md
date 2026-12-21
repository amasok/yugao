## ADDED Requirements

### Requirement: スレッドの会話を書いて読む
MCP の `post_message`・`list_messages` と CLI の `yugao agent say`・`yugao agent messages` は、`thread` (`--thread`) を受け、`post_message` はその発言をスレッドに結び (行はスレッドの位置から yugao が入れ、`path`・`line` と一緒は断る)、`list_messages` はそのスレッドの発言だけを返す (MUST)。agent が名指せるのは、下書きを置けるスレッドと同じ決まりで届くスレッドだけで、ほかは無いスレッドと同じ答えにし、`thread` を付けない `list_messages` でも届かないスレッドに結んだ発言は出さずに数だけを返す。道具の数は変えない。
根拠: review-layout の design-thread.md 2・5 章 (#248)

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
