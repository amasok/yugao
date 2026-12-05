## ADDED Requirements

### Requirement: 返信を下書きのレビューに積む送り方を選ぶ
返信を送る確認の画面は、送り方「すぐ送る」と「下書きのレビューに積む (pending)」を出し、初めは設定 `[review] send` (既定 `submit`) の値にし、`p` でその画面の間だけ切り替えられる (MUST)。送り方は承認の指紋に入る。pending のときは、viewer の pending review を探して、なければ `event` なしの `addPullRequestReview` で作り、返信を `addPullRequestReviewThreadReply` の `pullRequestReviewId` 付きで足し、PR の会話への返事は pending review の本文に置き、提出 (`submitPullRequestReview`) はしない。解決とレビューの依頼はすぐ送り、画面に「返信は Submit するまで相手に見えません」と注を出す。
根拠: 実装で書く (design.md 3・4 章、design-pending.md 1〜4 章)

#### Scenario: pending review がないときに積む
- **WHEN** viewer の pending review がない PR で、送り方を pending にして返信 2 つを承認する
- **THEN** 偽の GitHub に `event` のない `addPullRequestReview` が 1 回、`pullRequestReviewId` 付きの `addPullRequestReviewThreadReply` が 2 回届き、`submitPullRequestReview` は届かない

#### Scenario: 既にある pending review に足す
- **WHEN** viewer の pending review (コメント 2 件) がある PR で、pending の承認をする
- **THEN** 画面に「あり (コメント 2 件) → 足します」と出て、`addPullRequestReview` は届かず、返信はその pending review の id 付きで届く

#### Scenario: 設定で初めから pending
- **WHEN** 設定が `[review] send = "pending"` で確認の画面を開く
- **THEN** 送り方は pending が選ばれていて、`p` を押すと「すぐ送る」になる

### Requirement: pending review の id は送る前に GitHub から読み直す
yugao は、pending review に足す操作を送る直前に viewer の pending review を GitHub から読み直してその id を使い、DB に書いた id を使わない (MUST)。読み直して無ければ、その操作を `held` にする。`pending_review` の操作は、viewer の pending review があれば作らずに `done` にし、結果が分からないときは読み直してから決める。
根拠: 実装で書く (design.md 3.3、design-pending.md 2 章)

#### Scenario: DB の id を書き換える
- **WHEN** `pending_review` が済んだあと、store の結果の id を別の値に書き換えて送り出しを動かす
- **THEN** 返信は GitHub から読み直した pending review の id 付きで届く

#### Scenario: ブラウザで消された
- **WHEN** `pending_review` が済んだあと、偽の GitHub から pending review を消して送り出しを動かす
- **THEN** 返信の操作は `held` になり「GitHub の下書きのレビューがなくなりました」と出る

#### Scenario: 作ったか分からない
- **WHEN** `addPullRequestReview` の応答が途中で切れ、偽の GitHub には pending review ができている
- **THEN** 次の送り出しで `addPullRequestReview` は二度届かず、返信はその pending review に足される

### Requirement: pending の本文は空のときだけ置く
yugao は、pending のときの PR の会話への返事を、読み直した pending review の本文が空のときだけ `updatePullRequestReview` で置き、本文にその操作 (と同じ会話のスレッドへのまだ済んでいない操作) の印があればその操作を `done` にし、ほかの印やほかの本文があれば `held` にする (MUST)。確認の画面は、本文のある pending review があるとき会話の返事を選べなくする。
根拠: 実装で書く (design-pending.md 3・4 章)

#### Scenario: 前の承認の返事が本文にある
- **WHEN** 1 回目の承認で会話の返事 A を pending review の本文に置き、2 回目の承認で返事 B を積む
- **THEN** B の操作は `held` になり、B の下書きは `posted` にならない

#### Scenario: ユーザーが本文を書いた pending review
- **WHEN** pending review の本文が「途中」で、会話の返事を含めて承認しようとする
- **THEN** 会話の返事の行は灰色で選べず、`updatePullRequestReview` は届かない

### Requirement: ほかの人の PR のレビューを送る確認の画面
TUI は、`theirs` の変更の概要の `S` でレビューの確認の画面を開き、送り方・種類 (コメント・承認・変更の依頼。初めはコメント、`v` で切り替え)・本文の下書き・行のコメントの下書き (位置つき)・返信・解決を出し、承認で `review_pr` の操作を積んですぐ送る (MUST)。開くときに取り込みと、GitHub の head が違えば取ってきて位置の当て直しをし、その値をメモリに持つ。位置が差分の外になった下書きは選べない。作って提出するときに viewer の pending review があれば `y` を断る。種類がコメントか変更の依頼で本文も行のコメントもなければ `y` を断る。pending のときは種類を選ばない。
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

### Requirement: レビューの送り出しは照合し、作者の push で止まる
yugao は、`submit_review`・`review_thread`・`review_body` を送る前ごとに印で GitHub を照合し (`review_thread` は PR の viewer のコメントを pending と提出済みの両方で探す)、見つかれば送らずに `done` にする (MUST)。`submit_review` の印が `PENDING` のレビューで見つかったら `held` にする。pending review のコミットが承認した head と違えば、行のコメントを積まない。`submit_review` は本文が空でも印を付けて送る。送る前に GitHub の head が承認した head と違えば `held` にする。`submit_review` が断られたら、同じ承認の後ろの返信と解決は送らない。
根拠: 実装で書く (design.md 3.3、design-review.md 3 章)

#### Scenario: 済んだレビューを DB で戻す
- **WHEN** `submit_review` が済んだあと、store でその操作を `pending` に戻して送り出しを動かす
- **THEN** `addPullRequestReview` は二度届かない

#### Scenario: 提出されずに残ったレビュー
- **WHEN** 照合で、印のあるレビューが `PENDING` のまま見つかる
- **THEN** `submit_review` は `held` になり「レビューを送りました」とは出ない

#### Scenario: 古いコミットの pending review に行のコメントを足そうとする
- **WHEN** viewer の pending review のコミットが今の head と違う PR で、pending の確認の画面を開く
- **THEN** 行のコメントは選べず「GitHub の下書きのレビューは古いコミット … のものです」と出て、`addPullRequestReviewThread` は届かない

#### Scenario: 承認のあとに作者が push する
- **WHEN** 承認のあと送る前に、偽の GitHub の PR の head が進む
- **THEN** `submit_review` は `held` になり、何も届かない

### Requirement: ほかの人の PR では自分が立てたスレッドだけを解決する
yugao は、`review_pr` の承認に `resolve_thread` を積むのを、確認の画面を開くときに GitHub から読んだ値で viewer が最初のコメントを書いたスレッドだけにし、DB の選びや写しだけでは積まない (MUST)。行のコメントと本文がなく種類がコメントなら、`submit_review` なしで返信と解決だけを送れる。
根拠: 実装で書く (design-review.md 4.3)

#### Scenario: 他者のスレッドの解決を DB に書き足す
- **WHEN** store で他者が立てたスレッドの `resolve_on_send` を 1 にして確認の画面を開き、承認する
- **THEN** そのスレッドは灰色で選べず、`resolveReviewThread` は届かない

#### Scenario: 確かめて解決だけを送る
- **WHEN** 自分が立てたスレッドに「解決も」を選び、ほかに何も選ばずに承認する
- **THEN** `resolveReviewThread` だけが届き、`addPullRequestReview` は届かない
