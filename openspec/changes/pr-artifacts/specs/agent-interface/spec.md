## ADDED Requirements

### Requirement: エージェントに見せる artifact はユーザーが渡したものだけ
`list_artifacts`・`get_artifact` (CLI の `yugao artifact list`・`show`) は、ほかの人が書いたか最後に直した artifact のうち、ユーザーが TUI で渡し、渡したときから名前・種類・本文が変わっていないものだけを出す (MUST)。渡していないものは名前も本文も出さずに数だけを出し、渡した後に変わったものは番号とそのことだけを出す。viewer が作って、ほかの人が直していない artifact (直した人が分からないものを除く) は、渡さなくても出す。渡す口を CLI・MCP に作らない (MUST NOT)。
根拠: Issue #387 (pr-artifacts の design.md 5 章)

#### Scenario: 渡していない artifact
- **WHEN** ほかの人の artifact が 1 つある PR を取り込み、渡さないまま agent が `list_artifacts` を呼ぶ
- **THEN** その名前も本文も出ず、`not_handed` が 1 になる

#### Scenario: 渡した後に書き換えられた
- **WHEN** ユーザーが渡したあと、GitHub でその artifact の本文が変わり、取り込んでから agent が `get_artifact` を呼ぶ
- **THEN** 新しい本文は出ず、渡した後に変わったことだけが出る

#### Scenario: 自分の artifact をほかの人が直した
- **WHEN** viewer が作り、ほかの人が最後に直した artifact を取り込み、agent が `list_artifacts` を呼ぶ
- **THEN** 渡すまで出ない

### Requirement: artifact を読む道具の出し方
artifact を読む道具は、出す artifact にどれも `external: true` を付け、HTML もソースの文字として出し、切った本文には `body_truncated: true` を、写しが GitHub の本文と違うときは `body_exact: false` を付ける (MUST)。道具は MCP の組 `artifact` に入れ、既定の組に入れない。`get_review` の `pr` には、1 件以上あるときだけ数 (`count`・`not_handed`) を出す。
根拠: Issue #387 (pr-artifacts の design.md 5 章)

#### Scenario: 切った本文
- **WHEN** 本文が 65,536 バイトを超える自分の artifact を取り込み、agent が `get_artifact` を呼ぶ
- **THEN** `external`・`body_truncated` が真で、`body_exact` が偽

#### Scenario: artifacts の無い PR の get_review
- **WHEN** artifacts の無い PR の変更で `get_review` を呼ぶ
- **THEN** `pr` に `artifacts` の欄は無い

### Requirement: エージェントは artifact を付ける案を置く
`propose_artifact` (CLI の `yugao artifact propose`) は、PR を出した後の自分の変更に、名前と Markdown の本文の案を置くか置き換え、`withdraw` で取り下げる (MUST)。GitHub には書かない。名前は文字・数字・空白・`.`・`-`・`_` で、初めと終わりが文字か数字、数字だけでなく、200 バイトまで。本文は空でない UTF-8 で 65,536 バイトまで、端末に出せない文字を含まない。1 つの変更に 10 までで、大文字と小文字・正規化・空白をそろえると同じになる名前の案は 1 つだけ。ユーザーが書いたか直した案は、置き換えも取り下げもできない。承認する道具・送る道具は持たない (MUST NOT)。
根拠: Issue #387 (pr-artifacts の design-write.md 2・3 章)

#### Scenario: 案を置く
- **WHEN** agent が PR を出した後の自分の変更に `propose_artifact` を呼ぶ
- **THEN** 案が置かれ、偽の GitHub には何も届かず、返る `next_action` はユーザーの承認待ち

#### Scenario: ユーザーの案は置き換えられない
- **WHEN** ユーザーが TUI で直した案と同じ名前で、agent が `propose_artifact` を呼ぶ
- **THEN** 断られ、案はユーザーのままになる

#### Scenario: ほかの人の PR
- **WHEN** ほかの人の PR の変更に `propose_artifact` を呼ぶ
- **THEN** 断られ、案は置かれない

## MODIFIED Requirements

### Requirement: MCP の道具の一覧
`yugao mcp` が出しうる道具は、Scenario「道具の名前」に並べた 31 と、`[mcp] repos` があるときの `list_repos` の 32 (MUST)。どれを出すかは組で決める (「道具を組に分けて出す」)。承認・送り出し・GitHub への書き込みをする道具は出さない。
根拠: 実装で書く (ADR 0104・0108・0115、各段の design、tui-redesign、external-tools、change-refs、tui-open、approval-groups)、Issue #240 (mcp-tool-groups)、Issue #387 (pr-artifacts の design.md 5 章)

#### Scenario: 道具の名前
- **WHEN** `[mcp]` の無い設定で、`yugao mcp --tools all` の `tools/list` を呼ぶ
- **THEN** `start_review`・`get_review`・`list_threads`・`get_diff`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`draft_reply`・`sync_reviews`・`get_status`・`propose_reviewers`・`get_approval`・`list_approvals`・`propose_review` の 17 と、「会話・下書き・頼みごと・openspec の道具」の 7 つと、出来事を読む `list_events` と、変更に参照を付ける `set_change_refs` と、TUI (`web: true` ではブラウザ) に開く先を届ける `open_in_tui` と、承認待ちの画面を組にする `group_approvals` と、artifact を読む `list_artifacts`・`get_artifact` と、付ける案を置くだけの `propose_artifact` の 31 がちょうど返り、`open_approval_page` は無い

#### Scenario: 道具の一覧に承認がない
- **WHEN** `yugao mcp --tools all` のクライアントが `tools/list` を呼ぶ
- **THEN** 31 の道具 (`repos` があれば 32) だけが返り、名前に `approve`・`publish`・`resolve`・`hand_off`・`merge`・`pick`・`send`・`push`・`fetch`・`accept`・`discard` を含むものはなく、`sync` を含むのは `sync_reviews` だけ、`approval` を含むのは読むだけの `get_approval` と `list_approvals` と、画面を組にして理由を付けるだけ (承認しない) の `group_approvals` だけ

#### Scenario: repos が空なら今のまま
- **WHEN** `config.toml` に `[mcp]` が無い状態で、リポジトリの中で起動した MCP サーバーの `tools/list` を呼ぶ
- **THEN** 既定の組の 25 の道具が返り、どの道具の入力の schema にも `repo` が無く、`repo` を渡すと引数のエラーで何も読まない

#### Scenario: 消した道具
- **WHEN** `yugao mcp --tools all` で `tools/list` を呼ぶ
- **THEN** `open_approval_page` は無い (呼んだときは「消した道具の呼び出しを案内する」)

#### Scenario: PR を出してと頼まれたエージェント
- **WHEN** ユーザーの番の `open` の変更について `get_review` を呼ぶ
- **THEN** `next_action` が第 1 段階の design 6 章の表の「open・user」の文 (`wait_for_review` で待つ、push も PR の作成もしない) を返し、偽の GitHub には何も届かない

#### Scenario: GitHub に返信してと頼まれたエージェント
- **WHEN** エージェントの番の `published` の変更で、すべての道具を呼ぶ
- **THEN** 偽の GitHub には何も届かず、`next_action` は `draft_reply` で下書きして `request_review` を呼ぶよう案内する

### Requirement: 道具を組に分けて出す
`yugao mcp` の道具は、どれもちょうど 1 つの組 (`core`・`review`・`approval`・`request`・`conversation`・`watch`・`openspec`・`artifact`。中身は Scenario「組の中身」) に入る (MUST)。既定で出すのは `core`・`review`・`approval`・`request`・`conversation` で、`watch`・`openspec`・`artifact` は設定したときだけ出す。`list_repos` は `[mcp] repos` があれば、どの組を選んでも出す。prompt (`ask_review`) は組に関係なくいつも出す。
根拠: Issue #240 (mcp-tool-groups の design.md 1 章)、Issue #387 (pr-artifacts の design.md 5 章)

#### Scenario: 組の中身
- **WHEN** `yugao mcp --tools <組>` で、組ごとに `[mcp] repos` が 1 件ある状態の `tools/list` を呼ぶ
- **THEN** `core` は `start_review`・`get_review`・`get_diff`・`list_threads`・`add_comment`・`reply`・`mark_addressed`・`request_review`・`wait_for_review`・`update_description`・`sync_reviews`・`set_change_refs`・`list_repos`、`review` は `propose_review`・`propose_reviewers`・`list_drafts`・`draft_reply`、`approval` は `list_approvals`・`get_approval`・`group_approvals`・`open_in_tui`、`request` は `wait_for_request`・`take_request`・`finish_request`、`conversation` は `post_message`・`list_messages`、`watch` は `list_events`・`get_status` (と `list_repos`)、`openspec` は `get_openspec` (と `list_repos`)、`artifact` は `list_artifacts`・`get_artifact`・`propose_artifact` (と `list_repos`) が返る

#### Scenario: 既定の道具
- **WHEN** `--tools` も `[mcp] tools` も無く、`[mcp] repos` が 1 件ある状態で `tools/list` を呼ぶ
- **THEN** 26 の道具が返り、`get_status`・`list_events`・`get_openspec`・`list_artifacts`・`get_artifact`・`propose_artifact` は無く、`prompts/list` には `ask_review` がある

#### Scenario: すべての組
- **WHEN** `yugao mcp --tools all` で `[mcp] repos` が 1 件ある状態で `tools/list` を呼ぶ
- **THEN** 32 の道具が返る

#### Scenario: 組に入れ忘れた道具
- **WHEN** 新しい道具を登録し、組の表に足さない
- **THEN** テストが失敗する
