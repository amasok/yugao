## MODIFIED Requirements

### Requirement: GitHub に書くのは承認した送り出しだけ
yugao は、GitHub への書き込み (push・PR の作成・スレッドへの返信・PR へのコメント・スレッドの解決・レビューの再依頼・merge) を送り出しの操作としてだけ行い、送り出しに操作を積むのは TUI の確認の画面での承認 (書き手 `user:tui`) だけにする (MUST)。GitHub の書き込みの関数と `git push` を呼ぶのは送り出しの送る部品だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0100・0109、第 1 段階の design 7・9 章、第 2 段階の design 6 章)

#### Scenario: 承認なしでは何も届かない
- **WHEN** エージェントが CLI と MCP のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation が届かず、push の先の bare リポジトリにブランチができない

#### Scenario: 返信の下書きは承認まで届かない
- **WHEN** エージェントが `draft_reply` で返信を下書きし、ユーザーが対応の画面で `a` を押すが、返信を送る確認の画面で承認しない
- **THEN** 偽の GitHub に `addPullRequestReviewThreadReply` は届かない

## ADDED Requirements

### Requirement: 返信を送る確認の画面
TUI の返信を送る確認の画面は、開くときに取り込み・head の読み直し・viewer の問い合わせ・`git ls-remote` をして、viewer・push するコミット (未レビューの印つき) と push のときに動くもの・送る返信の全文 (修正コミットのリンクを含む)・送るときに解決するスレッド・レビューの再依頼の候補・注意 (未対応の GitHub のスレッド・CI の失敗) を出す (MUST)。初めの選択は、送るに入れた返信の下書き・送るときに解決を選んだスレッド・変更の依頼かコメントのレビューをした人 (今頼まれている人を除く) で、画面で入れ外しできる。手元の head が GitHub の head より先なら push を必ず含める。PR が開いていない・GitHub のブランチに手元にないコミットがある・送るものも push するものもない・番がエージェント・終わっていない送り出しの操作があるときは開かない。1 回の承認の操作は 20 までにする。
根拠: 実装で書く (第 2 段階の design 5.4)

#### Scenario: 選んだものだけを送る
- **WHEN** 返信の下書きが 3 つあり、そのうち 2 つを `a` で送るに入れてから `S` を押す
- **THEN** 確認の画面の返信に 2 つが選ばれた状態で出て、残りの 1 つは出ない

#### Scenario: 多すぎる
- **WHEN** 送るに入れた返信が 21 ある状態で、確認の画面で `y` を押す
- **THEN** 「一度に送れるのは 20 までです」と出て、何も積まない

### Requirement: 返信の承認は内容に結ぶ
yugao は、返信を送る承認の指紋を、PR・push 先・手元と GitHub の head・push のときに動くもの・viewer・送る返信の本文 (修正コミットのリンクを含む) の並び・解決の並び・再依頼の並びから作り、承認のときに画面の値と今の DB と git の値を比べ、送る前ごとに作り直して違えば `held` にする (MUST)。新しい種類の操作には、承認の種類を含めた並び (`yugao-approval-v2`) で署名し、第 1 段階の操作の署名は第 1 段階の並びのまま確かめる。
根拠: 実装で書く (第 2 段階の design 6.2、ADR 0100・0109)

#### Scenario: 承認したあとに下書きが書き換えられた
- **WHEN** 返信を 2 つ承認し、1 つ目を送る前に、エージェントが 2 つ目の下書きを `draft_reply` で書き換える
- **THEN** 残りの操作は `held` になり、「承認したあとに返信の本文が変わりました」と出て、2 つ目の返信は届かない

#### Scenario: 第 1 段階の承認が残っている
- **WHEN** 第 1 段階の store に `held` の PR の作成の操作がある状態で移行し、確認の画面で承認し直す
- **THEN** 移行のあとも署名が合い、新しい承認で PR が作られる

### Requirement: 返信・解決・再依頼を順に送る
yugao は、返信を送る承認の操作を、push (手元が先のときだけ) → スレッドへの返信 → PR へのコメント (会話のスレッドの返信) → スレッドの解決 → レビューの再依頼 の順に、前が済んでから 1 秒以上あけて送る (MUST)。返信と PR へのコメントの本文は、下書きの本文 (中の印の形の文字列を除く)・修正コミットのリンク・印 `<!-- yugao:op=<乱数 22 字> -->` をつないだもので、修正コミットのリンクは、スレッドに結んだ修正コミットのうち承認した head の履歴にあるものを、`repo_meta` と PR の番号と oid から yugao が作った `https://github.com/<owner>/<name>/pull/<番号>/commits/<oid>` で書く。送れた返信は下書きを `posted` にして GitHub のコメントとしてスレッドに足し、解決できたスレッドは `resolved` にする。
根拠: 実装で書く (第 2 段階の design 6.1・6.3・6.4)

#### Scenario: 直して返して解決して頼む
- **WHEN** 修正コミットを 1 つ積み、そのスレッドへの返信と解決と octocat への再依頼を承認する
- **THEN** 偽の GitHub に push → `addPullRequestReviewThreadReply` → `resolveReviewThread` → `requestReviews` の順に届き、返信の本文の末尾に修正コミットの URL と印がある

#### Scenario: push が断られる
- **WHEN** リモートのブランチに手元にないコミットがある状態で返信を承認して送る
- **THEN** push は `failed` になり、返信・解決・再依頼は届かない

### Requirement: 送れたか分からない返信は照合する
yugao は、送れたか分からない返信と PR へのコメントを、再送する前に必ず照合する (MUST)。照合は、返信ならそのスレッドの、PR へのコメントなら PR の、最近の 100 のコメントから、書き手が viewer で本文の末尾が同じ返信の下書きのどれかの操作 (`discarded` を含む) の印のものを探し、見つかれば済んだものとし、探し切って見つからず最初に送ってから 1 分たっていれば再送し、読めなければ次に回す。スレッドの解決とレビューの再依頼は、照合せずに再送してよい。
根拠: 実装で書く (第 2 段階の design 6.5、aggregates.md の送り出しの操作の 5)

#### Scenario: 応答が切れた返信
- **WHEN** 偽の GitHub が返信を作ってから応答を切り、次に送る
- **THEN** 照合で作った返信が見つかって済んだものになり、GitHub のスレッドの返信は 1 つだけ

#### Scenario: 返信できなくなった
- **WHEN** 承認のあと、送る前にスレッドが GitHub でロックされる
- **THEN** その返信の操作は `failed` で「GitHub でこのスレッドに返信できなくなりました」と出て、後ろの操作は送らない

### Requirement: merge の確認の画面は条件がそろったときだけ開く
TUI の merge の確認の画面は、開くときに取り込み、PR が開いていて draft でない・手元と GitHub の head が同じ・終わっていない送り出しの操作がない・GitHub が merge できると言う (`mergeable = MERGEABLE`)・変更の依頼と必須のレビューが残っていない・CI が成功か CI がない、がそろったときだけ開き、そろわなければそろっていないものを出す (MUST)。方法はリポジトリが許すものから選べ、初めは squash (許されていなければ許されたものの先頭) にする。
根拠: 実装で書く (第 2 段階の design 5.5)

#### Scenario: CI が失敗している
- **WHEN** CI が失敗している PR で `M` を押す
- **THEN** 確認の画面は開かず、「CI が失敗しています」と出る

#### Scenario: レビューを必須にしていないリポジトリ
- **WHEN** レビューの判定がなし (`reviewDecision` が null) で CI が成功の PR で `M` を押す
- **THEN** 確認の画面が開く

### Requirement: merge は承認した head でだけ行う
yugao は、merge の承認で `mergePullRequest` に承認した head の oid (`expectedHeadOid`) と方法を渡して送る (MUST)。送る前に PR を読み直し、承認した head で既に merge されていれば済んだものとし、開いていて head が変わっていれば `held`、閉じていれば `failed` にする。merge できたら変更を `closed` にする。
根拠: 実装で書く (第 2 段階の design 6.6、ADR 0103 の 5、ADR 0109)

#### Scenario: 承認されて CI が通った PR を merge する
- **WHEN** 承認されて CI が成功の PR の merge の確認の画面で、`2` (squash) を選んで `y` を押す
- **THEN** 偽の GitHub に `mergePullRequest` が `mergeMethod: SQUASH` と承認した head の `expectedHeadOid` で届き、変更が `closed` になる

#### Scenario: 承認のあとに push された
- **WHEN** merge を承認したあと、送る前に GitHub の head が進む
- **THEN** merge の操作は `held` になり、`mergePullRequest` は届かない

#### Scenario: merge の応答が切れた
- **WHEN** 偽の GitHub が merge してから応答を切り、次に送る
- **THEN** 読み直しで merge されていると分かって済んだものになり、`mergePullRequest` は 1 回しか届かない
