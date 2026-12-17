## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`open_approval_page`・`propose_review` の 18 と、「会話・下書き・頼みごと・openspec の道具」の 7 つと、出来事を読む `list_events` の、合わせて 26 の道具を出し、`[mcp] repos` があれば `list_repos` を足す (MUST)。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、tui-redesign、本変更)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 26 の道具 (`repos` があれば 27) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch`・`accept`・`discard` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を開くだけの `open_approval_page` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 26 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する


## ADDED Requirements

### Requirement: 出来事を読む道具
`list_events` は、サーバーが扱うリポジトリ (`[mcp] repos` では許したもの、`repo` を渡せばその 1 つ) の store の出来事を、`yugao events` と同じ行の形とカーソルで返す (MUST)。`since` を省けば「今」からで、`wait_sec` が 0 なら今のカーソルだけを返す。`wait_sec` (0〜600) が 0 より大きければ、出来事が 1 つ来るまでその秒数まで待つ。1 回で返すのは `limit` (1〜500、既定 200) 行と 512 KiB までで、残りがあれば `more: true`。store に書かず、書き込みの回数に数えない。GitHub の新着 (`review_requested`・`pr_opened`・`my_pr_activity`) は返さない。
根拠: Issue #197 (external-tools の design.md 4 章)

#### Scenario: カーソルの続きを読む
- **WHEN** agent が `list_events` を `since` なしで呼び、返った `cursor` を残し、そのあと人が TUI でスレッドを 2 つ渡してから、残した `cursor` で呼ぶ
- **THEN** `kind: "thread_handed"`・`count: 2` の 1 行だけが返り、スレッドの本文は含まれない

#### Scenario: 頼みごとを待つ
- **WHEN** agent が `list_events` を `wait_sec: 300` で呼び、その 10 秒後に人が `@r` で頼む
- **THEN** 2 秒以内に `kind: "agent_request"` の行が返り、`request` の id と種類と対象の数があり、一言は含まれない

#### Scenario: 範囲の外を断る
- **WHEN** `wait_sec: 601`・`limit: 0`・形の違う `since` (`../x`、8 KiB を超えるもの) のどれかで呼ぶ
- **THEN** 引数のエラーで、store を読まない
