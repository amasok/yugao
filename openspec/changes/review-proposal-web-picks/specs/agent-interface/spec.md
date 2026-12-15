## ADDED Requirements

### Requirement: レビューの種類の案を置く道具
MCP の `propose_review` (`change`・`event`・`send_mode`・`reason`・`discard`) と CLI の `yugao review propose` は、ほかの人の PR の変更に、レビューの種類 (`COMMENT`・`APPROVE`・`REQUEST_CHANGES`) と送り方 (`submit`・`pending`) の案と理由を、渡したものだけで丸ごと置き換えて置き、同じ形の JSON (`change_id`・`proposal`) を返す (MUST)。`discard: true` (`--discard`) で案を消す。案の書き手は入り口が決め、案は置いたときの head に結ぶ。GitHub に問い合わせず、何も送らない。書き込みの回数の上限に数える。
根拠: 実装で書く (review-proposal-web-picks の design.md 3・7 章)

#### Scenario: 案を置いても何も届かない
- **WHEN** エージェントがほかの人の PR の変更に `propose_review` で `event: "REQUEST_CHANGES"`・`send_mode: "pending"` を置く
- **THEN** 偽の GitHub に問い合わせも mutation も届かず、結果の `proposal.proposed_by` が `agent:mcp:<クライアントの名前>` になる

#### Scenario: 自分の PR では断る
- **WHEN** 自分の PR の変更に `propose_review` で `event: "COMMENT"` を置く
- **THEN** 断られ、案は置かれない

#### Scenario: CLI と MCP で同じ形
- **WHEN** 同じ変更に `yugao review propose pr:42 --event COMMENT --json` と MCP の `propose_review` で同じ案を置く
- **THEN** 2 つの出力は `proposed_by`・`proposed_at` のほかは同じキーと同じ値を持つ

### Requirement: レビューの種類の案を置けないとき
`propose_review` と `yugao review propose` は、種類と送り方がどちらも無い・表の外の値・理由が 1,024 バイトを超える・`discard` とほかの引数が一緒・自分の PR の変更・閉じた変更のどれかなら断って何も書かない (MUST)。人の書き手 (`user:tui`・`user:web`) は案を置けない。
根拠: 実装で書く (review-proposal-web-picks の design.md 2・3 章)

#### Scenario: 理由が長すぎる
- **WHEN** 1,025 バイトの `reason` で `propose_review` を呼ぶ
- **THEN** 入力のエラーで断られ、前の案は変わらない

#### Scenario: 人の書き手
- **WHEN** 書き手 `user:tui` で案を置く use case を呼ぶ
- **THEN** 断られ、案は置かれない

## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` は stdio の MCP サーバーとして、`start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`propose_review` の 17 の道具を出す (MUST)。出さない道具は「MCP に承認と送り出しの道具を出さない」に書く。
根拠: 実装で書く (ADR 0104・0108、各 design: 第 1・2 段階・status-json・request-reviewers・approval-show・approval-list・本変更)

#### Scenario: 道具の一覧に承認がない
- **WHEN** MCP のクライアントが `tools/list` を呼ぶ
- **THEN** 17 の道具だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** `list_repos` の無い道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

### Requirement: MCP に承認と送り出しの道具を出さない
`yugao mcp` は、承認・送り出し・解決・開き直し・エージェントに渡す・取り戻す・送るものの選び・merge・早送りの道具を出さない (MUST)。GitHub に問い合わせるのは `sync_reviews`・`start_review` の `pr`・`get_status` の `reviews` の読む問い合わせだけで、どの道具も GitHub に書かない。`propose_reviewers`・`propose_review` の案も、人が承認するまで GitHub に届かない。`get_approval` と `list_approvals` は読むだけで、その出力を承認・却下・編集に使う道具はない。`list_approvals` はサーバーのリポジトリだけ。
根拠: 実装で書く (ADR 0104・0108、各 design: request-reviewers・approval-show・status-reviews・approval-list・本変更)

#### Scenario: どの道具を呼んでも GitHub に書かない
- **WHEN** エージェントが `propose_reviewers` と `propose_review` と `get_approval` と `list_approvals` と `reviews: true` の `get_status` を含む 17 のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation は届かない

#### Scenario: 承認待ちの一覧にほかのリポジトリが出ない
- **WHEN** `acme/api` と `acme/web` を登録し、両方に承認待ちがある状態で、`acme/api` の中で起動した MCP サーバーの `list_approvals` を呼ぶ
- **THEN** `approvals` と `repos` は `acme/api` のものだけで、出力のどこにも `acme/web` が出ない
