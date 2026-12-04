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
TUI の返信を送る確認の画面は、開くときに取り込み・head の読み直し・viewer の問い合わせ・`git ls-remote` をして、viewer・push するコミット (未レビューの印つき) と push のときに動くもの・送る返信の全文 (修正コミットのリンクを含む)・送るときに解決するスレッド・レビューの再依頼の候補・注意 (未対応の GitHub のスレッド・CI の失敗) を出す (MUST)。手元の head が GitHub の head より先なら push を必ず含める。PR の結び付きの署名が合わない・PR が開いていない・GitHub のブランチに手元にないコミットがある・送るものも push するものもない・番がエージェント・終わっていない送り出しの操作があるときは開かない。1 回の承認の操作は 20 までにする。
根拠: 実装で書く (第 2 段階の design 5.4)

#### Scenario: 選んだものだけを送る
- **WHEN** 返信の下書きが 3 つあり、そのうち 2 つを `a` で送るに入れてから `S` を押す
- **THEN** 確認の画面の返信に 2 つが選ばれた状態で出て、残りの 1 つは出ない

#### Scenario: 多すぎる
- **WHEN** 送るに入れた返信が 21 ある状態で、確認の画面で `y` を押す
- **THEN** 「一度に送れるのは 20 までです」と出て、何も積まない

### Requirement: 確認の画面の初めの選択と見せ方
返信を送る確認の画面は、返信は送るに入れた下書き、解決は送るときに解決を選んだスレッドのうち、画面を開くときに GitHub から読んだスレッドの最初のコメントの書き手が viewer のもの (viewer が立てたスレッド) を初めに選び、レビューの再依頼は、変更の依頼かコメントのレビューをした関係者のうち、この承認を送ったあとにその人のスレッドに未対応が残らない人だけを初めに選ぶ (MUST)。画面での入れ外しは DB の選びを変えない。返信の本文は、書き手に関わらず全文を生の文字で既定にして出し (`m` で整形)、GitHub の画面で見えない部分 (リンクの参照の定義・HTML のコメント・`<details>`) と github.com でない画像の URL に印を付ける。
根拠: 実装で書く (第 2 段階の design 5.4、8 章の秘密の持ち出し)

#### Scenario: 未対応が残るときは再依頼を選ばない
- **WHEN** octocat の GitHub のスレッドが 3 つあり、そのうち 2 つへの返信だけを送るに入れて `S` を押す
- **THEN** octocat への再依頼は選ばれていない状態で出て、「未対応が 1 件残る」と添えられる

#### Scenario: 見えない部分を含む返信
- **WHEN** 本文に `[//]: # (secret)` を含む返信の下書きを送るに入れて `S` を押す
- **THEN** その行が生の文字で見え、「GitHub では見えない部分を含む」の印が出る

### Requirement: 確認の画面と送り出しは GitHub の値を GitHub から読み直して使う
yugao は、返信を送る画面と merge の画面を開くときの取り込みで読んだ GitHub の値 (PR の node id・スレッドの node id とその PR・書き手・返信と解決ができるか・レビューした人の id・CI・判定・head と base) をメモリに持って、画面・承認・指紋に使い、DB の写しを使わない (MUST)。承認のときに、メモリの値と DB (PR の結び付きの署名、下書きのスレッドの node id) が合わなければ積まない。返信と解決を送る前ごとに、送り先のスレッドが承認した PR のものであることを GitHub で確かめ、違えば `held` にする。
根拠: 実装で書く (第 2 段階の design 6.2、8 章の sandbox)

#### Scenario: スレッドの node id が書き換えられた
- **WHEN** 返信の下書きのある GitHub のスレッドの `gh_node_id` を、別のリポジトリのスレッドの id に DB で直に書き換えてから `S` を押す
- **THEN** その返信は確認の画面に出ず、承認しても積まれず、偽の GitHub のその id に mutation は届かない

#### Scenario: 他者が立てたスレッドの解決が DB に書き足された
- **WHEN** octocat が立てたスレッドの `resolve_on_send` を 1 に、そのコメントの書き手を viewer に DB で直に書き換えてから `S` を押して承認する
- **THEN** 確認の画面にそのスレッドの解決は選べる形で出ず (解決だけなら灰色で「解決はスレッドを立てた人が行います」)、偽の GitHub に `resolveReviewThread` は届かない

#### Scenario: 承認のあとに送り先が書き換えられた
- **WHEN** 返信を承認したあと、送る前に、その操作の送り先のスレッドの node id を別の PR のものに書き換える
- **THEN** その操作は `held` になり、「送り先のスレッドがこの PR のものではありません」と出る

### Requirement: 返信の承認は内容に結ぶ
yugao は、返信を送る承認の各操作の指紋を、承認の全体で変わってはいけないもの (PR・push 先・手元の head と承認したときの GitHub の head・push のときに動くもの・viewer) と、その操作だけのもの (送り先と、送る本文の全部や解決するスレッドや再依頼する人) から作り、送る前ごとに作り直して違えば `held` にする (MUST)。前の操作が済んだこと (push で GitHub の head が進んだ・前の返信の下書きが `posted` になった) では、後ろの操作を `held` にしない。新しい種類の操作には、承認の種類を含めた並び (`yugao-approval-v2`) で署名し、`publish_pr` の操作の署名は第 1 段階の並びのまま確かめる。
根拠: 実装で書く (第 2 段階の design 6.2、ADR 0100・0109)

#### Scenario: 承認したあとに下書きが書き換えられた
- **WHEN** 返信を 2 つ承認し、1 つ目を送る前に、エージェントが 2 つ目の下書きを `draft_reply` で書き換えようとする
- **THEN** 書き換えは「送っている途中です」で断られ、2 つの返信は承認した本文で届く

#### Scenario: 1 つ目が済んでも後ろは止まらない
- **WHEN** push と返信 2 つと解決を承認して送る
- **THEN** push のあとも、1 つ目の返信のあとも、後ろの操作は `held` にならず、全部が届く

#### Scenario: 第 1 段階の承認が残っている
- **WHEN** 第 1 段階の store に `held` の PR の作成の操作がある状態で移行し、確認の画面で承認し直す
- **THEN** 移行のあとも署名が合い、新しい承認で PR が作られる

### Requirement: 返信・解決・再依頼を順に送る
yugao は、返信を送る承認の操作を、push (手元が先のときだけ) → スレッドへの返信 → PR へのコメント (会話のスレッドの返信) → スレッドの解決 → レビューの再依頼 の順に、前が済んでから 1 秒以上あけて送る (MUST)。返信の本文は、下書きの本文 (中の印の形の文字列を除く)・修正コミットのリンク・印をつないだもので、リンクは PR の結び付きと oid から yugao が作る (design.md 6.3)。送れた結果の記録 (design.md 6.4) は、変更が閉じていても、取り込みが先に同じコメントを入れていても失敗しない。
根拠: 実装で書く (第 2 段階の design 6.1・6.3・6.4)

#### Scenario: 直して返して解決して頼む
- **WHEN** 修正コミットを 1 つ積み、そのスレッドへの返信と解決と octocat への再依頼を承認する
- **THEN** 偽の GitHub に push → `addPullRequestReviewThreadReply` → `resolveReviewThread` → `requestReviews` の順に届き、返信の本文の末尾に修正コミットの URL と印がある

#### Scenario: push が断られる
- **WHEN** リモートのブランチに手元にないコミットがある状態で返信を承認して送る
- **THEN** push は `failed` になり、返信・解決・再依頼は届かない

### Requirement: 返信は送る前に必ず照合する
yugao は、スレッドへの返信と PR へのコメントを、`verify` があってもなくても、送る前と指紋の確かめの前に必ず照合する (MUST)。照合は、返信ならそのスレッドの、PR へのコメントなら PR の、最近の 100 のコメントから、書き手が viewer で、同じ送り先のこの変更のまだ済んでいない操作 (`discarded` を含む) のどれかの印を持つものを探す。この操作の印が見つかれば済んだものとし、ほかの操作の印が見つかればその操作を済んだものとして記録して、この操作は同じ下書きの同じ本文なら済んだもの、違えば `held` にする。見つからなければ、一度も送っていないか、最初に送ってから 1 分たっていれば送り、読めなければ次に回す。照合の済まない返信の操作の印は、承認し直しや捨てるのあとも照合の対象に残す。スレッドの解決とレビューの再依頼は、照合せずに再送してよい。
根拠: 実装で書く (第 2 段階の design 6.5、aggregates.md の送り出しの操作の 5)

#### Scenario: 応答が切れた返信
- **WHEN** 偽の GitHub が返信を作ってから応答を切り、次に送る
- **THEN** 照合で作った返信が見つかって済んだものになり、GitHub のスレッドの返信は 1 つだけ

#### Scenario: 応答が切れたあとに承認し直す
- **WHEN** 偽の GitHub が返信を作ってから応答を切ったあと、ユーザーが承認し直して送る
- **THEN** 前の操作の印が見つかって済んだものになり、GitHub のスレッドの返信は 1 つだけ

#### Scenario: 済んだ操作を DB で戻す
- **WHEN** 送れた返信の操作の状態を DB で直に `pending` に戻し、下書きを `draft` に戻してから送り出しを動かす
- **THEN** 照合で印が見つかり、同じ返信は二度届かない

#### Scenario: 返信できなくなった
- **WHEN** 承認のあと、送る前にスレッドが GitHub でロックされる
- **THEN** その返信の操作は `failed` で「GitHub でこのスレッドに返信できなくなりました」と出て、後ろの操作は送らない

### Requirement: merge の確認の画面は条件がそろったときだけ開く
TUI の merge の確認の画面は、開くときに取り込み、PR の結び付きの署名が合い、PR が開いていて draft でなく、番がユーザーで、手元と GitHub の head が同じで、終わっていない送り出しの操作がなく、変更の依頼が残っておらず、GitHub の merge の判定 (`mergeStateStatus`) が `CLEAN`・`HAS_HOOKS`・`UNSTABLE` (警告つき) のどれかのときだけ開き、そろわなければそろっていないものを出す (MUST)。判定が返らないときは、`mergeable = MERGEABLE` で、CI が成功か CI がなく、必須のレビューが残っていないときだけ開く。方法はリポジトリが許すものから選べ、初めは squash (許されていなければ許されたものの先頭) にする。
根拠: 実装で書く (第 2 段階の design 5.5)

#### Scenario: 保護のルールで止まっている
- **WHEN** `mergeStateStatus` が `BLOCKED` の PR で `M` を押す
- **THEN** 確認の画面は開かず、「保護のルールで止まっています」と出る

#### Scenario: 必須でない check だけが失敗
- **WHEN** `mergeStateStatus` が `UNSTABLE` の PR で `M` を押す
- **THEN** 確認の画面が「必須でない check が失敗しています」の警告つきで開く

#### Scenario: GitHub が計算中
- **WHEN** push の直後で `mergeStateStatus` が `UNKNOWN` の PR で `M` を押す
- **THEN** 確認の画面は開かず、「GitHub が計算中です」と出る

#### Scenario: レビューを必須にしていないリポジトリ
- **WHEN** レビューの判定がなし (`reviewDecision` が null) で `mergeStateStatus` が `CLEAN` の PR で `M` を押す
- **THEN** 確認の画面が開く

### Requirement: merge は承認した head と base でだけ行う
yugao は、merge の承認の指紋に head の oid と base のブランチとリポジトリを入れ、`mergePullRequest` に承認した head の oid (`expectedHeadOid`) と方法を渡して送る (MUST)。送る前には、指紋の確かめより先に PR を読み直し、承認した head で既に merge されていれば済んだもの、違う head で merge されていれば警告つきで済んだもの、開いていて head か base が変わっていれば `held`、閉じていれば `failed` にする。merge できたら変更を `closed` にする (既に閉じていても失敗しない)。
根拠: 実装で書く (第 2 段階の design 6.6、ADR 0103 の 5、ADR 0109)

#### Scenario: 承認されて CI が通った PR を merge する
- **WHEN** 承認されて CI が成功の PR の merge の確認の画面で、`2` (squash) を選んで `y` を押す
- **THEN** 偽の GitHub に `mergePullRequest` が `mergeMethod: SQUASH` と承認した head の `expectedHeadOid` で届き、変更が `closed` になる

#### Scenario: 承認のあとに push された
- **WHEN** merge を承認したあと、送る前に GitHub の head が進む
- **THEN** merge の操作は `held` になり、`mergePullRequest` は届かない

#### Scenario: 承認のあとに base が付け替えられた
- **WHEN** merge を承認したあと、送る前に PR の base が `main` から `release` に付け替えられる
- **THEN** merge の操作は `held` になり、`mergePullRequest` は届かない

#### Scenario: merge の応答が切れた
- **WHEN** ブランチを自動で消すリポジトリで、偽の GitHub が merge してブランチを消してから応答を切り、次に送る
- **THEN** 読み直しで merge されていると分かって済んだものになり、`mergePullRequest` は 1 回しか届かない
