## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は、Scenario「28 の道具の名前」に並べた 28 の道具を出し、`[mcp] repos` があれば `list_repos` を足す (MUST)。承認・送り出し・GitHub への書き込みをする道具は出さない。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、tui-redesign、external-tools、change-refs、tui-open)

#### Scenario: 28 の道具の名前
- **WHEN** `[mcp]` の無い設定で MCP のクライアントが `tools/list` を呼ぶ
- **THEN** `start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`open_approval_page`・`propose_review` の 18 と、「会話・下書き・頼みごと・openspec の道具」の 7 つと、出来事を読む `list_events` と、変更に参照を付ける `set_change_refs` と、TUI に開く先を届ける `open_in_tui` の 28 がちょうど返る

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 28 の道具 (`repos` があれば 29) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch`・`accept`・`discard` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を開くだけの `open_approval_page` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 28 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

## ADDED Requirements

### Requirement: TUI に開く先を届ける道具
MCP の `open_in_tui` (`name`・`target`・`approval`、`[mcp] repos` があれば `repo` も) は、名前で名指しした動いている `yugao tui` に、開く先 (`<owner/name>:<change>` か `<owner/name>#<番号>`) を届けるだけにする (MUST)。`name` は省けない。`target` の `owner/name` がサーバーのリポジトリ (`repo` を渡せば、許したそのリポジトリ) の登録の `scope` と違えば、どの TUI にもつながずに断る。届いた TUI は表示を移さず、人が `ctrl+g` で移る。届かないときも道具のエラーにせず `delivered: false` と `reason` を返す。承認・書き込み・送り出しをしない。
根拠: Issue #217 (質問者の追加、tui-open の design.md 0 章・4 章)

#### Scenario: 名前の TUI に届ける
- **WHEN** `prj-security` の TUI がダッシュボードを見ているときに、エージェントが `open_in_tui` を `name: "prj-security"`・`target: "acme/api:add-limiter"` で呼ぶ
- **THEN** TUI の表示は移らず、下の行の右に「↪ 開く先が届いた (agent): acme/api:add-limiter (ctrl+g)」が出て、結果は `delivered: true`・`state: "held"`

#### Scenario: 名前の TUI が無い
- **WHEN** 名前の無い TUI だけが動いているときに、`open_in_tui` を `name: "prj-security"` で呼ぶ
- **THEN** どの TUI にも届けず、結果は `delivered: false`・`reason: "not_running"`

#### Scenario: 扱ってよいリポジトリの外
- **WHEN** `acme/api` の中で起動した MCP サーバー (`[mcp]` なし) で、`open_in_tui` を `target: "acme/web#42"` で呼ぶ
- **THEN** どのソケットにもつながず、結果は `delivered: false`・`reason: "refused"`

#### Scenario: 承認まで届かない
- **WHEN** エージェントが `approval: true` で `open_in_tui` を呼び、人は `ctrl+g` を押さない
- **THEN** 確認の画面は開かず、store に承認も送り出しも書かれない
