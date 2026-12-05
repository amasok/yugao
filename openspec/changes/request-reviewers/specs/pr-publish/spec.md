## ADDED Requirements

### Requirement: PR を出す確認の画面でレビュアーを選ぶ
TUI の PR を出す確認の画面は「レビューを頼む」の段を出し、候補として、エージェントの案 (初めは選ぶ)・設定 `[review] reviewers` (初めは選ばない)・画面で `+` で打った名前 (選ぶ) を、ユーザーとチーム (`<org>/<slug>`) の区別と出どころの印をつけて並べる (MUST)。選んだものが 1 つ以上あれば、承認で push と PR の作成のあとに 3 つ目の操作 `request_reviews` を積み、PR の作成が済んでから送る。選ばなければ積む操作と、その指紋と署名は今と同じ。画面での入れ外しは DB の案を変えない。
根拠: 実装で書く (design.md 2.2・4.4・5.2・9.1)

#### Scenario: 案のユーザーとチームに頼んで PR を出す
- **WHEN** エージェントが `octocat` と `<owner>/core` を案に置き、確認の画面で `y` を押す
- **THEN** 偽の GitHub に push → `createPullRequest` → `requestReviews` (userIds に octocat の id、teamIds に core の id) の順に届く

#### Scenario: 設定の候補は選ばない
- **WHEN** 設定に `hubot` だけがあり、案はなく、確認の画面で何も変えずに `y` を押す
- **THEN** `requestReviews` は届かず、積んだ操作は push と PR の作成の 2 つだけ

#### Scenario: PR ができたあとに断られる
- **WHEN** 協力者でない人を選んで承認し、偽の GitHub が `requestReviews` を断る
- **THEN** PR はでき、依頼の操作は `failed` になり、概要に「PR は出しました。レビューの依頼は送れませんでした」と出る

#### Scenario: 済んだ操作を DB で戻しても二度届かない
- **WHEN** push・PR の作成・依頼が済んだあと、store でその 3 つの操作を `pending` に戻して送り出しを動かす
- **THEN** 偽の GitHub に push・`createPullRequest`・`requestReviews` はどれも二度届かない

#### Scenario: 案は 1 回だけ使う
- **WHEN** 案の `octocat` に頼む依頼が `done` になったあと、次のラウンドで `S` を押す
- **THEN** 案は空で、`octocat` は案として初めから選ばれていない

### Requirement: レビュアーの名前を確かめて id に直す
yugao は、レビュアーの名前を、ユーザーはログイン名の形 (1〜39 文字の ASCII の英数字と先頭でない `-`)、チームは `<org>/<slug>` の形で、org がリポジトリの持ち主と同じものだけ使い、1 つの一覧 (案・1 回の承認) は 15、設定は 50 までにする (MUST)。確認の画面を開くとき (と `+` で打ったとき) に、名前を GitHub の読む問い合わせで node id に直し、返った id が node id の形で、名前が問い合わせたものと大文字小文字を無視して同じときだけ選べる行にする。直せない行は灰色でわけを出して選べない。問い合わせの結果はメモリにだけ持ち、承認には画面に出した (id, 名前) とちょうど同じものだけを渡せる。
根拠: 実装で書く (design.md 2.1・3・8)

#### Scenario: GitHub にいない名前
- **WHEN** 案に `ghost` があり、偽の GitHub の `user(login: "ghost")` が `null` を返す
- **THEN** 確認の画面に `ghost` が灰色で「GitHub にいません」と出て、選べず、承認しても依頼に入らない

#### Scenario: 一部の名前が見つからない
- **WHEN** 案に `ghost` と `octocat` があり、偽の GitHub が `ghost` の別名だけを `null` にして `NOT_FOUND` の errors を返す
- **THEN** 確認の画面は開き、`octocat` は選べる

#### Scenario: 違う名前を返す GitHub
- **WHEN** 偽の GitHub が `user(login: "octocat")` に `login: "hubot"` を返す
- **THEN** その行は選べず、依頼に入らない

#### Scenario: 別の組織のチーム
- **WHEN** 設定に持ち主と違う組織のチーム `other/core` がある
- **THEN** 確認の画面にそのチームは選べる行として出ず、GitHub に問い合わせない

### Requirement: レビューの依頼を承認に結ぶ
yugao は、PR を出す承認の `request_reviews` の指紋を、リポジトリ・viewer・頼むユーザーの (id, ログイン名)・チームの (id, `<org>/<slug>`) を名前の順に並べたものから作り、承認の種類を含む並び (`yugao-approval-v2`) で署名する (MUST)。送る前に署名と指紋を確かめ、送り先の PR は、署名した PR の結び付きから取り、それが同じ承認の PR の作成の結果の番号と同じときだけ送る。どれかが合わなければ `held` にする。PR の作成が済んだあとに head が進んでも、依頼は止めない。返信を送る承認の依頼のチームは、チームがあるときだけ指紋と payload に入れ、チームのない承認の指紋・payload・署名は今と同じにする。
根拠: 実装で書く (design.md 4・5.2)

#### Scenario: DB で依頼の相手を書き換える
- **WHEN** 承認したあと、送る前に、store の `request_reviews` の行の payload のユーザーの id を別の id に書き換える
- **THEN** その依頼は届かず、操作は `held` になる

#### Scenario: PR の作成の結果を書き換える
- **WHEN** PR の作成が済んだあと、依頼を送る前に、store の `create_pr` の行の `result` の番号を別の PR の番号に書き換える
- **THEN** 依頼は届かず、操作は `held` になる

#### Scenario: 作成のあとに head が進む
- **WHEN** PR の作成が済んだあと、依頼を送る前に、エージェントがブランチにコミットを足す
- **THEN** 依頼は届き、`done` になる

#### Scenario: 前から積んである再依頼
- **WHEN** この変更の前の版で、ユーザーへの再依頼を承認して `pending` のまま閉じた store を移行し、送り出しを動かす
- **THEN** 署名と指紋が合い、`requestReviews` が届く

### Requirement: 送れなかった PR を出すときの依頼から頼み直す
返信を送る確認の画面は、PR を出す承認の `request_reviews` が `held`・`failed` のとき、今の承認し直しとして開き、その操作のレビュアーを初めから選んだ状態で出す (MUST)。承認すると、今の承認し直しと同じく、その操作は `discarded` になる。
根拠: 実装で書く (design.md 5.3)

#### Scenario: 断られた依頼を頼み直す
- **WHEN** PR を出す承認の依頼が `failed` の変更で、概要で `S` を押し、承認する
- **THEN** 前の依頼の操作は `discarded` になり、新しい承認の `requestReviews` が届く

## MODIFIED Requirements

### Requirement: 返信を送る確認の画面
TUI の返信を送る確認の画面は、開くときに取り込み・head の読み直し・viewer とレビュアーの名前の問い合わせ・`git ls-remote` をして、viewer・push するコミット (未レビューの印つき) と push のときに動くもの・送る返信の全文・解決するスレッド・レビューを頼む候補 (ユーザーとチーム)・注意を出す (MUST)。手元の head が GitHub の head より先なら push を必ず含める。PR の結び付きの署名が合わない・PR が開いていない・GitHub のブランチに手元にないコミットがある・選べるものも push するものもない・番がエージェント・`pending`・`sending` の送り出しの操作があるときは開かない (`held`・`failed` だけなら承認し直しとして開き、承認でそれらを捨てる。今のまま)。何も選ばない `y` と、21 以上の操作は積まない。
根拠: 実装で書く (第 2 段階の design 5.4、request-reviewers の design 5.3・9.2)

#### Scenario: 選んだものだけを送る
- **WHEN** 返信の下書きが 3 つあり、そのうち 2 つを `a` で送るに入れてから `S` を押す
- **THEN** 確認の画面の返信に 2 つが選ばれた状態で出て、残りの 1 つは出ない

#### Scenario: 多すぎる
- **WHEN** 送るに入れた返信が 21 ある状態で、確認の画面で `y` を押す
- **THEN** 「一度に送れるのは 20 までです」と出て、何も積まない

#### Scenario: チームにだけ頼む
- **WHEN** 送るに入れた返信がなく、エージェントの案に `<owner>/core` がある `published` の変更で `S` を押して `y` を押す
- **THEN** 偽の GitHub に `requestReviews` (teamIds に core の id) だけが届く

### Requirement: 確認の画面の初めの選択と見せ方
返信を送る確認の画面は、返信は送るに入れた下書き、解決は送るときに解決を選んだスレッドのうち、画面を開くときに GitHub から読んだスレッドの最初のコメントの書き手が viewer のもの (viewer が立てたスレッド) を初めに選び、レビューの再依頼は、変更の依頼かコメントのレビューをした関係者のうち、この承認を送ったあとにその人のスレッドに未対応が残らない人だけを初めに選ぶ (MUST)。エージェントの案は初めに選び、設定の候補は選ばない。今頼まれている人とチームは灰色で「頼み済み」と出して選べない。画面での入れ外しは DB の選びと案を変えない。返信の本文は、書き手に関わらず全文を生の文字で既定にして出し (`m` で整形)、GitHub の画面で見えない部分 (リンクの参照の定義・HTML のコメント・`<details>`) と github.com でない画像の URL に印を付ける。
根拠: 実装で書く (第 2 段階の design 5.4、8 章の秘密の持ち出し、request-reviewers の design 2.2)

#### Scenario: 未対応が残るときは再依頼を選ばない
- **WHEN** octocat の GitHub のスレッドが 3 つあり、そのうち 2 つへの返信だけを送るに入れて `S` を押す
- **THEN** octocat への再依頼は選ばれていない状態で出て、「未対応が 1 件残る」と添えられる

#### Scenario: 見えない部分を含む返信
- **WHEN** 本文に `[//]: # (secret)` を含む返信の下書きを送るに入れて `S` を押す
- **THEN** その行が生の文字で見え、「GitHub では見えない部分を含む」の印が出る

#### Scenario: 頼み済みのチーム
- **WHEN** GitHub で `<owner>/core` が今頼まれていて、案にも `<owner>/core` がある状態で `S` を押す
- **THEN** その行は灰色で「頼み済み」と出て、選べない
