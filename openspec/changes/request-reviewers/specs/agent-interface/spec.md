## ADDED Requirements

### Requirement: レビュアーの案を置く道具
MCP の `propose_reviewers` (`change`・`reviewers`) と CLI の `yugao review reviewers [<change>] [--reviewer <名前>]... [--clear]` は、変更のレビュアーの案 (ユーザーのログイン名と `<org>/<slug>` のチーム) を丸ごと置き換え、`get_review` と同じ形の変更 (`proposed_reviewers` を含む) を返す (MUST)。名前の形が違う・16 件以上・チームの org がリポジトリの持ち主と違う・変更が `closed` のどれかなら全部断って何も書かない。GitHub に問い合わせず、何も送らない。案は、ユーザーが確認の画面で承認するまで GitHub に届かない。書き込みの回数の上限に数える。
根拠: 実装で書く (request-reviewers の design 7・8)

#### Scenario: 案を置いても何も届かない
- **WHEN** エージェントが `propose_reviewers` で `["octocat", "<owner>/core"]` を置く
- **THEN** 偽の GitHub に問い合わせも mutation も届かず、`get_review` の `proposed_reviewers` に 2 つが出る

#### Scenario: CLI と MCP で同じ形
- **WHEN** 同じ変更に CLI の `yugao review reviewers --reviewer octocat --json` と MCP の `propose_reviewers` で同じ案を置く
- **THEN** 2 つの出力は同じキーと同じ値を持つ

#### Scenario: 形の違う名前
- **WHEN** エージェントが `["octocat", "-bad\u001b[31m"]` を置く
- **THEN** 断られ、案は前のまま変わらない

## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は stdio の MCP サーバーとして、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers` の 14 の道具を出す (MUST)。承認・送り出し・merge などの道具は出さない。GitHub に問い合わせるのは `sync_reviews` の読む問い合わせだけで、どの道具も GitHub に書かない。
根拠: 実装で書く (ADR 0104・0108、request-reviewers の design 7 章)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 14 の道具だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch` を含むものはなく、`sync` を含むのは `sync_reviews` だけ

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する
