## MODIFIED Requirements

### Requirement: 状態の道具はそのリポジトリだけを読む
MCP の `get_status` は引数 `reviews`・`planned`・`author` だけを持ち、その MCP サーバーを起動したリポジトリの store だけを読むだけの開き方で読み、同じ引数を付けた CLI の `yugao status --json` と同じ形 (`mode` は `repo`) を返す (MUST)。登録したほかのリポジトリ (`folders.toml`) の名前・変更・状態・PR は返さない。何も store に書かず (`reviews` なしでは state のファイルも書かない)、書き込みの回数の上限に数えない。
根拠: 実装で書く (status-json の design 6a 章、status-reviews の design.md 1 章、cross-organize の design.md 6 章)

#### Scenario: CLI と同じ形
- **WHEN** 同じリポジトリで、MCP の `get_status` と `yugao status --json` を呼ぶ
- **THEN** 2 つの出力は `read_at` のほかは同じキーと同じ値を持ち、`mode` は `repo`

#### Scenario: ほかのリポジトリを見せない
- **WHEN** `folders.toml` でそのリポジトリの親のフォルダに別のリポジトリ `web` を登録した状態で、`get_status` を `reviews: true` で呼ぶ
- **THEN** 結果の `repos` と `reviews.prs` と `reviews.mine` は MCP サーバーのリポジトリのものだけで、出力のどこにも `web` の名前や変更や PR が出ない

#### Scenario: 何も書かない
- **WHEN** 起動した MCP サーバーで `get_status` を `reviews` を付けずに 700 回呼ぶ
- **THEN** どれも書き込みの回数の上限に当たらずに返り、そのあいだ store の `data_version`・`user_version` と `yugao.db` の中身は変わらず、偽の GitHub には何も届かない

## ADDED Requirements

### Requirement: 状態の道具で自分の PR とチームの分けを読み、作者で絞る
MCP の `get_status` は `reviews` が真のとき、CLI の `yugao status --json --reviews` と同じ形で `reviews.mine`・`viewer_teams`・`reviews.viewer_teams_known` を返し、引数 `author` (`@me` か login の形、省くと絞らない) で CLI の `--author` と同じに絞る (MUST)。GitHub の読みの回数と間隔は今のまま数え、絞り込みで変えない。形の違う `author` は引数のエラーにし、GitHub に問い合わせない。自分の PR からレビューを始める道具は足さない。
根拠: 実装で書く (cross-organize の design.md 6 章)

#### Scenario: CLI と同じ自分の PR
- **WHEN** 登録したリポジトリで `get_status` を `reviews: true` で呼び、`yugao status --json --reviews` を動かす
- **THEN** 2 つの `reviews.mine` は同じキーと同じ値を持つ

#### Scenario: 形の違う作者
- **WHEN** `get_status` を `author: "x\u001b[2J"` で呼ぶ
- **THEN** 引数のエラーが返り、偽の GitHub に何も届かず、`agent-sync.json` の数は変わらない
