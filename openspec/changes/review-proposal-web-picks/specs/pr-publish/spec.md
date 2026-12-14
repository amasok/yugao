## ADDED Requirements

### Requirement: エージェントのレビューの案を初めの値にする
ほかの人の PR のレビューの確認の画面 (TUI の `S`・`approval show`・`yugao web`) は、変更の今の head に結ばれたエージェントの案があれば、その種類と送り方を初めの値にし、案の値の間は「agent の案」の印と理由を出す (MUST)。案の種類が承認 (`APPROVE`) のときは初めの値にせずコメントのままにし、「agent は承認を勧めています」と注記して人が選ぶ。前の head への案は初めの値にしない。画面を開いている間に案が変わっても、画面の選びは変えない。
根拠: 実装で書く (review-proposal-web-picks の design.md 4・5 章)

#### Scenario: エージェントの案が初めの値になる
- **WHEN** エージェントが今の head に `event: "REQUEST_CHANGES"`・`send_mode: "pending"` の案を置いてから、ユーザーが `S` を押す
- **THEN** 種類が「変更を求める」、送り方が pending で、両方に「agent の案」の印が出て、ユーザーが `y` を押すまで偽の GitHub に何も届かない

#### Scenario: 承認の案は初めの値にならない
- **WHEN** エージェントが `event: "APPROVE"` の案を置いてから、ユーザーが `S` を押して種類を変えずに `y` を押す
- **THEN** 画面の種類はコメントで「agent は承認を勧めています」が出て、偽の GitHub に届く `event` は `COMMENT`

#### Scenario: 作者が push した後の案
- **WHEN** エージェントが `event: "REQUEST_CHANGES"` の案を置いた後に作者が push し、ユーザーが `S` を押す
- **THEN** 種類はコメントで、「前の head への agent の案があります (使っていません)」が出る

## MODIFIED Requirements

### Requirement: ほかの人の PR のレビューを送る確認の画面
TUI は、`theirs` の変更の概要の `S` でレビューの確認の画面を開き、送り方・種類 (コメント・承認・変更の依頼。`v` で切り替え)・本文の下書き・行のコメントの下書き (位置つき)・返信・解決を出し、承認で `review_pr` の操作を積んですぐ送る (MUST)。種類と送り方の初めの値は「エージェントのレビューの案を初めの値にする」に従い、案が無ければ種類はコメント・送り方は設定の値にする。開くときに取り込みと、GitHub の head が違えば取ってきて位置の当て直しをし、その値をメモリに持つ。位置が差分の外になった下書きは選べない。作って提出するときに viewer の pending review があれば `y` を断る。種類がコメントか変更の依頼で本文も行のコメントもなければ `y` を断る。pending のときは種類を選ばない。
根拠: 実装で書く (design-review.md 2 章)

#### Scenario: 承認してレビューを送る
- **WHEN** 行の下書き 2 つと本文を選び、種類を「変更の依頼」にして `y` を押す
- **THEN** 偽の GitHub に `addPullRequestReview` が 1 回だけ届き、`event` が `REQUEST_CHANGES`、`commitOID` が画面の head、`threads` が 2 つで、各本文の末尾に印がある

#### Scenario: pending review があるときに提出しようとする
- **WHEN** viewer の pending review がある PR で、送り方「作って提出する」のまま `y` を押す
- **THEN** 何も積まれず「GitHub に下書きのレビューがあります」と出る

#### Scenario: pending で積む
- **WHEN** 送り方を pending にして行の下書き 2 つを承認する
- **THEN** `addPullRequestReviewThread` が 2 回 pending review の id 付きで届き、`submitPullRequestReview` と `event` 付きの `addPullRequestReview` は届かない

