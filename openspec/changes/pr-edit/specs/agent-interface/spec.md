## ADDED Requirements

### Requirement: PR を出した後の題と本文は案として置く
MCP の `update_description` と CLI の `review describe` は、PR を出した後の自分の変更では、GitHub に何も送らずに題と本文の書き換えの案を置く (MUST)。渡した欄だけを案に入れ、渡さない欄は GitHub のままにする。`discard: true` (CLI は `--discard`) で案を消す。案には書き手 (`agent:mcp:<名前>`・`agent:cli`・`user:tui`) を store の列で持ち、本文の中の文からは決めない。ユーザーが書いた案はエージェントが置き換えも消しもできない。ほかの人の PR・閉じた変更・まだ題と本文を取り込んでいない PR・書き換えを送っている間は断る。題と本文に端末の制御文字や向きを変える文字があれば断る。どちらの入り口にも、案を承認する口はない。
根拠: 実装で書く (pr-edit の design.md 3 章、design-ui.md 5・6 章)

#### Scenario: CLI で末尾に 1 行足す
- **WHEN** PR を出した後の自分の変更で、`yugao review show --json` の `pr.body` の末尾に 1 行足したものを `yugao review describe --body-file -` に渡す
- **THEN** 終了コード 0 で、偽の GitHub には何も届かず、`yugao approval show --json` の `edit_pr` の画面の `sends[0].author` が `agent:cli`、`author_kind` が `agent` になる

#### Scenario: ほかの人の PR では断る
- **WHEN** ほかの人の PR の変更で `yugao review describe --body x` を動かす
- **THEN** 終了コードが 0 でなく、案は置かれない

#### Scenario: ユーザーの案は置き換えられない
- **WHEN** ユーザーが TUI の書き換えの画面で `e` で案を直したあと、エージェントが `update_description` に別の本文を渡す
- **THEN** 断られ、案はユーザーのままになる

### Requirement: エージェントが PR の今の題と本文を読む
`get_review` と `review show --json` の `pr` は、取り込んだ PR の題と本文を、自分の変更でも `title`・`body`・`external: true`・取り込んだ時刻 `read_at` で出し、切ったときは `body_truncated: true` を付ける (MUST)。自分の変更の `body` は yugao の印と末尾の空白を除いた形で出し、印の数を `markers` に出す。置いた案は `pr_edit` に、渡した欄・書き手・案を作った後に GitHub で変わったか (`stale`) とともに出す。
根拠: 実装で書く (pr-edit の design.md 3.3)

#### Scenario: 取り込んだ本文を読む
- **WHEN** PR を出した後の自分の変更を取り込み、`get_review` を呼ぶ
- **THEN** `pr.body` が偽の GitHub の本文から yugao の印を除いたもので、`pr.markers` が 1、`pr.external` が真
