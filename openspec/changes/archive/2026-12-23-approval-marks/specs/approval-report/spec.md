## ADDED Requirements

### Requirement: 承認待ちの一覧に PR の番号とレビューの案の印を出す
`approval list --json` と `list_approvals` は、PR の番号のある件に `pr_number` を、`review_pr` の件に `review` (`proposed_event`・`proposal_old`・`drafts`) を出さなければならない (MUST)。`proposed_event` は store の案の種類で、案が無い・形が違う・種類が無い・案のあとにレビューを承認したときは `""`。`proposal_old` は、種類のある案が変更の今の head のものでないか、最後の同期で GitHub の head が進んでいるとき真。欄を足すだけで `schema_version` は変えず、版 1 でも出す。`--json` なしの表示にも同じものを出す。git と GitHub は読まない。
根拠: Issue #302 (approval-marks の design.md 2・5 章)

#### Scenario: 承認の案
- **WHEN** エージェントが PR #42 の変更に `propose_review` で `event: "APPROVE"` を置き、`yugao approval list --json` を動かす
- **THEN** その件は `pr_number` が 42、`review.proposed_event` が `APPROVE`、`review.proposal_old` が偽で、`schema_version` は変わらない

#### Scenario: 作者が push した
- **WHEN** `COMMENT` の案を置いたあとに作者が push し、同期で新しい head を知った状態で `list_approvals` を呼ぶ
- **THEN** `review.proposed_event` は `COMMENT` のままで、`review.proposal_old` が真

#### Scenario: 案のあとに送った
- **WHEN** 案を置いたあとに人がレビューを承認して送り終え、`yugao approval list --json` を動かす
- **THEN** その変更の `review_pr` の件の `review.proposed_event` は `""`、`review.proposal_old` は偽

#### Scenario: PR の無い件
- **WHEN** PR を出す前の変更の `publish_pr` の件を読む
- **THEN** `pr_number` も `review` も出ない

#### Scenario: 書き換えられた案の行
- **WHEN** 案の種類に `BOSS` を、または書き手に制御文字を混ぜて書き込んだ store で `list_approvals` を呼ぶ
- **THEN** `review.proposed_event` は `""` で、書き込んだ値は出力のどこにも出ない

### Requirement: 承認待ちの一覧の下書きの件数
`review.drafts` は、確認の画面に並ぶ送る前の下書き (行のコメント・レビュー全体のコメント・スレッドへの返信) のうち、エージェントが受け入れを待つものを `waiting`、ほか (受け入れたもの・人が書いたもの) を `accepted` に数えなければならない (MUST)。ローカルのメモ・対応案・送ったもの・確認の画面が外すものは数えない。エージェントに渡していないスレッドの下書きは、どちらにも数えず `hidden` に数だけを出し、id・場所・書き手・本文を出さない。
根拠: Issue #302 (approval-marks の design.md 2.2・7.2 章)

#### Scenario: 受け入れ待ちと済み
- **WHEN** エージェントの行のコメントの案 3 つのうち 1 つを人が受け入れ、人が自分で 1 つ書いた変更で `yugao approval list --json` を動かす
- **THEN** `review.drafts` は `waiting` が 2、`accepted` が 2 で、`hidden` は出ない

#### Scenario: 渡していないスレッドへの人の下書き
- **WHEN** 人が、渡していない GitHub のスレッドに返信の下書きを書き、エージェントが `list_approvals` を呼ぶ
- **THEN** `waiting` と `accepted` は変わらず `hidden` が 1 になり、そのスレッドの id・場所・書き手・本文は出力のどこにも出ない
