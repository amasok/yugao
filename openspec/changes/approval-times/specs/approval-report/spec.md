## ADDED Requirements

### Requirement: 一覧のレビューの件に、案と下書きの時刻を出す
`approval list --json` と `list_approvals` は、`review_pr` の件の `review` に、種類の案を最後に置いた時刻 `proposed_at` と、`drafts.waiting`・`drafts.accepted` に数えた下書きを最後に変えた (置く・直す・選び直す・受け入れる) 時刻 `drafts_updated_at` を UTC で出さなければならない (MUST)。案が無い・形が違う・案のあとにレビューを承認したときは `proposed_at` を、数えた下書きが無いときは `drafts_updated_at` を、欄ごと出さない。エージェントに渡していないスレッドの下書きの時刻は入れず、形の違う時刻は無いものとする。`schema_version`・`created_at`・並びは変えない。`--json` なしの表示にも出す。
根拠: Issue #374 (approval-times の design.md 2・3 章)

#### Scenario: 案と下書きを置く
- **WHEN** エージェントが PR #42 の変更に `propose_review` で種類の案を、行に下書きを 1 つ置き、`list_approvals` を呼ぶ
- **THEN** その件の `review` に `proposed_at` と `drafts_updated_at` があり、`schema_version` と `created_at` は置く前と同じ

#### Scenario: 案だけを置き直す
- **WHEN** 時計が進んだあとに、同じ head のまま `propose_review` をもう一度呼ぶ
- **THEN** `proposed_at` だけが新しくなり、`drafts_updated_at` と `created_at` は変わらない

#### Scenario: 下書きを直す
- **WHEN** 時計が進んだあとに、エージェントが下書きの本文を直す
- **THEN** `drafts_updated_at` が新しくなり、`proposed_at` は変わらない

#### Scenario: 渡していない下書き
- **WHEN** 利用者が、エージェントに渡していないスレッドの返信の下書きを直す
- **THEN** `list_approvals` の `drafts_updated_at` は変わらず、`drafts.hidden` の数だけが出る

#### Scenario: 送り方だけの案
- **WHEN** 種類を付けず送り方だけの案を置いて `list_approvals` を呼ぶ
- **THEN** `proposed_event` は `""` で `proposed_at` があり、`--json` なしの表示は `案なし` に時刻を付けない

#### Scenario: 何も無い
- **WHEN** 案も下書きも無い `review_pr` の件を読む
- **THEN** `review` に `proposed_at` も `drafts_updated_at` も無い

#### Scenario: 送ったあとの案
- **WHEN** 案を置いたあとにレビューを承認して送り、その変更の件を読む
- **THEN** `proposed_event` は `""` で、`proposed_at` は無い
