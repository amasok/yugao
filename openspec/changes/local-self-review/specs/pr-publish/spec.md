## ADDED Requirements

### Requirement: GitHub に書くのは承認した送り出しだけ
yugao は、GitHub への書き込み (push・PR の作成) を送り出しの操作としてだけ行い、送り出しに操作を積むのは TUI の確認の画面での承認 (書き手 `user:tui`) だけにする (MUST)。GitHub の書き込みの関数と `git push` を呼ぶのは送り出しの送る部品だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0100、design.md 7・9 章)

#### Scenario: 承認なしでは何も届かない
- **WHEN** エージェントが CLI と MCP のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation が届かず、push の先の bare リポジトリにブランチができない

### Requirement: 確認の画面
TUI の確認の画面は、開くときに head を読み直して GitHub の viewer を問い合わせ、viewer・base・head とその oid・コミットの数・push の行き先 (新しく作るか、進めるか)・draft にするか・題・本文・未解決のスレッドの数を出す (MUST)。つながらない、`gh` がない、ログインしていないときは、理由と直し方を出して画面を開かない。番がエージェントのときは開かない。
根拠: 実装で書く (design.md 3.7)

#### Scenario: gh にログインしていない
- **WHEN** `gh auth token` が失敗する状態で、概要で `P` を押す
- **THEN** 「GitHub にログインしていません。`gh auth login` を実行してください」と出し、確認の画面を開かない

#### Scenario: 未解決のスレッドがある
- **WHEN** 未解決のスレッドが 1 件ある状態で、確認の画面を開く
- **THEN** 「未解決のスレッドが 1 件あります (ローカルにだけ残り、PR には載りません)」と出て、承認はできる

### Requirement: 承認は内容に結ぶ
yugao は、承認のときに、送る内容 (リポジトリ・remote・base・head のブランチ・head の oid・題・本文・draft・viewer) の指紋を記録し、送る直前に今の内容から作り直した指紋と違えば送らずに `held` にする (MUST)。送るときの viewer が承認したときと違うときも `held` にする。`held` の操作は、ユーザーが承認し直すか捨てるまで送らない。
根拠: 実装で書く (ADR 0100、aggregates.md の送り出しの操作の 2・3)

#### Scenario: 承認のあとにエージェントがコミットを足す
- **WHEN** ユーザーが承認し、送る前に (オフラインで pending の間に) エージェントがコミットを 1 つ積み、そのあとつながって送る
- **THEN** push も PR の作成もせず、操作は `held` になり、確認の画面に「承認したあとに内容が変わりました」と出る

### Requirement: push は承認した oid を fast-forward だけで送る
yugao は、push を `git push <remote> <承認した oid>:refs/heads/<ブランチ>` で行い、`--force` を付けない (MUST)。リモートのブランチが既に承認した oid なら送らずに済んだものとする。リモートが手元にないコミットを持っていて断られたら `failed` にし、「リモートに新しいコミットがあります」と出す。
根拠: 実装で書く (ADR 0102、design.md 7 章)

#### Scenario: 他の人がブランチに push していた
- **WHEN** リモートの `feat/x` に手元にないコミットがある状態で、承認して送る
- **THEN** リモートの `feat/x` は変わらず、push の操作は `failed` で、PR は作られない

### Requirement: PR を作り、変更に結ぶ
yugao は、push が済んだあとに、本文の末尾に印 `<!-- yugao:op=<乱数 22 字> -->` を付けて PR を作り、作れたら同じトランザクションで操作を済ませ、変更に PR の番号・node id・URL を書いて状態を `published` にする (MUST)。本文の中にある印の形の文字列は、送る前に取り除く。
根拠: 実装で書く (design.md 7 章、aggregates.md の送り出しの操作の 6)

#### Scenario: 承認して PR を出す
- **WHEN** リモートにブランチがない状態で、確認の画面で `y` を押す
- **THEN** bare リポジトリに承認した oid のブランチができ、偽の GitHub に `createPullRequest` が 1 本届き、一覧に `✓ PR #<番号>` と出る

#### Scenario: 本文に偽の印
- **WHEN** 説明に `<!-- yugao:op=aaaaaaaaaaaaaaaaaaaaaa -->` を含む変更を承認して送る
- **THEN** 偽の GitHub に届く本文には、印がちょうど 1 つ (この操作のもの) だけ末尾にある

### Requirement: 送れたか分からない PR の作成は照合する
yugao は、PR の作成の応答が分からない (切れた・タイムアウト・200 で型のないエラー) とき、再送する前に、同じ head のブランチの PR のうち、作った人が viewer で、base が同じで、本文の末尾が印のものを探し、見つかればそれを作れたものとし、探し切って見つからず最初に送ってから 1 分たっていれば再送し、探し切れなければ次に回す (MUST)。届いていないと分かった失敗は、試した回数に数えない。合わせて 5 回で `failed` にする。
根拠: 実装で書く (design.md 7 章、asagao の照合)

#### Scenario: 作ってから応答が切れる
- **WHEN** 偽の GitHub が PR を作ってから接続を切り、そのあと TUI で `r` を押す
- **THEN** 偽の GitHub に `createPullRequest` は 1 本だけ届き、変更はその PR に結ばれる

#### Scenario: 印のない既存の PR
- **WHEN** 同じブランチに、ユーザーがブラウザで作った PR (印なし) がある状態で承認して送り、GitHub が「既に PR がある」と断る
- **THEN** 操作は `failed` になり、「既に PR #<番号> があります」と出て、変更は結ばれない

### Requirement: 送る順番と中断からの回復
yugao は、同じ承認の操作を積んだ順に 1 つずつ送り、前の操作が済んでいなければ後ろを送らず、送るのは 1 つのプロセスだけにする (MUST)。送っている途中でプロセスが終わった操作は、次に送る前に照合の印を付けて未送信に戻す。TUI を起動したときと `r` で、承認済みで指紋の合う未送信の操作を送る。
根拠: 実装で書く (aggregates.md の送り出しの操作の 4・7)

#### Scenario: push の途中で落ちる
- **WHEN** push の操作が `sending` のままプロセスが終わり、TUI を起動し直す
- **THEN** push の操作はリモートの oid を確かめてから済み、そのあと PR が 1 つだけ作られる
