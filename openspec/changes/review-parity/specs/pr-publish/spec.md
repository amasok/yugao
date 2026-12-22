## MODIFIED Requirements

### Requirement: PR を出す確認の画面でレビュアーを選ぶ
TUI の PR を出す確認の画面は「レビューを頼む」の段を出し、候補として、エージェントの案 (初めは選ぶ)・設定 `[review] reviewers` (初めは選ばない)・画面で `a` で打った名前 (選ぶ) を、ユーザーとチーム (`<org>/<slug>`) の区別と出どころの印をつけて並べる (MUST)。選んだものが 1 つ以上あれば、承認で push と PR の作成のあとに 3 つ目の操作 `request_reviews` を積み、PR の作成が済んでから送る。選ばなければ積む操作と、その指紋と署名は今と同じ。画面での入れ外しは DB の案を変えない。前のキーの `+` は、入力欄を開かずに `a` を案内する。
根拠: 実装で書く (design.md 2.2・4.4・5.2・9.1)、review-parity の design.md 1・2 章 (#277)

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

#### Scenario: 前のキーの + を押す
- **WHEN** PR を出す確認の画面で `+` を押し、続けて `a` を押す
- **THEN** `+` では入力欄が開かず「レビュアーを足すのは a です」と出て、`a` で名前の入力欄が開く

### Requirement: レビュアーの名前を確かめて id に直す
yugao は、レビュアーの名前を、ユーザーはログイン名の形 (1〜39 文字の ASCII の英数字と先頭でない `-`)、チームは `<org>/<slug>` の形で、org がリポジトリの持ち主と同じものだけ使い、案は 15、設定と 1 回の承認の依頼は 50 までにする (MUST)。確認の画面を開くとき (と `a` で打ったとき) に、名前を GitHub の読む問い合わせで node id に直し、返った id が node id の形で、名前が問い合わせたものと大文字小文字を無視して同じときだけ選べる行にする。直せない行は灰色でわけを出して選べない。問い合わせの結果はメモリにだけ持ち、承認には画面に出した (id, 名前) とちょうど同じものだけを渡せる。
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

## ADDED Requirements

### Requirement: 前の head への agent の全体コメントを一覧から外す
ほかの人の PR のレビューの確認の画面 (TUI の `S`・`approval show`・`get_approval`・`yugao web`) は、今の head と違う head で書かれた、受け入れ待ちの agent のレビュー全体のコメントを送るものの一覧に出さず、⚠ の 1 行で前の head の短い oid と読める場所を知らせる (MUST)。種類の案も前の head のものなら、知らせは 1 行にまとめる。人が書いた・受け入れた文は一覧と初めの選びを変えず、前の head のときの文だと ⚠ で知らせる。head の記録が無い下書きは今までどおり出す。外した案は消さない。
根拠: review-parity の design.md 3.5 (#278)

#### Scenario: 作者が push した後の 2 回目のレビュー
- **WHEN** agent が全体のコメントの案を書いたあとに作者が push し、ユーザーが `S` を開いて `+` を押し、`y` で承認する
- **THEN** 一覧に全体のコメントは無く「前の head (…) への agent の案は使っていません」が出て、偽の GitHub に届くレビューに案の文は入らず、案は agent のタブに残る

#### Scenario: 人が受け入れた文は外さない
- **WHEN** 人が受け入れた全体のコメントがある PR に作者が push し、ユーザーが `S` を開く
- **THEN** 全体のコメントは一覧に選ばれたまま出て、前の head のときの文だと ⚠ が出る

### Requirement: 送ったレビューの種類と件数を出す
TUI は、ほかの人の PR のレビューを 1 回で送る操作の行と、送ったあとの状態の行に、種類 (コメント・承認・変更を求める) と、レビュー全体のコメント・行のコメントの件数 (0 は省く。状態の行は返信と解決の件数も) を出す (MUST)。失敗・保留のときも、操作の行に同じものを出す。GitHub の下書きのレビューに積んだときは、種類を出さず、Submit は GitHub で行うと出す。
根拠: review-parity の design.md 3.4 (#278)

#### Scenario: 変更を求めるで送る
- **WHEN** 全体のコメントと行のコメント 2 つを「変更を求める」で送る
- **THEN** 状態の行に「レビューを送りました: 変更を求める ・ レビュー全体のコメント 1 ・ 行のコメント 2」、概要に「レビュー (変更を求める ・ レビュー全体のコメント 1 ・ 行のコメント 2) ✓」が出る

#### Scenario: 承認だけを送る
- **WHEN** 文を何も選ばずに「承認」で送る
- **THEN** 概要に「レビュー (承認) ✓」が出て、件数は出ない

### Requirement: 送る前の確認の返信の解決は t で選ぶ
TUI は、ほかの人の PR の送る前の確認で、返信の行の「送るときに解決も」を `t` で入れ外しし、外から開いて 1 秒の間は `t` を受けない (MUST)。`x` は何も変えずに `t` を案内する。
根拠: review-parity の design.md 1・2 章 (#277)

#### Scenario: 前のキーを押す
- **WHEN** 自分が立てたスレッドへの返信の行で `x` を押し、続けて `t` を押す
- **THEN** `x` では選びが変わらず「送るときに解決もするのは t です」と出て、`t` で「解決も」が選ばれる
