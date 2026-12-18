## MODIFIED Requirements

### Requirement: MCP に承認と送り出しの道具を出さない
`yugao mcp` は、承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具を出さない (MUST)。GitHub に問い合わせるのは `sync_reviews`・`start_review` の `pr`・`get_status` と `list_events` の `reviews` の読みだけで、どの道具も GitHub に書かない。`propose_reviewers`・`propose_review` の案も承認まで届かない。`get_approval`・`list_approvals` は読むだけ、`open_approval_page` は画面を開くだけで、承認・却下・編集の道具はない。`list_approvals` はサーバーのリポジトリ (`repo` を渡せばそのリポジトリ) だけ。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、hub-feed)

#### Scenario: どの道具を呼んでも GitHub に書かない
- **WHEN** エージェントが `propose_reviewers` と `propose_review` と `get_approval` と `list_approvals` と `open_approval_page` と `reviews: true` の `get_status` と `reviews: true` の `list_events` を含むすべての道具を呼び、ユーザーは確認の画面で承認しない
- **THEN** 偽の GitHub に mutation は届かない

#### Scenario: 承認待ちの一覧にほかのリポジトリが出ない
- **WHEN** `acme/api` と `acme/web` を登録し、両方に承認待ちがある状態で、`acme/api` の中で起動した MCP サーバーの `list_approvals` を `repo` なしで呼ぶ
- **THEN** `approvals` と `repos` は `acme/api` のものだけで、出力のどこにも `acme/web` が出ない


### Requirement: 出来事を読む道具
`list_events` は、サーバーが扱うリポジトリ (`[mcp] repos` では許したもの、`repo` を渡せばその 1 つ) の store の出来事を、`yugao events` と同じ行の形とカーソルで返す (MUST)。`since` を省けば「今」からで、`wait_sec` が 0 なら今のカーソルだけを返す。`wait_sec` (0〜600) が 0 より大きければ、出来事が 1 つ来るまでその秒数まで待つ。1 回で返すのは `limit` (1〜500、既定 200) 行と 512 KiB までで、残りがあれば `more: true`。store に書かず、書き込みの回数に数えない。GitHub の新着は `reviews: true` のときだけ返す。
根拠: Issue #197 (external-tools の design.md 4 章)・#215

#### Scenario: カーソルの続きを読む
- **WHEN** agent が `list_events` を `since` なしで呼び、返った `cursor` を残し、そのあと人が TUI でスレッドを 2 つ渡してから、残した `cursor` で呼ぶ
- **THEN** `kind: "thread_handed"`・`count: 2` の 1 行だけが返り、スレッドの本文は含まれない

#### Scenario: 頼みごとを待つ
- **WHEN** agent が `list_events` を `wait_sec: 300` で呼び、その 10 秒後に人が `@r` で頼む
- **THEN** 2 秒以内に `kind: "agent_request"` の行が返り、`request` の id と種類と対象の数があり、一言は含まれない

#### Scenario: 範囲の外を断る
- **WHEN** `wait_sec: 601`・`limit: 0`・形の違う `since` (`../x`、8 KiB を超えるもの) のどれかで呼ぶ
- **THEN** 引数のエラーで、store を読まない
