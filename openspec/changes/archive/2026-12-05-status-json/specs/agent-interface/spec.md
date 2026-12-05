## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は stdio の MCP サーバーとして、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status` の 13 の道具を出す (MUST)。承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具は出さない。GitHub に問い合わせるのは `sync_reviews` の読む問い合わせだけで、どの道具も GitHub に書かない。
根拠: 実装で書く (ADR 0104・0108、第 1 段階の design 6 章、第 2 段階の design 7.1、status-json の design 6a 章)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 13 の道具だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch` を含むものはなく、`sync` を含むのは `sync_reviews` だけ

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

## ADDED Requirements

### Requirement: 状態の道具はそのリポジトリだけを読む
MCP の `get_status` は引数を持たず、その MCP サーバーを起動したリポジトリの store だけを読むだけの開き方で読み、CLI の `yugao status --json` と同じ形 (`schema_version` つき、`mode` は `repo`) を返す (MUST)。横断の画面で登録したほかのリポジトリ (`folders.toml`) は読まず、その名前・変更・状態を返さない。何も書かず、書き込みの回数の上限に数えない。
根拠: 実装で書く (status-json の design 6a 章)

#### Scenario: CLI と同じ形
- **WHEN** 同じリポジトリで、MCP の `get_status` と `yugao status --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持ち、`mode` は `repo`

#### Scenario: ほかのリポジトリを見せない
- **WHEN** `folders.toml` でそのリポジトリの親のフォルダに別のリポジトリ `web` を登録した状態で、`get_status` を呼ぶ
- **THEN** 結果の `repos` は MCP サーバーのリポジトリ 1 つだけで、出力のどこにも `web` の名前や変更が出ない

#### Scenario: 何も書かない
- **WHEN** 起動した MCP サーバーで `get_status` を 700 回呼ぶ
- **THEN** どれも書き込みの回数の上限に当たらずに返り、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身は変わらず、偽の GitHub には何も届かない
