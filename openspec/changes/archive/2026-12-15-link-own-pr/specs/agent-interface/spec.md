## MODIFIED Requirements

### Requirement: 状態の道具で自分の PR とチームの分けを読み、作者で絞る
MCP の `get_status` は `reviews` が真のとき、CLI の `yugao status --json --reviews` と同じ形で `reviews.mine`・`viewer_teams`・`reviews.viewer_teams_known` を返し、引数 `author` (`@me` か login の形、省くと絞らない) で CLI の `--author` と同じに絞る (MUST)。GitHub の読みの回数と間隔は今のまま数え、絞り込みで変えない。形の違う `author` は引数のエラーにし、GitHub に問い合わせない。自分の PR からレビューを始める新しい道具は足さず、`start_review` の `pr` に番号を渡すと取り込みの案になる。
根拠: 実装で書く (cross-organize の design.md 6 章、link-own-pr の design.md 3 章)

#### Scenario: CLI と同じ自分の PR
- **WHEN** 登録したリポジトリで `get_status` を `reviews: true` で呼び、`yugao status --json --reviews` を動かす
- **THEN** 2 つの `reviews.mine` は同じキーと同じ値を持つ

#### Scenario: 形の違う作者
- **WHEN** `get_status` を `author: "x\u001b[2J"` で呼ぶ
- **THEN** 引数のエラーが返り、偽の GitHub に何も届かず、`agent-sync.json` の数は変わらない

## ADDED Requirements

### Requirement: 自分の PR の取り込みの案を作る
MCP の `start_review` に `pr` を渡し、その PR が viewer の作った、登録のリポジトリの、fork でない、開いた、1,000 コミット以下の PR で、手元に head のブランチがあるとき、yugao は自分の変更 (`open`) と未承認の取り込みの案 (PR の番号・node id・head・base・head の oid・作者・題・書き手) を作る (MUST)。同じ head の `open` の変更があれば、その変更に案を付ける。結び付きには署名せず、GitHub には書かず、refs を書かない。GitHub の読みはエージェントの読みとして数える。条件に合わないときは変更も案も作らずにわけを返す。CLI には同じ口を作らない。返す結果の `change.link_proposal` に案を、`next_action` に承認待ちを出す。
根拠: 実装で書く (link-own-pr の design.md 3 章、design-ui.md 4 章)

#### Scenario: 自分の PR の案
- **WHEN** viewer の PR #42 (head `fix-cache` が手元にある) の番号を `start_review` に渡す
- **THEN** `open` の変更ができ、`change.link_proposal.pr_number` が 42、偽の GitHub に mutation は届かず、手元の refs は増えない

#### Scenario: 手元にブランチが無い
- **WHEN** head のブランチが手元に無い viewer の PR の番号を `start_review` に渡す
- **THEN** 変更も案もできず、「手元に fix-cache のブランチがありません」で断る

#### Scenario: 同じ head の変更に付ける
- **WHEN** `fix-cache` の `open` の変更があるところで、head が `fix-cache` の viewer の PR の番号を `start_review` に渡す
- **THEN** 新しい変更はできず、その変更に案が付く

### Requirement: 取り込みの承認待ちの変更
未承認の取り込みの案がある変更では、手元の読み (`get_review`・`get_diff`・`list_threads`) と手元のコメント・返信・頼むは今の `open` の変更のまま使え、`sync_reviews` は「取り込みの承認待ち」で断って GitHub に問い合わせず回数にも数えず、PR を出す確認の画面は開かない (MUST)。
根拠: 実装で書く (link-own-pr の design.md 3.3)

#### Scenario: 承認の前の取り込み
- **WHEN** 案がある変更でエージェントが `sync_reviews` を呼ぶ
- **THEN** 「取り込みの承認待ちです」で断り、偽の GitHub に問い合わせは届かず、`agent-sync.json` の数は変わらない
