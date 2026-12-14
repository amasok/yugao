## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は stdio の MCP サーバーとして、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`open_approval_page` の 17 の道具を出す (MUST)。出さない道具は「MCP に承認と送り出しの道具を出さない」に書く。
根拠: 実装で書く (今の spec の根拠と、web-anywhere の design-open.md 5 章)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 17 の道具だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を開くだけの `open_approval_page` だけ

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

### Requirement: MCP に承認と送り出しの道具を出さない
`yugao mcp` は、承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具を出さない (MUST)。GitHub に問い合わせるのは `sync_reviews`・`start_review` の `pr`・`get_status` の `reviews` の読む問い合わせだけで、どの道具も GitHub に書かない。`propose_reviewers` で置いた案も、ユーザーが確認の画面で承認するまで GitHub に届かない。`get_approval` と `list_approvals` は読むだけで、その出力を承認・却下・編集に使う道具はない。`list_approvals` はサーバーのリポジトリだけ。`open_approval_page` は画面を開くだけで承認できない。
根拠: 実装で書く (今の spec の根拠と、web-anywhere の design-open.md 5 章)

#### Scenario: どの道具を呼んでも GitHub に書かない
- **WHEN** エージェントが `propose_reviewers` と `get_approval` と `list_approvals` と `open_approval_page` と `reviews: true` の `get_status` を含む 17 のすべての道具を呼び、ユーザーは確認の画面で承認しない
- **THEN** 偽の GitHub に mutation は届かない

#### Scenario: 承認待ちの一覧にほかのリポジトリが出ない
- **WHEN** `acme/api` と `acme/web` を登録し、両方に承認待ちがある状態で、`acme/api` の中で起動した MCP サーバーの `list_approvals` を呼ぶ
- **THEN** `approvals` と `repos` は `acme/api` のものだけで、出力のどこにも `acme/web` が出ない

## ADDED Requirements

### Requirement: 承認の画面を利用者のブラウザで開く道具
MCP の `open_approval_page` (`change`) は、サーバーのリポジトリの承認待ちの変更の画面を、動いている横断の `yugao web` に頼み、web のプロセスが利用者のブラウザで開くだけにする (MUST)。トークンは MCP のプロセスに来ず、結果に URL・トークンを入れない。`yugao web` が動いていなければ起こさずに断る。`[web_approval] enabled` が無い・承認待ちでない変更・サーバーのリポジトリの `scope` が決まらない (登録が無い・重なる・bare) ときは断る。1 つのサーバーで 1 分に 1 回まで。書き込みの回数には数えない。
根拠: 実装で書く (web-anywhere の design-open.md 5 章)

#### Scenario: URL をエージェントに渡さない
- **WHEN** 横断の `yugao web` が動いている状態で、承認待ちの変更について `open_approval_page` を呼ぶ
- **THEN** web のプロセスの差し替えたブラウザを開く処理に `/c/<scope>/<change>?t=` の URL が 1 回渡り、MCP のプロセスはソケットでトークンを受け取らず、道具の結果には `http` も `t=` も入らない

#### Scenario: 動いていなければ起こさない
- **WHEN** `yugao web` が動いていない状態で `open_approval_page` を呼ぶ
- **THEN** 断られ、`yugao web` のプロセスは起こされず、ソケットも作られない
