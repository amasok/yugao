## ADDED Requirements

### Requirement: artifact を付ける確かめの画面
yugao は、開いた・fork でない自分の PR の変更について、TUI の artifacts の画面で案を選んで確かめの画面 `artifact_pr` を開き、開くときに GitHub から読んだ PR と、同じ名前で viewer が作った artifact (before)、送る名前・種類・本文・結ぶコミット (読んだ head)、新しく作るか置き換えるか、案の書き手を見せる (MUST)。本文は生の文字を既定にする。同じ名前で viewer が作った artifact が 2 つ以上ある・before の種類が Markdown でない・一覧を読み切れない・送るものが before と同じ・PR が開いていないか作者が viewer でないときは、画面を開かずにわけをすべて出す。
根拠: Issue #387 (pr-artifacts の design-write.md 4 章)

#### Scenario: 新しく作る案
- **WHEN** GitHub に同じ名前の artifact が無い案を選んで `enter` を押す
- **THEN** 画面が開き、「新しく作る」と、今の head に結ぶことと、本文の全文が生の文字で出る

#### Scenario: ほかの人の同じ名前の artifact
- **WHEN** ほかの人が作った同じ名前の artifact だけが GitHub にある案を選ぶ
- **THEN** 「新しく作る」と出て、ほかの人の artifact は置き換えの相手にならない

### Requirement: artifact の承認は内容に結ぶ
yugao は、artifact を付ける承認 (`artifact_pr`、操作 `put_artifact`) の指紋に、リポジトリ・PR の番号と node id・viewer・名前・種類・before (有無・番号・本文の SHA-256・結んだコミット)・送る本文・結ぶコミット・案の書き手を入れ、承認の鍵で署名する (MUST)。承認は `user:tui` だけができる。送る直前に PR と artifacts を読み直し、head が結ぶコミットと違う・同じ名前の自分の artifact が before でも送る本文でもない・2 つ以上ある・PR が開いていない・指紋か署名が合わない・承認の後に案が変わったときは、送らずに保留にする。同じ名前の自分の artifact が送る本文と結ぶコミットになっていれば、送らずに済みにする。送るのは api.github.com への `PUT` 1 回で、結ぶコミットを必ず渡す。
根拠: Issue #387 (pr-artifacts の design-write.md 5・6 章)

#### Scenario: 承認すると 1 回だけ届く
- **WHEN** agent が置いた案をユーザーが TUI で承認する
- **THEN** 偽の GitHub に `PUT` が 1 回だけ届き、artifact の名前・本文・コミットが画面のとおりになる

#### Scenario: 承認の後に head が進む
- **WHEN** 承認したあと、送る前に偽の GitHub の PR の head が進む
- **THEN** `PUT` は届かず、操作は `held` になり、head が進んだと出る

#### Scenario: 承認の後に GitHub で同じ名前のものが変わる
- **WHEN** 置き換えを承認したあと、送る前に偽の GitHub でその artifact の本文が変わる
- **THEN** `PUT` は届かず、操作は `held` になる

### Requirement: 送れたか分からない artifact は照合する
yugao は、`PUT` の応答が切れた・時間切れのとき、操作を送り出し中のまま残し、次の送り出しで GitHub を読み直して照合する (MUST)。同じ名前の自分の artifact が送る本文と結ぶコミットなら済みにして送り直さず、before のままなら送り直し、どちらでもなければ保留にする。429 のときは送らずに残し、言われた時刻のあとの次の送り出しで送る。404・403・422 は失敗にして、GitHub の答えを切って termsafe を通したわけを出し、自動でやり直さない。失敗・保留の間、案を消さない。
根拠: Issue #387 (pr-artifacts の design-write.md 6・7 章)

#### Scenario: 応答が切れたが届いていた
- **WHEN** 偽の GitHub が `PUT` を受けて artifact を作ったあと応答を切り、ユーザーが送り出しをもう一度動かす
- **THEN** `PUT` は 2 回目は届かず、操作は `done` になる

#### Scenario: preview を有効にしていない
- **WHEN** 偽の GitHub が `PUT` に 404 を返す
- **THEN** 操作は `failed` になり、Feature preview を確かめる案内が出て、案は残る
