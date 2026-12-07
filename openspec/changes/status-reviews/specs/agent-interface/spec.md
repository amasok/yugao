## MODIFIED Requirements

### Requirement: 状態の道具はそのリポジトリだけを読む
MCP の `get_status` は引数 `reviews` (真偽、省くと偽) だけを持ち、その MCP サーバーを起動したリポジトリの store だけを読むだけの開き方で読み、CLI の `yugao status --json` (`reviews` が真なら `--reviews` つき) と同じ形 (`schema_version` つき、`mode` は `repo`) を返す (MUST)。横断の画面で登録したほかのリポジトリ (`folders.toml`) の名前・変更・状態・PR は返さない。何も store に書かず (`reviews` なしでは state のファイルも書かない)、書き込みの回数の上限に数えない。`reviews` のときの読み方は「状態の道具で頼まれたレビューを読む」に書く。
根拠: 実装で書く (status-json の design 6a 章、status-reviews の design.md 1 章)

#### Scenario: CLI と同じ形
- **WHEN** 同じリポジトリで、MCP の `get_status` と `yugao status --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持ち、`mode` は `repo`

#### Scenario: ほかのリポジトリを見せない
- **WHEN** `folders.toml` でそのリポジトリの親のフォルダに別のリポジトリ `web` を登録した状態で、`get_status` を `reviews: true` で呼ぶ
- **THEN** 結果の `repos` と `reviews.prs` は MCP サーバーのリポジトリのものだけで、出力のどこにも `web` の名前や変更や PR が出ない

#### Scenario: 何も書かない
- **WHEN** 起動した MCP サーバーで `get_status` を `reviews` を付けずに 700 回呼ぶ
- **THEN** どれも書き込みの回数の上限に当たらずに返り、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身は変わらず、偽の GitHub には何も届かない

### Requirement: MCP に承認と送り出しの道具を出さない
`yugao mcp` は、承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具を出さない (MUST)。GitHub に問い合わせるのは `sync_reviews`・`start_review` の `pr`・`get_status` の `reviews` の読む問い合わせだけで、どの道具も GitHub に書かない。`propose_reviewers` で置いた案も、ユーザーが確認の画面で承認するまで GitHub に届かない。`get_approval` は承認の中身を読むだけで、その出力を承認・却下・編集に使う道具はない。
根拠: 実装で書く (ADR 0104・0108、request-reviewers の design 7 章、approval-show の design 6 章、status-reviews の design.md 6 章)

#### Scenario: どの道具を呼んでも GitHub に書かない
- **WHEN** エージェントが `propose_reviewers` と `get_approval` と `reviews: true` の `get_status` を含む 15 のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation は届かない

## ADDED Requirements

### Requirement: 状態の道具で頼まれたレビューを読む
`get_status` は `reviews` が真のとき、そのリポジトリの登録の `owner/name` (#50 の照らし合わせと同じ) だけを GitHub に query で読み、登録がなければ問い合わせずに `reviews.state` を `unavailable` にする (MUST)。題と login には `external: true` を付ける。実際に問い合わせたときだけ、エージェントの GitHub の読み (1 時間に 30 回、`sync_reviews` と `start_review` の `pr` と分け合う) に数え、CLI と同じ 60 秒の間隔のファイルにも従う。行から承認・レビューを始める道具は足さない。
根拠: 実装で書く (status-reviews の design.md 2・3.3・7 章)

#### Scenario: 頼まれたレビューを読む
- **WHEN** 登録したリポジトリの MCP サーバーで `get_status` を `reviews: true` で呼ぶ
- **THEN** `reviews.state` が `ok`・`external` が `true` で、偽の GitHub には query だけが届き、`agent-sync.json` の数が 1 増える

#### Scenario: 登録のないリポジトリの読み
- **WHEN** 登録していないリポジトリの MCP サーバーで `get_status` を `reviews: true` で呼ぶ
- **THEN** `reviews.state` が `unavailable` で、偽の GitHub には何も届かず、`agent-sync.json` の数は変わらない
