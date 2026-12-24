## MODIFIED Requirements

### Requirement: 人だけの操作を agent の道具に出さない
MCP サーバーと CLI は、提案を受け入れる・捨てる・取り下げた案を戻す・頼みごとを作る・スレッドを見た印を付ける・会話を既読にする・ローカルのメモにする・送る前の確認の承認・push を出さない (MUST)。agent ができるのは、提案を置く・会話に書く・頼みごとを受け取って終える・受け取った頼みごとを戻す (`finish_request` の `release`)・自分の提案を取り下げる (`finish_request` の `withdraw` と、見直しの中の `draft_reply` の `discard`) だけにし、`app` のエージェントの面 (`AgentReview`・`AgentQuery`・`AgentSync`) のメソッドの一覧で固定する。
根拠: 実装で書く (design.md 6 章・7.3)、Issue #242・#246 (agent-watch の design-wait.md 4 章・design-status.md 11.5)、#316 (withdraw-proposals の design.md 1 章)

#### Scenario: 道具の一覧
- **WHEN** MCP の `tools/list` を読む
- **THEN** 受け入れ・捨てる・取り下げた案を戻す・頼む・見た印・既読・承認・push の道具は無い

## ADDED Requirements

### Requirement: 前の版の行の案を取り下げる引数
`draft_reply` の `discard: true` と CLI の `yugao thread draft-reply <thread> --discard` は、`thread`・`reason`・`request` を必須で受け、行のコメントの案を 1 件取り下げて `{thread: Thread}` を返す (MUST)。本文・対応案・位置・書き換え案とは一緒に受けず、`discard` の無い `reason` も断る。取り下げた案の文と理由は、エージェントのどの道具の出力にも出さない。
根拠: 実装で書く (withdraw-proposals の design.md 7.1・7.2、#316)

#### Scenario: 取り下げる
- **WHEN** 更新された PR の見直しを受け取ったエージェントが、前の版に自分が書いた行の案に `draft_reply` を `discard: true`・`reason`・`request` を付けて呼ぶ
- **THEN** 結果の `reply_draft` は `null` で、続けて呼んだ `list_drafts` にその案は無い

#### Scenario: 本文と一緒に渡す
- **WHEN** `draft_reply` に `discard: true` と `body` を一緒に渡す
- **THEN** 一緒に渡せないと断り、案は変わらない

### Requirement: 受け取った見直しに古い案を添える
`take_request` と `yugao agent take --json` は、レビューの頼みごとで、受け取った書き手が今取り下げられる案があるとき、そのスレッドの id と場所を `old_drafts` に 100 件まで入れ、確かめて要らないものだけ取り下げるよう促す文を添える (MUST)。無いときはどちらの欄も出さない。取り下げるときは条件をもう一度確かめる。
根拠: 実装で書く (withdraw-proposals の design.md 7.3、#316)

#### Scenario: 見直しを受け取る
- **WHEN** 前の版に自分が書いた受け入れ待ちの行の案が 2 件、別のエージェントの案が 1 件ある PR で、更新を取り込んだあとのレビューの頼みごとを `take_request` で受け取る
- **THEN** `old_drafts` に自分の 2 件だけが入る

#### Scenario: 初めてのレビュー
- **WHEN** 案の無い PR のレビューの頼みごとを受け取る
- **THEN** 結果に `old_drafts` の欄は無い
