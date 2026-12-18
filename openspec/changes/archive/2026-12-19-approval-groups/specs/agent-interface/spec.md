## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は、Scenario「道具の名前」に並べた 29 の道具を出し、`[mcp] repos` があれば `list_repos` を足す (MUST)。承認・送り出し・GitHub への書き込みをする道具は出さない。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、tui-redesign、external-tools、change-refs、tui-open、approval-groups)

#### Scenario: 道具の名前
- **WHEN** `[mcp]` の無い設定で MCP のクライアントが `tools/list` を呼ぶ
- **THEN** `start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`open_approval_page`・`propose_review` の 18 と、「会話・下書き・頼みごと・openspec の道具」の 7 つと、出来事を読む `list_events` と、変更に参照を付ける `set_change_refs` と、TUI に開く先を届ける `open_in_tui` と、承認待ちの画面を組にする `group_approvals` の 29 がちょうど返る

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 29 の道具 (`repos` があれば 30) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch`・`accept`・`discard` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を開くだけの `open_approval_page` と、画面を組にして理由を付けるだけ (承認しない) の `group_approvals` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 29 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する
