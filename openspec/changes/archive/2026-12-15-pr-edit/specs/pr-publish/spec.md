## MODIFIED Requirements

### Requirement: GitHub に書くのは承認した送り出しだけ
yugao は、GitHub への書き込み (push・PR の作成・スレッドへの返信・PR へのコメント・スレッドの解決・レビューの再依頼・merge・PR を出した後の題と本文の書き換え) を送り出しの操作としてだけ行い、送り出しに操作を積むのは人の入口での承認だけにする (MUST)。人の入口は、TUI の確認の画面 (書き手 `user:tui`) と、設定で有効にして本人確認を通った Web の承認 (書き手 `user:web`、spec `web-approval`) の 2 つ。どちらの承認にも承認の鍵の署名を付け、送る前に同じく確かめる。GitHub の書き込みの関数と `git push` を呼ぶのは送り出しの送る部品だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0100・0109・0112、第 1 段階の design 7・9 章、第 2 段階の design 6 章、web-approval の design.md 4 章、pr-edit の design.md 6 章)

#### Scenario: 承認なしでは何も届かない
- **WHEN** エージェントが CLI と MCP のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation が届かず、push の先の bare リポジトリにブランチができない

#### Scenario: 返信の下書きは承認まで届かない
- **WHEN** エージェントが `draft_reply` で返信を下書きし、ユーザーが対応の画面で `a` を押すが、返信を送る確認の画面で承認しない
- **THEN** 偽の GitHub に `addPullRequestReviewThreadReply` は届かない

#### Scenario: Web の承認を書き足しても送らない
- **WHEN** TUI と `yugao web` を通さずに、store の outbox に `approved_by = user:web` の操作の行を `pending` で書き足し、TUI を起動する
- **THEN** 承認の鍵の署名が合わないので送らず、操作は `held` になる

#### Scenario: 書き換えの案は承認まで届かない
- **WHEN** PR を出した後の自分の変更で、エージェントが `update_description` に本文を渡し、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に `updatePullRequest` は届かない

## ADDED Requirements

### Requirement: PR を出した後の題と本文の書き換えの確認の画面
yugao は、PR を出した後の自分の変更について、TUI の `E` (と `yugao web`) で確認の画面 `edit_pr` を開き、開くときに GitHub から読んだ今の題と本文 (before)、案から作った送る値 (after)、その差分、案の書き手を見せる (MUST)。案が変えない欄は送らない。after の本文は、案の中の yugao の印に見えるものを除き、before の yugao の印を末尾に引き継ぐ。`\r\n` は `\n` と同じに扱う。画面の `e` で直すと案の書き手は `user:tui` になる。番は問わない。
根拠: 実装で書く (pr-edit の design.md 4 章、design-ui.md 1 章)

#### Scenario: 末尾に 1 行足す案
- **WHEN** 本文の末尾に URL を 1 行足した案があり、GitHub の本文が案を作ったときのままで、ユーザーが `E` を押す
- **THEN** 画面が開き、本文の差分は足した 1 行だけで、題は「変えない」と出る

#### Scenario: 案の中の印
- **WHEN** GitHub の本文の末尾に `<!-- yugao:op=<22 字> -->` があり、案の本文が別の token の印を含む
- **THEN** after の本文から案の印は消え、GitHub の本文の印が末尾に残る

### Requirement: 書き換えの確認の画面を開かないとき
yugao は、次のときは書き換えの確認の画面を開かず、わけをすべて出す (MUST): 案を作った後に GitHub で、案が変える欄が変わった。GitHub の題か本文に端末に出せない文字 (`\r\n` の `\r` を除く) がある。案が本文を変え、GitHub の本文が 65,536 バイトを超える。ほかの種類の承認の操作が終わっていない。この変更の書き換えを送っている。PR が開いていないか、結び付きを確かめられない。書き換えの操作が終わっていない間は、返信と merge の画面も開かない。
根拠: 実装で書く (pr-edit の design.md 4.2・4.5)

#### Scenario: 案を作った後に GitHub で変わった
- **WHEN** 案を作った後に、偽の GitHub で PR の本文を書き換え、ユーザーが `E` を押す
- **THEN** 画面は開かず「案を作った後に GitHub で本文が変わりました」と出て、案を消さずに今の本文から書き直す道を出す

#### Scenario: 向きを変える文字を含む本文
- **WHEN** 偽の GitHub の PR の本文が U+202E を含み、本文を変える案がある
- **THEN** 画面は開かず、GitHub の本文に画面に出せない文字があるとわけを出す

#### Scenario: 保留の書き換えがある間の返信の画面
- **WHEN** この変更の `update_pr` が保留で、ユーザーが返信を送る確認の画面を開こうとする
- **THEN** 画面は開かず、書き換えの承認を承認し直すか捨てるよう案内し、保留の `update_pr` は捨てられない

### Requirement: 書き換えの承認は内容に結ぶ
yugao は、書き換えの承認 (`edit_pr`、操作 `update_pr`) の指紋に、リポジトリ・PR の番号と node id・viewer・変える欄・before・after・案の書き手を入れ、承認の鍵で署名する (MUST)。承認は人 (`user:tui`・本人確認を通った `user:web`) だけができる。承認するときに、画面の値と store の今の案・結び付き・viewer が 1 つでも違えば承認しない。送る直前に GitHub の題と本文を読み直し、変える欄がすべて after と同じなら送ったとみなし、どれかが before と違えば送らずに保留にする。指紋を計算し直して記録と違うとき、署名が合わないとき、承認の後に案が変わったときも送らずに保留にする。送るのは `updatePullRequest` 1 回で、変える欄だけを渡す。
根拠: 実装で書く (pr-edit の design.md 5・6 章)

#### Scenario: 承認すると 1 回だけ届く
- **WHEN** CLI で置いた案をユーザーが TUI で承認する
- **THEN** 偽の GitHub に `updatePullRequest` が 1 回だけ届き、PR の題と本文が案のとおりになる

#### Scenario: 承認の後に GitHub で変わった
- **WHEN** ユーザーが承認したあと、送る前に偽の GitHub で本文を書き換える
- **THEN** `updatePullRequest` は届かず、操作は `held` になり「承認の後に GitHub で本文が変わりました」と出る

#### Scenario: 承認の後に store の案をすり替える
- **WHEN** 承認したあと、送る前に outbox の行の after の本文を書き換える
- **THEN** 署名が合わないので送らず、操作は `held` になる

### Requirement: 送れたか分からない書き換えは照合する
yugao は、`updatePullRequest` の応答が切れた・時間切れのとき、操作を送り出し中のまま残し、次の送り出しで GitHub の題と本文を読み直して照合する (MUST)。本文に印は入れない。変える欄が after と同じなら済みにして送り直さない。before と同じなら送り直す (試みた回数に数える)。どちらでもなければ保留にする。読めなければそのままにして次に確かめ直す。
根拠: 実装で書く (pr-edit の design.md 6.3)

#### Scenario: 応答が切れたが届いていた
- **WHEN** 偽の GitHub が `updatePullRequest` を受けて本文を書き換えたあと応答を切り、ユーザーが送り出しをもう一度動かす
- **THEN** `updatePullRequest` は 2 回目は届かず、操作は `done` になる

#### Scenario: 応答が切れて届いていなかった
- **WHEN** 偽の GitHub が `updatePullRequest` を受ける前に接続を切り、送り出しをもう一度動かす
- **THEN** `updatePullRequest` がもう 1 回届き、操作は `done` になる
