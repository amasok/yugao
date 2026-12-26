# pr-publish Specification

## Purpose
ユーザーが承認したものだけを GitHub に送る振る舞いの基準 (第 1 段階は push と PR の作成、第 2 段階は返信・解決・再依頼と merge)。確認の画面、承認の指紋と署名、送り出し (outbox) の状態の移り方、送れたか分からないときの照合、push のときに動くものの一覧と sandbox (sbx) の守りを書く。コンテキストは「送り出し」「GitHub 連携」(docs/design/context-map.md)。今の実装は `internal/domain/outbox`、`internal/app/publish.go`、`internal/ghsync`、`internal/github`、`internal/approvalkey`、`internal/tui` の確認の画面。第 1 段階の変更 `local-self-review` (archive) から作り、第 2 段階の変更 `review-response` (archive) で足した。

## Requirements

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

### Requirement: 確認の画面
TUI の確認の画面は、開くときに head を読み直して GitHub の viewer を問い合わせ、viewer・push 先の URL (新しく作るか、進めるか)・base (remote 追跡の ref) とその oid・head とその oid・push するコミットの一覧・draft にするか (`D` で切り替え、既定はしない)・題・本文の全文・ローカルのスレッドの数 (agent との会話を含めて PR に載らないこと) と、そのうち解決していない数・最後に頼まれたあとのコミット (未レビュー) の数を出す (MUST)。
根拠: 実装で書く (design.md 3.7)。ローカルのスレッドの行は review-layout の design-local.md 7 章

#### Scenario: draft にして出す
- **WHEN** 確認の画面で `D` を押してから `y` を押す
- **THEN** 偽の GitHub に届く `createPullRequest` の `draft` が真になる (`D` を押さなければ偽)

#### Scenario: レビューしていないコミットがある
- **WHEN** エージェントが最後にレビューを頼んだあとにコミットを 1 つ積んだ状態で、確認の画面を開く
- **THEN** そのコミットが「未レビュー」の印つきで出て、「レビューしていないコミットが 1 件あります」と出る

#### Scenario: 未解決のスレッドがある
- **WHEN** ローカルのスレッドが 3 件 (うち 1 件は解決していない、agent との会話あり) ある状態で、確認の画面を開く
- **THEN** 「ローカルのスレッド 3 件 (agent との会話を含む) は PR に載りません ・ 未解決 1」と出て、承認はでき、承認して送ってもそのスレッドの書き込みと会話は偽の GitHub に届かない

### Requirement: 確認の画面を開かないとき
TUI は、`gh` がない・ログインしていない、push 先の URL が最初に `start_review` したときに記録した `owner/name` を指さない、base の remote 追跡の ref がない、のどれかのときは、理由を出して「送るもの」の行を選べなくする (MUST)。つながらないとき・`gh` が使えないときも、終わっていない送り出しがあれば画面を手元の記録で開き、その行と `x` だけを使えるようにし、`y` を受けない。送り出しが無ければ理由だけを出して開かない。番がエージェントのときは、確かめて取り戻してから開ける (review-tui の「エージェントの番でも確かめて進める」)。PR を出したあとの `P` は、わけを 1 行出して「送るもの」を開く。
根拠: Issue #419 (send-all の design.md 2.4)、design.md 3.7・7.2、turn-return の design.md 4 章

#### Scenario: gh にログインしていない
- **WHEN** `gh auth token` が失敗する状態で、概要で `P` を押す
- **THEN** 「GitHub にログインしていません。`gh auth login` を実行してください」と出し、送り出しが無ければ画面を開かない

#### Scenario: remote が始めたときと違う
- **WHEN** `start_review` のあとに `git remote set-url origin` で別の `owner/name` を指すようにして、概要で `P` を押す
- **THEN** 「remote が始めたときと違います」と出し、push と PR を出す行を選べない

#### Scenario: 確認の画面を開いている間に渡される
- **WHEN** 確認の画面を開いている間に、別の TUI でその変更をエージェントに渡し、確認の画面で承認する
- **THEN** 「エージェントの番です」と断り、GitHub には何も届かない

#### Scenario: つながらないまま待ちをやめる
- **WHEN** 承認した 3 件が待ちのまま GitHub につながらない状態で `S` を押し、待ちの行で `x` を押して `y` で確かめる
- **THEN** 画面は手元の記録で開き、3 件とも捨てられ、下書きの文は残り、GitHub には何も届かない

### Requirement: 承認の base は GitHub の base と照らし合わせる
yugao は、確認の画面を開くときと push を送る直前に、承認の base (remote 追跡の ref。refspec のない bare ではローカルの base のブランチ) が GitHub にあるかを確かめる (MUST)。GitHub の base と同じか、手元の git でその祖先なら通し、GitHub の base が手元にないときは GitHub にその base のコミットがあるかを問い合わせる。手元の base に GitHub にないコミットがあれば、画面を開かず (送る前なら push を `held` にして)、`git fetch` して手元の base を GitHub の base に合わせるよう案内する。GitHub を読めないときは画面を開かず、送る前なら `pending` のまま次に確かめ直す。
根拠: 実装で書く (ADR 0100。差分・コミットの一覧・オブジェクトの確かめ・承認の指紋は base..head だけを見るが、push は base の GitHub にないコミットも送るため)

#### Scenario: 手元の base にだけコミットがある
- **WHEN** refspec のない bare の worktree で、手元の `main` に GitHub にないコミットを積み、その上の head で概要の `P` を押す
- **THEN** 「手元の base に、GitHub にないコミットがあります」と、`git fetch` して手元の base を GitHub の base に合わせることを出し、確認の画面を開かない。GitHub には何も届かない

#### Scenario: GitHub の base が先に進んでいる
- **WHEN** 手元で fetch していない間に、GitHub の `main` に他の人のコミットが入っていて、概要で `P` を押して承認して送る
- **THEN** 今までどおり確認の画面を開き、push と PR の作成が済む

### Requirement: 承認は内容に結ぶ
yugao は、確認の画面に出した値 (リポジトリ・push 先の URL・base のブランチと oid・head のブランチと oid・題・本文・draft・viewer) を承認に渡し、承認のトランザクションでそれらを今の DB と git の値と比べ、違えば積まずに画面を出し直す (MUST)。積むときはその値の指紋を記録し、送る直前に今の git (`rev-parse`・`remote get-url --push`) と DB から作り直した指紋と違えば送らずに `held` にする。送るときの viewer が承認したときと違うときも `held` にする。`held` の操作は、ユーザーが承認し直すか捨てるまで送らない。
根拠: 実装で書く (ADR 0100、aggregates.md の送り出しの操作の 2・3)

#### Scenario: 確認の画面を開いたあとに説明が変わる
- **WHEN** ユーザーが確認の画面を開いたあと、`y` を押す前に、エージェントが `update_description` で本文を変える
- **THEN** 何も積まず、「画面を開いたあとに内容が変わりました」と出て、新しい本文で画面が出し直される

#### Scenario: 承認のあとに push 先が変わる
- **WHEN** 承認して pending の間に `git remote set-url --push origin <別の URL>` をして、そのあとつながって送る
- **THEN** push もせず、操作は `held` になる

#### Scenario: 承認のあとにエージェントがコミットを足す
- **WHEN** ユーザーが承認し、送る前に (オフラインで pending の間に) エージェントがコミットを 1 つ積み、そのあとつながって送る
- **THEN** push も PR の作成もせず、操作は `held` になり、確認の画面に「承認したあとに内容が変わりました」と出る

### Requirement: push は承認した oid を fast-forward だけで送る
yugao は、push を `git push <remote> <承認した oid>:refs/heads/<ブランチ>` で行い、`--force` を付けない (MUST)。リモートのブランチが既に承認した oid なら送らずに済んだものとする。リモートが手元にないコミットを持っていて断られたら `failed` にし、「リモートのブランチに手元にないコミットがあります」と、取り込むか、自分で rebase したなら手で `--force-with-lease` してから承認し直すことを案内する。
根拠: 実装で書く (ADR 0102、design.md 7 章)

#### Scenario: 他の人がブランチに push していた
- **WHEN** リモートの `feat/x` に手元にないコミットがある状態で、承認して送る
- **THEN** リモートの `feat/x` は変わらず、push の操作は `failed` で、PR は作られない

### Requirement: PR を作り、変更に結ぶ
yugao は、push が済んだあと、リモートのブランチが承認した oid のままであることを確かめてから (違えば `held`)、本文の末尾に印 `<!-- yugao:op=<乱数 22 字> -->` を付けて PR を作り、作れたら同じトランザクションで操作を済ませ、変更に PR の番号・node id・URL を書いて状態を `published` にする (MUST)。本文の中にある印の形の文字列は、送る前に取り除く。
根拠: 実装で書く (design.md 7 章、aggregates.md の送り出しの操作の 6)

#### Scenario: 承認して PR を出す
- **WHEN** リモートにブランチがない状態で、確認の画面で `y` を押す
- **THEN** bare リポジトリに承認した oid のブランチができ、偽の GitHub に `createPullRequest` が 1 本届き、一覧に `✓ PR #<番号>` と出る

#### Scenario: push のあとにブランチが進む
- **WHEN** push が済んだあと、PR を作る前に、他の人がリモートのブランチにコミットを足す
- **THEN** PR を作らず、作成の操作は `held` になる

#### Scenario: 本文に偽の印
- **WHEN** 説明に `<!-- yugao:op=aaaaaaaaaaaaaaaaaaaaaa -->` を含む変更を承認して送る
- **THEN** 偽の GitHub に届く本文には、印がちょうど 1 つ (この操作のもの) だけ末尾にある

### Requirement: 送れたか分からない PR の作成は照合する
yugao は、PR の作成の応答が分からない (切れた・タイムアウト・200 で型のないエラー) とき、再送する前に、同じ head のブランチの PR のうち、作った人が viewer で、base が同じで、本文の末尾が印のものを探し、見つかればそれを作れたものとし、探し切って見つからず最初に送ってから 1 分たっていれば再送し、探し切れなければ次に回す (MUST)。照合の印 (`verify`) の付いた作成は、ユーザーが `failed` から「もう一度」にしたときも印を残し、指紋と viewer の確かめより先に、必ず照合から始める。照合と「既に PR がある」と断られたときは、同じ変更のどれかの作成の操作 (捨てたものを含む) の印を持つ PR を探す。届いていないと分かった失敗は、試した回数に数えない。合わせて 5 回で `failed` にする。
根拠: 実装で書く (design.md 7 章、asagao の照合)

#### Scenario: 作ってから応答が切れる
- **WHEN** 偽の GitHub が PR を作ってから接続を切り、そのあと TUI で `r` を押す
- **THEN** 偽の GitHub に `createPullRequest` は 1 本だけ届き、変更はその PR に結ばれる

#### Scenario: 分からないまま失敗にした作成をもう一度
- **WHEN** 応答が切れて照合の印が付いた作成が、照合の失敗をくり返して `failed` になり、ユーザーが「もう一度」を選ぶ (偽の GitHub には PR がある)
- **THEN** `createPullRequest` は送られず、照合で見つけた PR に結ばれる

#### Scenario: 応答が切れたあとに本文が変わる
- **WHEN** 偽の GitHub が PR を作ってから接続を切り、そのあとエージェントが説明を変えてから TUI で `ctrl+r` を押す
- **THEN** 照合でその PR が見つかって変更に結ばれ、作成の操作は `held` にならない

#### Scenario: 承認し直す前の操作が作った PR
- **WHEN** 応答が切れた作成を、照合の前にユーザーが捨てて承認し直し、新しい作成が「既に PR がある」と断られる (その PR の本文の末尾は捨てた操作の印)
- **THEN** その PR を変更に結び、新しい作成の操作は `done` になる

#### Scenario: 印のない既存の PR
- **WHEN** 同じブランチに、ユーザーがブラウザで作った PR (印なし) がある状態で承認して送り、GitHub が「既に PR がある」と断る
- **THEN** 操作は `failed` になり、「既に PR #<番号> があります」と出て、変更は結ばれない

### Requirement: 送る順番と中断からの回復
yugao は、1 つの変更の承認済みの操作を、承認をまたいで決まった順 (「待つ相手が届いたものから送る」) に 1 つずつ送り、送るのは 1 つのプロセスだけにする (MUST)。送っている途中・待ち・照合中の操作がある変更には、新しい承認を作らない。承認し直すときは、古い承認の残りを捨てて (`discarded`) から新しい承認を作る。ただし、PR が全部できて GitHub の stack に入れる所だけが残った操作は、捨てずに残す (「stack に足す所だけが残ったら、そこだけをやり直す」)。送っている途中でプロセスが終わった操作は、次に送る前に照合の印を付けて未送信に戻す。TUI を起動したときと `r` で、承認済みで指紋の合う未送信の操作を送る。
根拠: Issue #419 (send-all の design-approve.md 4 章)、aggregates.md の送り出しの操作の 4・7、stack-add-one の design.md 5.3

#### Scenario: push の途中で落ちる
- **WHEN** push の操作が `sending` のままプロセスが終わり、TUI を起動し直す
- **THEN** push の操作はリモートの oid を確かめてから済み、そのあと PR が 1 つだけ作られる

#### Scenario: 2 つの TUI から承認する
- **WHEN** 2 つの TUI で同じ変更の確認の画面を開き、両方で `y` を押す
- **THEN** 承認は 1 つだけ積まれ、もう一方は「送り出しの操作が終わっていません」で断られ、PR は 1 つだけ作られる

#### Scenario: stack に足す所だけが残っている
- **WHEN** PR が全部できて stack に足す所だけが失敗した変更で、返信を承認する
- **THEN** 返信の承認が作られ、stack に足す操作は `failed` のまま残る

### Requirement: 承認に署名し、送る前に確かめる
yugao は、承認で積む操作の行の変わらない列 (指紋と payload を含む) に、ホストだけが持つ鍵 (`$XDG_CONFIG_HOME/yugao/approval.key`、リポジトリの外、0600) で HMAC-SHA256 の署名を付け、送る前 (承認の直後・起動時・`ctrl+r`・`r`) に、照合を含むほかの何よりも先に確かめる (MUST)。署名が合わない・無い操作は送らずに `held` にし、TUI に「承認の署名が合いません」とわけを出す。鍵がシンボリックリンク・持ち主が違う・権限が 0600 でない・リポジトリの中にあるときは、鍵を使わない。
根拠: 実装で書く (ADR 0100 の 7、design.md 7.5。sbx の sandbox は `.git/yugao/yugao.db` を書けるため)

#### Scenario: DB に書き足した承認は送らない
- **WHEN** TUI を通さずに、store の outbox に指紋の合う `push_branch` と `create_pr` の行を `pending` で書き足し、TUI を起動する
- **THEN** push も PR の作成もせず、操作は `held` になり、概要に「承認の署名が合いません」と出る

#### Scenario: 承認したあとに payload を書き換える
- **WHEN** ユーザーが承認したあと、送る前に、store の `create_pr` の行の payload の本文を書き換えて、つながって送る
- **THEN** PR を作らず、操作は `held` になる

### Requirement: push のときに動くものを見せて、承認に含める
TUI の確認の画面は、push のときに動くフック (`core.hooksPath` の先を含む `pre-push`・`reference-transaction` の、パス・大きさ・SHA-256) と、コマンドを動かす・送り先を変える git の設定 (`core.sshCommand`・`credential.*`・`url.*.insteadOf` など) を、どこで決まっているか (scope とファイル) と一緒に出し、リポジトリの中で決まっているものに印を付ける (MUST)。どのリポジトリにもある値は、見せ方だけ印を付けずに最後に出す (下の Scenario)。この一覧の digest を承認の指紋に含め、承認のあとに変われば送らずに `held` にする。
根拠: 実装で書く (ADR 0100 の 8、design.md 3.7・7.5)

#### Scenario: pre-push フックがある
- **WHEN** リポジトリの `.git/hooks/pre-push` に実行できるフックがある状態で、確認の画面を開く
- **THEN** 「push のときに動くもの」にそのフックのパスが「リポジトリの中」の印つきで出る

#### Scenario: clone したままの remote の設定
- **WHEN** `.git/config` に clone したときの `remote.origin.url` (push 先と同じ) と既定の `remote.origin.fetch` だけがある状態で、確認の画面を開く
- **THEN** 2 つは (リポジトリの外の `include.*`・`includeIf.*` と同じく) 「ふつうの設定」として印なしで最後に出て、どちらかを書き換えると印つきで先頭に出る。一覧と指紋には入り、承認のあとに書き換えれば `held` になる

#### Scenario: 承認のあとにフックが足される
- **WHEN** 承認して pending の間に `.git/hooks/pre-push` を作り、そのあとつながって送る
- **THEN** push もせず (フックは動かず)、操作は `held` になり、「push のときに動くもの」が変わったと出る

#### Scenario: 承認のあとに insteadOf が足される
- **WHEN** 承認して pending の間に、リポジトリの `.git/config` に `url.<別の URL>.pushInsteadOf` を足し、そのあとつながって送る
- **THEN** push もせず、操作は `held` になる

### Requirement: 返信を送る確認の画面
「送るもの」は、自分の PR では開くときに取り込み・head の読み直し・viewer とレビュアーの名前の問い合わせ・`git ls-remote` をし、viewer・push するコミット (未レビューの印つき) と push のときに動くもの・送る返信の全文・解決するスレッド・レビューを頼む候補 (ユーザーとチーム)・注意を出す (MUST)。手元の head が GitHub の head より先なら push の行を出し、人は外せる (「push を外して返信を送る」)。PR の結び付きの署名が合わない・PR が開いていない・GitHub のブランチに手元にないコミットがある・選べるものも push するものもない、のどれかのときは、返信などの行を選べない (`held`・`failed` は承認し直しとして選べる)。何も選ばない `y` と、21 以上の操作は積まない。
根拠: 実装で書く (第 2 段階の design 5.4、request-reviewers の design 5.3・9.2、#254)

#### Scenario: 選んだものだけを送る
- **WHEN** 返信の下書きが 3 つあり、そのうち 2 つを `a` で送るに入れてから `S` を押す
- **THEN** 2 つが選ばれた状態で出て、残りの agent の案の 1 つは「見ていない」で外れて出る

#### Scenario: 多すぎる
- **WHEN** 送るに入れた返信が 21 ある状態で、確認の画面で `y` を押す
- **THEN** 「一度に送れるのは 20 までです」と出て、何も積まない

#### Scenario: チームにだけ頼む
- **WHEN** 送るに入れた返信がなく、エージェントの案に `<owner>/core` がある、draft でない `published` の変更で `S` を押して `y` を押す
- **THEN** 偽の GitHub に `requestReviews` (teamIds に core の id) だけが届く

#### Scenario: エージェントの番で送る
- **WHEN** 番がエージェントの `published` の変更で `S` を押し、取り戻す確認で `y` を押す
- **THEN** 番がユーザーになってから画面が開く。`n` なら番はそのままで、題と本文か artifact があるときだけ、それだけを選べる画面が開く

### Requirement: 確認の画面の初めの選択と見せ方
返信を送る確認の画面は、返信は送るに入れた下書きで、今の中身を見たもの、解決は送るときに解決を選んだスレッドのうち、画面を開くときに GitHub から読んだ最初のコメントの書き手が viewer で、その id が手元の記録と同じスレッドを初めに選び、レビューの再依頼は、変更の依頼かコメントのレビューをした関係者のうち、この承認を送ったあとにその人のスレッドに未対応が残らない人だけを初めに選ぶ (MUST)。案は draft でなければ選び、設定の候補は選ばない。今頼まれている人とチームは灰色で「頼み済み」と出して選べない。画面での入れ外しは DB の選びと案を変えない。返信の本文は、書き手に関わらず全文を生の文字で既定にして出し (`m` で整形)、GitHub の画面で見えない部分 (リンクの参照の定義・HTML のコメント・`<details>`) と github.com でない画像の URL に印を付ける。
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
yugao は、返信を送る承認の操作を、push (入れたときだけ) → スレッドへの返信 → PR へのコメント (会話のスレッドの返信) → スレッドの解決 → レビューの再依頼 の順に、1 秒以上あけて送る (MUST)。push を入れたら全部が push を待ち、返信どうしは互いに待たない。修正コミットが付く返信は、そのコミットが GitHub に無ければ push と一緒にしか承認できない。返信の本文は、下書きの本文 (中の印の形の文字列を除く)・修正コミットのリンク・印をつないだもので、リンクは PR の結び付きと oid から yugao が作る。送れた結果の記録は、変更が閉じていても、取り込みが先に同じコメントを入れていても失敗しない。
根拠: Issue #419 (send-all の design-approve.md 4 章)

#### Scenario: 直して返して解決して頼む
- **WHEN** 修正コミットを 1 つ積み、そのスレッドへの返信と解決と octocat への再依頼を承認する
- **THEN** 偽の GitHub に push → `addPullRequestReviewThreadReply` → `resolveReviewThread` → `requestReviews` の順に届き、返信の本文の末尾に修正コミットの URL と印がある

#### Scenario: push が断られる
- **WHEN** リモートのブランチに手元にないコミットがある状態で、push を入れて返信を承認して送る
- **THEN** push は `failed` になり、返信・解決・再依頼は「push が届いていない」保留になって届かない

#### Scenario: push を外して返信だけを送る
- **WHEN** 手元のコミットが先の自分の PR で push の行を外し、修正コミットの付かない返信だけを承認する
- **THEN** push は届かず、その返信だけが届く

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
TUI の merge の確認の画面は、開くときに取り込み、PR の結び付きの署名が合い、PR が開いていて draft でなく、番がユーザーで、手元と GitHub の head が同じで、終わっていない送り出しの操作がなく、変更の依頼が残っておらず、GitHub の merge の判定 (`mergeStateStatus`) が `CLEAN`・`HAS_HOOKS`・`UNSTABLE` (警告つき) のどれかのときだけ `y` を受け、そろわなければ画面にそろっていないものをすべて並べ、`y` を出さない (MUST)。判定が返らないときは、`mergeable = MERGEABLE` で、CI が成功か CI がなく、必須のレビューが残っていないときだけ `y` を受ける。方法はリポジトリが許すものから選べ、初めは squash (許されていなければ許されたものの先頭) にする。
根拠: 実装で書く (第 2 段階の design 5.5)

#### Scenario: 保護のルールで止まっている
- **WHEN** `mergeStateStatus` が `BLOCKED` の PR で `M` を押す
- **THEN** 画面に `y` は出ず、「保護のルールで止まっています」と出る

#### Scenario: 必須でない check だけが失敗
- **WHEN** `mergeStateStatus` が `UNSTABLE` の PR で `M` を押す
- **THEN** 確認の画面が「必須でない check が失敗しています」の警告つきで開き、`y` を受ける

#### Scenario: GitHub が計算中
- **WHEN** push の直後で `mergeStateStatus` が `UNKNOWN` の PR で `M` を押す
- **THEN** 画面に `y` は出ず、「GitHub が計算中です」と出る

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

### Requirement: Asana のタスクの URL を本文に入れる
TUI の確認の画面は、開くときに head のブランチを開いている worktree の一番上の `.asana.json` を読み、`task` の gid から yugao が作った `https://app.asana.com/0/0/<gid>` を、承認する本文の末尾に `Asana: <URL>` の行として入れた形で見せる (MUST)。`t` で外せ、もう一度押すと戻る。変更の説明 (`changes.body`) は書き換えない。説明にもう同じ gid の Asana の URL があるとき、足すと本文の上限を超えるときは足さずにわけを出す。head がどの worktree にも開いていないとき、`.asana.json` がないとき、`task` がないときは何も足さない。
根拠: 実装で書く (design.md 2・4・6 章)

#### Scenario: worktree の .asana.json から入れる
- **WHEN** head のブランチを開いている `.worktrees/feat-login` に `{"task": "1203455468597469"}` の `.asana.json` があり、確認の画面で `y` を押す
- **THEN** 偽の GitHub に届く `createPullRequest` の本文が、説明・空行・`Asana: https://app.asana.com/0/0/1203455468597469`・yugao の印の順になり、store の変更の説明は変わらない

#### Scenario: 外して出す
- **WHEN** 同じ状態で、確認の画面で `t` を押してから `y` を押す
- **THEN** 届く本文に `app.asana.com` が含まれない

#### Scenario: ほかの worktree のファイルは読まない
- **WHEN** head のブランチがどの worktree にも開いておらず、TUI を開いた worktree に `.asana.json` がある
- **THEN** 確認の画面に Asana の行は出ず、本文に URL は入らない

#### Scenario: head の worktree を確かめられない
- **WHEN** head のブランチが 2 つの worktree に開いている状態で、確認の画面を開く
- **THEN** 確認の画面は開き、「head の worktree を確かめられません」と出て、本文に URL は入らず、承認はできる

#### Scenario: もう入っている
- **WHEN** 変更の説明に `https://app.asana.com/0/123/1203455468597469` がある
- **THEN** 行は足されず、確認の画面に「本文にもう入っています」と出る

### Requirement: .asana.json を信用しない
yugao は `.asana.json` を sandbox のエージェントが書けるファイルとして扱い、シンボリックリンクでない・普通のファイル・持ち主が今の利用者・64 KiB 以下で、開いたあとも同じファイルで、正しい UTF-8 の JSON のオブジェクト 1 つ (キーは `project`・`section`・`task` だけ、値は文字列) で、`task` が 1〜32 桁の ASCII の数字のときだけ使う (MUST)。使うのは gid の数字だけで、ファイルの中の文字列を URL・本文・画面の文として使わない。使えないときは確認の画面に yugao の決まったわけだけを出し、確認の画面を開くことと承認は止めない。Asana には問い合わせない。
根拠: 実装で書く (design.md 3 章)

#### Scenario: シンボリックリンク
- **WHEN** `.asana.json` がほかのファイルへのシンボリックリンク
- **THEN** リンクの先は開かれず、確認の画面に「.asana.json を読めません」とわけが出て、本文に URL は入らない

#### Scenario: gid でない task
- **WHEN** `.asana.json` が `{"task": "https://evil.example/x"}`
- **THEN** 本文に URL は入らず、確認の画面に「task が gid の形ではありません」と出て、承認はできる

#### Scenario: FIFO
- **WHEN** `.asana.json` が FIFO
- **THEN** 確認の画面は待たずに開き、「.asana.json を読めません」と出る

### Requirement: Asana のタスクの URL を承認に結ぶ
yugao は、確認の画面で入れた (または外した) Asana のタスクの URL を承認の値として扱い、承認するときに `.asana.json` を読み直した値と違えば積まずに画面を出し直し、積むときは指紋と署名した payload に入れる (MUST)。送る直前は `.asana.json` を読み直さず、承認した値で本文を作る。URL を入れない承認の指紋と payload の署名は、この変更の前と同じ値にする。承認し直すときは、前の承認で外したことを引き継ぐ。
根拠: 実装で書く (design.md 5 章、ADR 0100)

#### Scenario: 画面を開いたあとに gid が変わる
- **WHEN** 確認の画面を開いたあとに `.asana.json` の `task` を別の gid に書き換え、`y` を押す
- **THEN** 何も積まずに確認の画面が出し直され、新しい gid の URL が出る

#### Scenario: 承認したあとにファイルが変わる
- **WHEN** 承認したあと、送る前に `.asana.json` を消す
- **THEN** 届く本文には承認した URL が入っている

#### Scenario: payload の URL を書き換える
- **WHEN** 承認したあと、送る前に DB の payload の `task_link` を別の URL に書き換える
- **THEN** 送らずに `held` になる

#### Scenario: 外して承認し直す
- **WHEN** `t` で外して承認した `create_pr` が `held` になり、承認し直す確認の画面を開く
- **THEN** Asana の行は「外しました」のままで、本文に URL は入っていない

#### Scenario: 前から積んである承認
- **WHEN** この変更の前のビルドで承認して積んだ `create_pr` を、この変更のビルドで送る
- **THEN** 指紋が合い、`held` にならずに送られる

### Requirement: PR を出す確認の画面でレビュアーを選ぶ
TUI の PR を出す確認の画面は「レビューを頼む」の段を出し、候補として、エージェントの案 (draft でなければ初めは選ぶ)・設定 `[review] reviewers` (初めは選ばない)・画面で `a` で打った名前 (選ぶ) を、ユーザーとチーム (`<org>/<slug>`) の区別と出どころの印をつけて並べる (MUST)。選んだものが 1 つ以上あれば、承認で push と PR の作成のあとに 3 つ目の操作 `request_reviews` を積み、PR の作成が済んでから送る。選ばなければ積む操作と、その指紋と署名は今と同じ。画面での入れ外しは DB の案を変えない。前のキーの `+` は、入力欄を開かずに `a` を案内する。
根拠: 実装で書く (design.md 2.2・4.4・5.2・9.1)、review-parity の design.md 1・2 章 (#277)

#### Scenario: 案のユーザーとチームに頼んで PR を出す
- **WHEN** エージェントが `octocat` と `<owner>/core` を案に置き、draft にしないまま「送るもの」で題と本文を読んで入れ、`y` を押す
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

### Requirement: 返信を下書きのレビューに積む送り方を選ぶ
返信を送る確認の画面は、送り方「すぐ送る」と「下書きのレビューに積む (pending)」を出し、初めは設定 `[review] send` (既定 `submit`) の値にし、`p` でその画面の間だけ切り替えられる (MUST)。送り方は承認の指紋に入る。pending のときは、viewer の pending review を探して、なければ `event` なしの `addPullRequestReview` で作り、返信を `addPullRequestReviewThreadReply` の `pullRequestReviewId` 付きで足し、PR の会話への返事は pending review の本文に置き、提出 (`submitPullRequestReview`) はしない。解決とレビューの依頼はすぐ送り、画面に「返信は Submit するまで相手に見えません」と注を出す。
根拠: 実装で書く (design.md 3・4 章、design-pending.md 1〜4 章)

#### Scenario: pending review がないときに積む
- **WHEN** viewer の pending review がない PR で、送り方を pending にして返信 2 つを承認する
- **THEN** 偽の GitHub に `event` のない `addPullRequestReview` が 1 回、`pullRequestReviewId` 付きの `addPullRequestReviewThreadReply` が 2 回届き、`submitPullRequestReview` は届かない

#### Scenario: 既にある pending review に足す
- **WHEN** viewer の pending review (コメント 2 件) がある PR で、pending の承認をする
- **THEN** 画面に「あり (コメント 2 件) → 足します」と出て、`addPullRequestReview` は届かず、返信はその pending review の id 付きで届く

#### Scenario: pending review があるときにすぐ送る
- **WHEN** viewer の pending review がある PR で、送り方をすぐ送るのまま行のスレッドへの返信を選んで `y` を押す
- **THEN** 「GitHub に下書きのレビューがあります」と出て承認されない (GitHub は `pullRequestReviewId` のない返信もその pending review に積むため)

#### Scenario: 承認のあとに pending review ができた
- **WHEN** すぐ送るで返信を承認したあと、送る前にブラウザで pending review が作られ、返信の応答の `pullRequestReview.state` が `PENDING` になる
- **THEN** 返信は一度だけ届き、下書きは積んだもの (`on_pending`) として記録され、「GitHub の下書きのレビューに積みました」と出る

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

### Requirement: pending の本文は作るときだけ置く
yugao は、pending のときの PR の会話への返事 (とほかの人の PR のレビューの本文) を、yugao が pending review を作る `addPullRequestReview` の `body` に印を付けて置き、`updatePullRequestReview` は送らない (MUST)。GitHub は本文なしで作った pending review に本文を置かせない (`Could not edit a review with a missing body.`) ため。本文の操作は、pending review と viewer の提出済みのレビューの本文でその操作の印を探し、あれば `done`、なければ `held` にする。確認の画面は、viewer の pending review が既にあるとき (本文が空でも) 本文の行を選べなくし、理由を出す。
根拠: 実装で書く (design-pending.md 3・4 章)、2026-12-06 の本物の GitHub での確認 (#37)

#### Scenario: 作るときに本文を付ける
- **WHEN** viewer の pending review がない PR で、送り方を pending にして会話の返事と返信を承認する
- **THEN** 偽の GitHub に `body` (末尾に印) 付きで `event` のない `addPullRequestReview` が 1 回届き、`updatePullRequestReview` は届かず、会話の返事の操作は `done` になる

#### Scenario: 本文が空の pending review
- **WHEN** 本文が空の viewer の pending review がある PR で、送り方を pending にする
- **THEN** 会話の返事の行は灰色で「GitHub の下書きのレビューに本文がないため、本文は積めません。本文は GitHub の画面で書いてください」と出て選べず、`updatePullRequestReview` は届かない

#### Scenario: 承認のあとにブラウザで pending review が作られた
- **WHEN** pending のときの会話の返事を承認したあと、送る前に本文が空の viewer の pending review がブラウザで作られる
- **THEN** `addPullRequestReview` も `updatePullRequestReview` も届かず、会話の返事の操作は同じ理由で `held` になる

#### Scenario: 前の承認の返事が本文にある
- **WHEN** 1 回目の承認で会話の返事 A を pending review の本文に置き、2 回目の承認で返事 B を積む
- **THEN** B の操作は `held` になり、B の下書きは `posted` にならない

#### Scenario: ユーザーが本文を書いた pending review
- **WHEN** pending review の本文が「途中」で、会話の返事を含めて承認しようとする
- **THEN** 会話の返事の行は灰色で選べず、`updatePullRequestReview` は届かない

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
yugao は、`review_pr` の承認に `resolve_thread` を積むのを、確認の画面を開くときと送る直前に GitHub から読んだ値で、最初のコメントの書き手が viewer で、かつその id が手元が前にそのスレッドの最初のコメントとして記録した id (`threads.gh_first_comment`、記録がなければ yugao が行のコメントとして送って記録したコメントの id) と同じスレッドだけにし、DB の選びや写しだけでは積まない (MUST)。最初のコメントが消されて viewer の返信が先頭になったスレッドは、記録と食い違うので解決を断り、理由を出す。行のコメントと本文がなく種類がコメントなら、`submit_review` なしで返信と解決だけを送れる。
根拠: 実装で書く (design-review.md 4.3)

#### Scenario: 他者のスレッドの解決を DB に書き足す
- **WHEN** store で他者が立てたスレッドの `resolve_on_send` を 1 にして確認の画面を開き、承認する
- **THEN** そのスレッドは灰色で選べず、`resolveReviewThread` は届かない

#### Scenario: 確かめて解決だけを送る
- **WHEN** 自分が立てたスレッドに「解決も」を選び、ほかに何も選ばずに承認する
- **THEN** `resolveReviewThread` だけが届き、`addPullRequestReview` は届かない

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
yugao は、次のときは「送るもの」の題と本文の行を選べなくし、わけをすべて出す (MUST): 案を作った後に GitHub で、案が変える欄が変わった。GitHub の題か本文に端末に出せない文字 (`\r\n` の `\r` を除く) がある。案が本文を変え、GitHub の本文が 65,536 バイトを超える。この変更の操作を送っている。PR が開いていないか、結び付きを確かめられない。ほかの種類の承認の保留や失敗では止めず、書き換えの保留や失敗は返信を止めない。書き換えの操作が終わっていない間は、merge の画面を進めない。
根拠: Issue #419 (send-all の design-approve.md 3 章)、pr-edit の design.md 4.2・4.5

#### Scenario: 案を作った後に GitHub で変わった
- **WHEN** 案を作った後に、偽の GitHub で PR の本文を書き換え、ユーザーが `E` を押す
- **THEN** 題と本文の行は選べず「案を作った後に GitHub で本文が変わりました」と出て、案を消さずに今の本文から書き直す道を出す

#### Scenario: 向きを変える文字を含む本文
- **WHEN** 偽の GitHub の PR の本文が U+202E を含み、本文を変える案がある
- **THEN** 題と本文の行は選べず、GitHub の本文に画面に出せない文字があるとわけを出す

#### Scenario: 保留の書き換えがある間の返信の画面
- **WHEN** この変更の `update_pr` が保留で、ユーザーが `S` を押す
- **THEN** 題と本文の行だけに保留のわけが出て、返信は選んで送れる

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

### Requirement: エージェントのレビューの案を初めの値にする
ほかの人の PR のレビューの確認の画面 (TUI の `S`・`approval show`・`yugao web`) は、変更の今の head に結ばれたエージェントの案があれば、その種類と送り方を初めの値にし、案の値の間は「agent の案」の印と理由を出す (MUST)。人が選んだ承認には印を付けない。案の種類が承認 (`APPROVE`) のときは、設定 `[review] approve_proposal` が有効な場合だけ初めの値にする。無効 (既定) なら初めの値にせずコメントのままにし、「agent は承認を勧めています」と注記して人が選ぶ。前の head への案と、あとにレビューを承認した案は初めの値にしない。画面を開いている間に案が変わっても、人が選んだ種類は変えない。
根拠: 実装で書く (review-proposal-web-picks の design.md 4・5 章)、Issue #303 (approve-proposal の design.md 2 章)

#### Scenario: エージェントの案が初めの値になる
- **WHEN** エージェントが今の head に `event: "REQUEST_CHANGES"`・`send_mode: "pending"` の案を置いてから、ユーザーが `S` を押す
- **THEN** 種類が「変更を求める」、送り方が pending で、両方に「agent の案」の印が出て、ユーザーが `y` を押すまで偽の GitHub に何も届かない

#### Scenario: 承認の案は初めの値にならない
- **WHEN** 設定が無いまま、エージェントが `event: "APPROVE"` の案を置いてから、ユーザーが `S` を押して種類を変えずに `y` を押す
- **THEN** 画面の種類はコメントで「agent は承認を勧めています」が出て、偽の GitHub に届く `event` は `COMMENT`

#### Scenario: 設定で許した承認の案
- **WHEN** `approve_proposal = true` で、エージェントが `event: "APPROVE"` の案を置いてから、ユーザーが `S` を押す
- **THEN** 種類は承認で、「agent の案」の印・「agent の案のまま承認します」・理由が出て、`y` を押すまで偽の GitHub に何も届かず、押すと `event` が `APPROVE` で届く

#### Scenario: 作者が push した後の案
- **WHEN** エージェントが `event: "REQUEST_CHANGES"` の案を置いた後に作者が push し、ユーザーが `S` を押す
- **THEN** 種類はコメントで、「前の head への agent の案があります (使っていません)」が出る

### Requirement: 送る前の確認は一覧と全文を出し、まとめて入れ外しできる
TUI は、「送るもの」の画面に、push・PR を出すこと・題と本文・返信・行のコメント・レビュー・解決・依頼・artifact を 1 つの一覧に種類・場所・書き手とともに並べ、選んだものの全文を途中で切らずに出し (長いときはスクロール)、`space` で 1 つ、`+` で見たもの全部 (注意のあるものを除く) を入れ、`-` で全部を外せるようにし、入れ外しは画面のメモリだけで DB を変えない (MUST)。承認のとき、人が外した自分の下書きだけを手元のメモにし、初めから外れていたものは一覧に残す。全文は生の文字を既定にし、GitHub の画面で見えない部分に印を付ける。`enter` で中身を全画面に開き、もう一度 `enter` で差分のその行に飛び、`S` か `H` で同じ選びと位置のまま戻る。承認の指紋・署名・照合は種類ごとの組み立てを使い、web の確認の画面にも同じ一覧と全文が出る。
根拠: Issue #419 (send-all の design.md 2 章)、tui-redesign の design-send.md 2 章

#### Scenario: 全部外して 1 つだけ送る
- **WHEN** 送る前の確認で `-` を押してから、1 つだけ `space` で入れて `y` で承認する
- **THEN** 偽の GitHub にはその 1 つだけが届き、外した人の下書きはローカルのメモとして残る

#### Scenario: web で外して承認する
- **WHEN** 同じ下書きを `yugao web` の確認の画面で外して承認する
- **THEN** TUI で外したときと同じく、外した下書きがローカルのメモになる

#### Scenario: 長い文を切らずに見る
- **WHEN** 31 行の行のコメントを選ぶ
- **THEN** 右の全文は 1 行目から出て、`ctrl+d` で 31 行目まで見え、途中に「…」で切った所が無い

#### Scenario: agent の提案を入れる
- **WHEN** 受け入れ待ちの agent の行のコメントを「送るもの」で終わりまで出し、`space` で入れて `y` で承認する
- **THEN** 承認と同じ Tx でその提案は受け入れたことになり、送った行の書き手は「agent → あなた」と記録される

#### Scenario: + は提案を入れない
- **WHEN** 見ていない提案が 2 つある「送るもの」で `-` のあとに `+` を押す
- **THEN** 見たものだけが入り、2 つの提案は外れたまま、store の選びは変わらない

### Requirement: 自分の PR の push を返事と一緒に承認する
TUI は、自分の PR で `@f` の結果を受け入れたとき、送る前の確認に push の行 (worktree・コミット・変わるファイル・差分の全文・注意の印・agent の申告) を出し、承認の中身に push する oid・ブランチ・コミットの一覧を含め、push → スレッドへの返事 → 解決にするの順で送る (MUST)。push は承認した oid を PR の head のブランチへ fast-forward だけで送り、push の前に PR の head が頼んだときから動いていないことを GitHub から読み直して確かめる。push のあとに head が承認した oid と違えば、返事と解決は送らずに保留にする。agent は push できない。
根拠: 実装で書く (design-send.md 2.3、design-agent.md 5.3)

#### Scenario: 作成者が先に push していた
- **WHEN** `@f` の結果を受け入れて承認したが、その前に PR の head が別のコミットに進んでいた
- **THEN** push も返事も送らず、「PR が先に進みました。@f を頼み直してください」と出る

#### Scenario: 承認と違う oid
- **WHEN** 承認のあとで worktree のブランチに別のコミットが足される
- **THEN** 承認した oid だけを push し、足されたコミットは送らない

### Requirement: PR を出す確認に対応案のあとのコミットと送るものを出す
TUI の PR を出す確認の画面は、push するコミットのうち、受け入れた対応案のあとに結ばれた修正コミットに、その対応案の版とスレッドを添え、注意を本文より前に出し、最後に送るもの (push するコミットの数・PR の作成と draft か・レビューを頼む人の数) を 1 行で出す (MUST)。対応案の印は `approval show --json` と `get_approval` のコミットにも出し、承認の指紋と署名には入れない。
根拠: #262 (カンプ 7)、local-canvas の design-publish.md 1 章

#### Scenario: どの案のあとのコミットか
- **WHEN** 対応案 v1 を受け入れたあとにコミット 9c55f6f が結ばれた変更で、確認の画面を開く
- **THEN** 9c55f6f の行に「対応案 v1 のあと」が出て、受け入れる前からあったコミットの行には出ない

#### Scenario: 送るものが選びに合わせて変わる
- **WHEN** コミットが 3 つの変更の確認の画面で、レビュアーを 2 人選び、`D` を押す
- **THEN** 最後の行に push 3 コミット・PR の作成 (draft)・レビューの依頼 2 が出る

### Requirement: PR を出したあとの概要に記録の見方と次に起きることを出す
TUI は、PR を出す承認の操作がすべて終わった自分の変更の概要に、承認した内容と GitHub の答えの記録の見方と、ローカルのスレッドの未解決と解決の数を出し、GitHub のスレッドが 1 つも無い間だけ、次に起きること (ダッシュボードのどこに出るか・コメントが届いたらどこに出るか・返事の送り方) を出す (MUST)。
根拠: #262 (カンプ 8)、local-canvas の design-publish.md 2 章

#### Scenario: 送った直後
- **WHEN** ローカルの未解決のスレッドが 1 件ある変更の PR を出し終えて、概要を見る
- **THEN** 記録の見方と「未解決 1 (PR には載せていません)」と「次に起きること」が出る

#### Scenario: コメントが届いたあと
- **WHEN** その PR に GitHub のスレッドが 1 つ取り込まれる
- **THEN** 「次に起きること」は出ない

### Requirement: merge の承認に片付けを入れて署名する
merge の確認の画面で選んだ片付け (worktree・ローカルのブランチ・`@f` の worktree・base の早送り・GitHub のブランチ) は、`merge_pr` の操作の payload に入れて指紋と署名に含める (MUST)。片付けを行う前に、merge の操作の署名を確かめ、merge の承認を捨てたときに入れる取り消し (`cleanup`) が無いことと、merge が GitHub で済んだこと (送ったプロセスは merge の答え、やり直しと `X` は GitHub から読んだ PR が `MERGED` で head が同じ) を確かめる。何を消すかは署名した payload からだけ読む。GitHub を読めなければ何も消さない。store の `merge_cleanups` は結果だけを持ち、パスを持たない。
根拠: pr-followup の design-merge.md 3.1 (#258)

#### Scenario: store に書き足しても消す先は増えない
- **WHEN** merge を worktree の片付けなしで承認したあと、store に別の worktree の片付けの行を書き足してから送る
- **THEN** merge のあとに worktree は 1 つも消えない

#### Scenario: 選びを変えると指紋が変わる
- **WHEN** 同じ head と方法で、worktree の片付けを入れた承認と外した承認の指紋を比べる
- **THEN** 指紋が違う

### Requirement: 片付けは merge を確かめてから、消してよいものだけを消す
片付けは merge の操作が `done` になったあとに、TUI か Web のプロセスで行い、MCP と CLI のプロセスでは行わない (MUST)。段ごとに条件付きの更新で `running` を取った 1 つのプロセスだけが行い、止まったあとの自動のやり直しは merge から 10 分の間だけ、その変更のリポジトリを開いているプロセスが行う。消してよいかの確かめに外れたら消さずに段を `kept` にしてわけの種類を書き、merge は戻さない。merge が失敗・保留したら何も消さない。
根拠: pr-followup の design-merge.md 3.2〜3.7 (#258)

#### Scenario: 未コミットの変更がある worktree
- **WHEN** worktree に未コミットの変更がある状態で、片付けを入れた merge を送る
- **THEN** merge はでき、worktree とローカルのブランチは残り、`merge_cleanups` の worktree の行は `kept`・`dirty`

#### Scenario: 捨てた merge の承認を store で済んだことにしても消さない
- **WHEN** 捨てた merge の承認の操作を store で `done` に書き換え、`merge_cleanups` に `pending` の行を書き足してから TUI で開く
- **THEN** worktree とブランチは消えない

#### Scenario: 同時のやり直し
- **WHEN** `pending` の片付けを、TUI 2 つと Web が同時にやり直そうとする
- **THEN** `git worktree remove` は 1 回だけ動き、記録は 1 つの結果になる

#### Scenario: merge に失敗したら何も消さない
- **WHEN** GitHub が merge を断る
- **THEN** worktree・ブランチは残り、`merge_cleanups` に行は無い

#### Scenario: シンボリックリンクの worktree
- **WHEN** payload の worktree のパスが、消す直前にほかのフォルダを指すシンボリックリンクに替わっている
- **THEN** 何も消さず、`outside` で残す

#### Scenario: 止まったあとのやり直しは人のプロセスだけ
- **WHEN** `pending` の片付けが残った store を、MCP の道具と TUI で順に開く
- **THEN** MCP では何も消さず、TUI で開いたときに確かめ直して消す

### Requirement: merge のあとに GitHub のブランチを消す
片付けで GitHub のブランチを選んだとき、merge の承認の 2 つ目の操作 `delete_branch` を、merge の操作が `done` になってから送る (MUST)。PR の head が同じリポジトリで、ブランチが base とリポジトリの既定のブランチでなく、今の oid が merge した head と同じで、そのブランチを base にする開いた PR が無いときだけ消す。もう無ければ `done`、ほかは消さずにわけを書き、merge は戻さない。リポジトリの `deleteBranchOnMerge` が真なら操作を積まない。
根拠: pr-followup の design-merge.md 4 章 (#258)

#### Scenario: ほかの PR の base になっているブランチ
- **WHEN** merge したブランチを base にする開いた PR がある
- **THEN** ブランチは消えず、`gh_branch` の行は `kept`・`other_pr_base`

#### Scenario: merge のあとに push されたブランチ
- **WHEN** merge のあと、消す前にそのブランチへ別のコミットが push されている
- **THEN** ブランチは消えず、`moved` で残る

### Requirement: worktree とローカルのブランチを消してよい条件
worktree は、リンクした worktree で・シンボリックリンクでなく・登録の置き場所の下で・payload のパスと同じで・HEAD が payload のブランチで merge した head かその祖先で・変更と未追跡のファイルが無く・無視されたファイルが無いか承認のときと同じ数と名前で・lock されておらず・この変更の頼みごとが作業中でなく・この変更に絞った 2 分以内の見張りの記録が無く・ほかの yugao の TUI が開いておらず・リポジトリの中にコマンドを動かす設定が無いときだけ、フックなしの `git worktree remove` で消す (MUST)。ローカルのブランチは確かめた oid で条件付きで消す。
根拠: pr-followup の design-merge.md 3.2〜3.4 (#258)

#### Scenario: 承認のあとに増えた無視されたファイル
- **WHEN** 無視されたファイル 1 個 (.env) を入れて承認したあと、送る前に .env.production が増える
- **THEN** worktree は消えず、`kept`・`ignored`

#### Scenario: レーン全体の見張りでは残さない
- **WHEN** レーン全体を見張る agent が 1 分前に待っていて、この変更に絞った見張りが無い
- **THEN** ほかの条件がそろえば worktree は消える

### Requirement: 片付けは確かめた設定だけで git を動かす
片付けは、設定を 1 回だけ読んで確かめ、worktree のファイルを見る git にはその確かめた設定だけを渡し、確かめたあとに書き足されたリポジトリの設定のコマンドを動かさない (MUST)。変更・未追跡・無視されたファイルは消す直前に見直し、`--force` は 1 回だけ付ける (git に見直させないため。lock された worktree は消えない)。
根拠: ADR 0118 (#258)

#### Scenario: 確かめている間に書き足された設定
- **WHEN** 片付けの確かめから削除までのどこかで、リポジトリの設定か属性にコマンドを動かすものが書き足される
- **THEN** そのコマンドは動かない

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
TUI は、「送るもの」で、返信の行の「送るときに解決も」を `t` で入れ外しし、外から開いて 1 秒の間は `t` を受けない (MUST)。`x` は何も変えずに `t` を案内する。
根拠: review-parity の design.md 1・2 章 (#277)

#### Scenario: 前のキーを押す
- **WHEN** 自分が立てたスレッドへの返信の行で `x` を押し、続けて `t` を押す
- **THEN** `x` では選びが変わらず「送るときに解決もするのは t です」と出て、`t` で「解決も」が選ばれる

### Requirement: 未解決の題と本文のスレッドがあれば承認の前に止める
TUI は、題か本文に未解決のスレッドがあれば、「送るもの」の PR を出す行と題と本文の行に件数の注意を出し、初めは外しておく (MUST)。人が注意の出た行を入れて `y` を押したら、もう 1 回は聞かない。画面を開いたあとにスレッドが付いたら、`y` で何も承認せずに読み直す。PR を出す注意は `approval show` と Web にも出す。件数は承認の指紋と署名に入れない。
根拠: Issue #419 (send-all の design.md 3.4)、body-threads の design.md 1 章の Q3

#### Scenario: 書いたあとの承認
- **WHEN** 本文に未解決のスレッドが 1 件ある変更で `S` を押し、題と本文の行を `space` で入れて `y` を押す
- **THEN** 開いたときは外れていて「未解決のスレッドが 1 件」と出て、`y` 1 回で送られる

#### Scenario: 解決したあとの承認
- **WHEN** そのスレッドを解決して「送るもの」に戻る
- **THEN** 注意が消え、問いを出さずに承認できる

### Requirement: 本文のやりとりのあとは確認の画面を読み直す
TUI は、確認の画面から開いた本文の画面から戻るたびに確認の画面を読み直し、読み終わるまで `y` と `c` を受けず、draft・レビュアー・Asana のリンクの選びを残す (MUST)。PR のあとに受け入れた書き換え案は、書き換えの確認の画面で承認するまで GitHub に送らない。
根拠: body-threads の design-screens.md 4・5 章 (#253)

#### Scenario: 受け入れて戻る
- **WHEN** PR を出す確認の画面で draft を選び、`c` で本文の画面を開いて書き換え案を受け入れ、戻って承認する
- **THEN** 確認の画面に新しい本文が出て、その本文の draft の PR が作られる

#### Scenario: PR のあとに受け入れる
- **WHEN** PR のあとの `E` の画面から `c` で本文の画面を開き、書き換え案を受け入れて戻る
- **THEN** 偽の GitHub には何も届かず、画面に差分が出て、`y` を押すと送られる

### Requirement: 承認の案を初めの値にする設定は利用者の config.toml だけで効く
yugao は `[review] approve_proposal` を利用者の `config.toml` からだけ読み、確認の画面を作るたびに読み直さなければならない (MUST)。ファイルをほかの人が書ける・読めない・誤りがある・道筋を確かめられない・道筋が登録したリポジトリか今のリポジトリの中にあるときは無効として扱い、設定が真なのに使わないわけを TUI と Web の確認の画面に出す。
根拠: Issue #303 (approve-proposal の design.md 1 章)

#### Scenario: ほかの人が書ける設定ファイル
- **WHEN** `approve_proposal = true` の `config.toml` が `g+w` で、`APPROVE` の案がある変更で `S` を押す
- **THEN** 種類はコメントで、設定を使っていないわけが出る

#### Scenario: リポジトリの中の設定ファイル
- **WHEN** `config.toml` が、登録したリポジトリの中のファイルへのリンクになっている (そのファイルに、多すぎて断られる `[mcp] repos` があってもなくても)
- **THEN** `APPROVE` の案は初めの値にならず、わけが出る

#### Scenario: 設定を切る
- **WHEN** TUI を動かしたまま `approve_proposal` を `false` に書き換えて `S` を押す
- **THEN** 起動し直さなくても `APPROVE` の案は初めの値にならない

### Requirement: 案のままの承認は見せた案と同じときだけ送る
人が種類を選ばず案のまま `APPROVE` で承認するとき、yugao は承認のトランザクションの中で案を読み直し、画面に見せた案 (種類・送り方・理由・書き手・時刻) と同じで、まだ使える案であり、設定も有効なままのときだけ承認しなければならない (MUST)。違えば何も承認しない。確認の画面を読み直して案が変わっていたら、種類をコメントに戻して知らせる。人が選んだ `APPROVE` と pending に積むときは比べない。TUI の `S` では、案のままの `APPROVE` が出てから 1 秒は承認を受けない。
根拠: Issue #303 (approve-proposal の design.md 3 章)

#### Scenario: 画面を開いている間に書き換わる
- **WHEN** 案のままの `APPROVE` の画面を開いている間に案の理由が store で書き換わり、ユーザーが `y` を押す
- **THEN** 承認されず、偽の GitHub に何も届かない

#### Scenario: 案の取り下げ
- **WHEN** 案のままの `APPROVE` の画面を開いている間に、エージェントが `propose_review` の `discard: true` で案を消し、ユーザーが `y` を押す
- **THEN** 承認されず、読み直した画面の種類はコメントになる

#### Scenario: 画面の読み直しで古くなる
- **WHEN** 案のままの `APPROVE` の画面で下書きを直し、その読み直しで作者の push を取り込む
- **THEN** 種類はコメントに戻り、戻したことが `v` を押すまで種類の行の下に出る

#### Scenario: すぐに y を押す
- **WHEN** 案のままの `APPROVE` の画面が出てから 1 秒たたないうちに `y` を押す
- **THEN** 承認されず、待つように出て、1 秒たってからの `y` で送られる

#### Scenario: 失敗のあとの新しい案
- **WHEN** 送り出しが失敗したあとに `APPROVE` の案が置かれ、ユーザーが承認し直しの画面を開く
- **THEN** 設定が有効でも種類は承認にならない

#### Scenario: 自分で選んだ承認
- **WHEN** ユーザーが `v` で `APPROVE` を選んだあとに案が書き換わり、`y` を押す
- **THEN** 今までどおり `APPROVE` で届く

### Requirement: 見せていない取り下げの提案があれば承認しない
yugao は、ほかの人の PR のレビューを送る画面で、取り下げの提案がある行に印と理由を出し、「送るもの」ではその行を初めは外しておく (MUST)。承認のトランザクションで、画面の行のコメント (外したものを含む) に、画面が見せたものと違う提案が付いていれば、何も積まずに内容が変わったと知らせる。TUI・Web の承認で同じにする。TUI は、人が提案のある行を入れて `y` を押したら、もう 1 回は聞かない。Web は行の印と注意に出す。失敗した送り出しをもう一度送る操作は、その下書きに答えていない提案があれば断る。
根拠: Issue #419 (send-all の design.md 3.4)、withdraw-accepted の design.md 5 章 (#318)

#### Scenario: 開いている間に提案が付く
- **WHEN** 確認の画面を開いたあと、行のコメントに agent が取り下げを提案し、人が承認する (その行を入れていても、外していても)
- **THEN** 偽の GitHub には何も届かず、内容が変わったと知らせ、開き直した画面のその行に印が出る

#### Scenario: 提案のある行を送る
- **WHEN** 提案のある 1 件を `space` で入れて `y` を 1 回押す
- **THEN** その行も送られ、概要の件数の注意が消える

#### Scenario: 確かめでやめる
- **WHEN** 提案のある 1 件を `space` で入れたあと、もう一度 `space` で外して `esc` で閉じる
- **THEN** 何も積まれず、その下書きは残る

#### Scenario: 画面からまとめて取り下げる
- **WHEN** 提案が 2 件ある確認の画面で `w` を押す
- **THEN** 2 件が一覧から消え、ほかの行の入れ外しと送り方・種類はそのまま残る

#### Scenario: 失敗した送り出しに提案が付く
- **WHEN** GitHub に断られて送り出しが失敗した下書きに agent が取り下げを提案し、人が概要で `r` を押す
- **THEN** 偽の GitHub には何も届かず、残すか取り下げるかを決めるよう知らせる

### Requirement: artifact を付ける確かめの画面
yugao は、開いた・fork でない自分の PR の変更について、案を「送るもの」の「artifact」の行に出し、その中身に、GitHub から読んだ PR と、同じ名前で viewer が作った artifact (before)、送る名前・種類・本文・結ぶコミット (読んだ head)、新しく付けるか置き換えるか、案の書き手を見せる (MUST)。artifacts の画面の案の上の `enter` は、「送るもの」をその案の行で開く。本文は生の文字を既定にし、整えた表示・全文で終わりまで出しても見たことにしない。案は初めは選ばず、終わりまで見て入れたものだけを送る。
根拠: Issue #387 (pr-artifacts の design-write.md 4 章)、Issue #419 (send-all の design.md 2.7)

#### Scenario: 新しく作る案
- **WHEN** GitHub に同じ名前の artifact が無い案を選んで `enter` を押す
- **THEN** 「送るもの」がその案の行で開き、「新しく付ける」と、今の head に結ぶことと、本文の全文が生の文字で出る

#### Scenario: 見ていない案は送らない
- **WHEN** 案の行を開いただけで、入れずに `y` を押す
- **THEN** 案は承認されず、偽の GitHub には何も届かない

#### Scenario: ほかの人の同じ名前の artifact
- **WHEN** ほかの人が作った同じ名前の artifact だけが GitHub にある案を選ぶ
- **THEN** 「新しく付ける」と出て、ほかの人の artifact は置き換えの相手にならない

### Requirement: artifact を付ける確かめの画面を開かないとき
yugao は、次のときは「送るもの」の artifact の行を選べないものとして出す: 大文字と小文字・正規化・空白をそろえると同じ名前の、viewer が作った (数の id で決める) artifact が 2 つ以上あるか文字列の違うものがある・before が案の見ていた版と違う・before の種類が Markdown でない・before が 65,536 バイトを超えるか端末に出せない文字を含む・一覧を読み切れない・送るものが before と同じ・PR が開いていないか作者が viewer でない。選べないときは、わけをすべて行の下と中身に出す (MUST)。保留・失敗の `put_artifact` は、返信・merge・書き換えの画面も、変更を閉じること (GitHub で merge されたときの取り込みを含む)・base を合わせることも止めない。
根拠: Issue #387 (pr-artifacts の design-write.md 4 章)、Issue #419 (send-all の design.md 2.7)

#### Scenario: 案の後に GitHub で変わった
- **WHEN** 自分の artifact を置き換える案を置いたあと、偽の GitHub でその artifact の本文を変え、案を選んで `enter` を押す
- **THEN** 行は選べず「案を作った後に GitHub で変わりました」と出て、案は残る

#### Scenario: 大文字だけ違う自分の artifact
- **WHEN** GitHub に自分の `Test-Report` があり、名前 `test-report` の案を選ぶ
- **THEN** 行は選べず、よく似た名前の自分の artifact があると出る

#### Scenario: 失敗した artifact があっても返信できる
- **WHEN** `put_artifact` が 404 で失敗したままの変更で「送るもの」を開き、artifact の行を外して返信を承認する
- **THEN** 返信が届き、失敗した `put_artifact` と案は残る

#### Scenario: 失敗した artifact があっても merge できる
- **WHEN** `put_artifact` が失敗したままの、条件のそろった変更で、merge の画面を開いて承認する
- **THEN** merge が届き、失敗した `put_artifact` と案は残る

#### Scenario: ほかの人が直した自分の artifact を置き換える
- **WHEN** viewer が作ってほかの人が最後に直した artifact を取り込み、同じ名前の案を置いて選ぶ
- **THEN** 行を選べて、ほかの人が直した版を置き換えるという注意が出る

### Requirement: artifact の承認は内容に結ぶ
yugao は、artifact を付ける承認 (`artifact_pr`、操作 `put_artifact`) の指紋に、リポジトリ・PR の番号と node id・viewer の node id と数の id・名前・種類・before (有無・番号・本文の SHA-256・結んだコミット)・送る本文・結ぶコミット・案の書き手を入れ、承認の鍵で署名する (MUST)。承認は `user:tui` だけができ、承認の組と `yugao web` では承認できない。
根拠: Issue #387 (pr-artifacts の design-write.md 5・6 章)

#### Scenario: 承認すると 1 回だけ届く
- **WHEN** agent が置いた案をユーザーが TUI で承認する
- **THEN** 偽の GitHub に `PUT` が 1 回だけ届き、artifact の名前・本文・コミットが画面のとおりになる

#### Scenario: 組に入れようとする
- **WHEN** agent が `group_approvals` に `artifact_pr` の件を渡す
- **THEN** 断られ、組はできない

### Requirement: artifact を送る直前に照合する
yugao は、`put_artifact` を送る直前に PR・viewer・artifacts を読み直し、指紋か署名が合わない・承認の後に案が変わった・PR が開いていない・変更を yugao で閉じた・viewer が違う・よく似た名前の自分の artifact が 2 つ以上あるか文字列が違うときは、送らずに保留にする。次に、同じ名前の自分の artifact が送る本文と結ぶコミットになっていれば、送らずに済みにする。そのあと、head が結ぶコミットと違う・同じ名前の自分の artifact が before と違うときは、送らずに保留にする。送るのは api.github.com への `PUT` 1 回 (MUST) で、結ぶコミットを必ず渡し、応答の名前・番号・作った人・本文・コミットが合わなければ保留にする。
根拠: Issue #387 (pr-artifacts の design-write.md 6 章)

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

#### Scenario: 届いたあとに push された
- **WHEN** 偽の GitHub が `PUT` を受けて応答を切ったあと、PR の head が進み、送り出しをもう一度動かす
- **THEN** `PUT` は 2 回目は届かず、操作は `done` になる

#### Scenario: preview を有効にしていない
- **WHEN** 偽の GitHub が `PUT` に 404 を返す
- **THEN** 操作は `failed` になり、Feature preview を確かめる案内が出て、案は残る

### Requirement: 下の段から順に 2 枚以上の PR を 1 回の承認で出す
PR を出す段の下に、まだ PR を出していない自分の段があるとき、下から順にその段までを 1 つの確認にまとめる (MUST)。承認は、全部の段の中身を開いて見たあとの 1 回で、段の並びを持つ 1 つの操作に掛かる (MUST)。どれかの段の中身が変われば、承認は外れる (MUST)。上の段は、GitHub の下のブランチが承認した commit であることを確かめてから出す (MUST)。
根拠: stacked-prs の design-github.md 4 章

#### Scenario: 見ていない段があると承認しない
- **WHEN** 2 枚を出す確認で、2 枚目の中身を見ないまま承認のキーを押す
- **THEN** 承認されず、2 枚目の中身が開く

#### Scenario: 2 枚を出す
- **WHEN** 2 枚とも見てから承認する
- **THEN** 下の段の PR が先にでき、上の段の PR はそのブランチを base にしてできる

### Requirement: 途中で失敗したら止め、出せた PR を残す
下から順に送る途中で失敗したら、そこで止め、出せた PR は残し、残りは続きから送れる (MUST)。やり直しても同じ PR を 2 つ作らない (MUST)。
根拠: stacked-prs の design-github.md 4.3

#### Scenario: 2 枚目の push が失敗する
- **WHEN** 1 枚目の PR ができたあと、2 枚目の push が失敗する
- **THEN** 1 枚目の PR は残り、2 枚目より上は送られず、続きからもう一度送れる

### Requirement: 2 枚以上を出すときは GitHub の stack にする
2 枚以上を出す確認は、初めから「GitHub の stack にする」を選んでおき、ユーザーが外せる (MUST)。ただし、いちばん上の変更に、stack にしないというエージェントの案があれば、案であることを出して初めは外しておく (MUST)。stack にできなかったときは、PR を残して base でつないだだけの重なりとして見せ、stack にする操作だけをもう一度送れる (MUST)。
根拠: stacked-prs の design-github.md 4.2・4.3、stack-add-one の design-agent.md 3 章

#### Scenario: stack を作れない
- **WHEN** PR は 2 枚ともできたが、GitHub が stack を作るのを断る
- **THEN** 2 枚の PR は開いたまま残り、点線でつながって見え、stack にする操作が失敗として残る

#### Scenario: stack にしない案がある
- **WHEN** エージェントが `none` の案を置いた変更を、下の PR の無い段と一緒に 2 枚で出す確認を開く
- **THEN** 「GitHub の stack にする」は外れて出て、エージェントの案であることが見え、ユーザーが入れられる

### Requirement: 勧められたレビュアーは draft でなければ初めに選ぶ
「送るもの」は、エージェントが案として勧めたレビュアーを、PR が draft なら外し、draft でなければ選んだ状態で出す (MUST)。PR を出す前は `D` の選びで決める。draft かどうかが変わったら、人がまだ入れ外ししていない人だけを合わせて変える。未対応が残る人は選ばず、頼み済みの人は選べない。まとめて頼まれたほかの PR では、依頼が組に入っているときだけ選ぶ。行には、エージェントの勧めであることと、相手に知らせが届くことを出し、`y` の件数に含める。
根拠: Issue #419 (send-all の design.md 3.3・5 章の 8)

#### Scenario: draft でない
- **WHEN** エージェントが `octocat` を勧めた、draft でない PR で `S` を押す
- **THEN** `octocat` の行は選ばれていて、勧めであることと知らせが届くことが出て、件数に入っている

#### Scenario: draft
- **WHEN** 同じ案のある draft の PR で `S` を押し、何も変えずに `y` を押す
- **THEN** `octocat` は外れて出て、`requestReviews` は届かない

#### Scenario: D で切り替える
- **WHEN** PR を出す前の画面で、選ばれている `octocat` に触らずに `D` で draft にし、もう一度 `D` を押す
- **THEN** `octocat` は外れ、もう一度で選ばれた状態に戻る

#### Scenario: 触ったあとに切り替える
- **WHEN** `D` で draft にしたあと `octocat` を `space` で入れ、`D` を 2 回押す
- **THEN** `octocat` は選ばれたまま変わらない

#### Scenario: 未対応が残る人
- **WHEN** draft でない PR で、エージェントが勧めた `octocat` のスレッドに、送ったあとも未対応が 1 件残る
- **THEN** `octocat` は外れて出て、「未対応が 1 件残る」と添えられる

### Requirement: 送っている間も「送るもの」を開ける
`pending`・`sending`・照合中の操作があるときも、「送るもの」は開く (MUST)。どの行も選べず、`y` を受けず、進み具合と、待ちをやめる `x` だけを出す。
根拠: Issue #419 (send-all の design-approve.md 3 章)

#### Scenario: 閉じてから戻る
- **WHEN** 7 件を承認して送っている間に `esc` で閉じ、`S` を押す
- **THEN** 同じ画面が開いて進み具合が出て、`space` も `y` も受けない

### Requirement: push を外して返信を送る
「送るもの」は、手元の head が先でも push の行を外せ、外したときは、GitHub に無い修正コミットが付く返信を選べなくしてわけを出す (MUST)。番がエージェントのときは、番を問わず送れる題と本文と artifact のほかを選べなくする。
根拠: Issue #419 (send-all の design.md 2.2・3.4)

#### Scenario: 修正コミットの付く返信
- **WHEN** 修正コミットの付く返信と付かない返信がある画面で、push の行を外す
- **THEN** 付く返信は外れて「push と一緒に送れます」と出て、付かない返信だけを送れる

### Requirement: 送るものは 1 つの画面に並べる
TUI は、変更ごとに「送るもの」の画面を 1 つ持ち、その変更で GitHub にまだ送っていないものを、種類によらずすべて送る順に並べる (MUST)。`S`・ダッシュボードの「4 承認待ち」・`P`・`E`・artifacts の画面の `enter` は、どれもこの画面を開く (`P` などはその行にカーソルを置く)。PR を出す前・自分の PR・ほかの人の PR で、同じ形と同じキーにする。merge は状態だけを出し、この画面の `y` には入れない (MUST NOT)。手元だけのスレッドは、送らないものとして数だけを出す。
根拠: Issue #419 (send-all の design.md 1・2 章)

#### Scenario: 全部が並ぶ
- **WHEN** 自分の PR に、手元のコミット・返信の下書き・agent の題と本文の案・agent の artifact の案がある状態で `S` を押す
- **THEN** 4 つが 1 つの一覧に出て、書き手の印で見分けられる

#### Scenario: 近道
- **WHEN** 同じ状態で `E` を押す
- **THEN** 同じ画面が、題と本文の行にカーソルを置いて開く

#### Scenario: merge は入らない
- **WHEN** merge の条件がそろった PR で全部を選んで `y` を押す
- **THEN** 偽の GitHub に merge は届かない

### Requirement: 1 回の y で選んだものを全部承認する
TUI の「送るもの」の `y` は、選んだものの承認を種類ごとに作り、1 つの store の Tx で全部入れるか、何も入れない (MUST)。種類ごとの承認の指紋・署名・送る前の照合は変えない。`y` のあとに別の確認を出さない (MUST NOT)。画面を開いたあとに中身が変わっていれば、何も承認せずに読み直し、変わったものだけを「見ていない」に戻す。同じ画面が送った数・待ち・保留・失敗を出す。
根拠: Issue #419 (send-all の design-approve.md 2 章)

#### Scenario: 3 種類を 1 回で
- **WHEN** 返信・題と本文・artifact を選んで `y` を 1 回押す
- **THEN** `respond_pr`・`edit_pr`・`artifact_pr` の承認が同時に入り、3 つとも偽の GitHub に届く

#### Scenario: 1 つでも違えば入れない
- **WHEN** 画面を開いたあとに agent が題と本文の案を書き換え、`y` を押す
- **THEN** 承認は 1 つも入らず、題と本文の行だけが「見ていない」になる

#### Scenario: 2 つの TUI
- **WHEN** 2 つの TUI で同じ「送るもの」を開き、両方で `y` を押す
- **THEN** 承認は 1 組だけ入り、GitHub に同じものは 2 つ届かない

### Requirement: 見ていないものは承認できない
yugao は、送る文・push・push のときに動くもの (ふつうの設定のほかがあるとき)・agent の案のままのレビューの種類について、人が見た中身の指紋を承認の鍵で署名して残し、承認のトランザクションで、送る中身の指紋と同じ記録が無ければ全部を断る (MUST)。文は、終わりまで画面に出した状態で人が入れるキーを押すか、TUI で自分で書いて保存したときだけ、見たとする。push は、送る範囲の差分を開いたとき見たとし、push のときに動くものは、push の中身の画面でその一覧を出して入れたときだけ見たとする。書き手の欄は判断に使わない。記録は `user:tui` だけが書ける。署名の合わない記録は、見ていないとして扱う。
根拠: Issue #419 (send-all の design.md 3 章)・design-approve.md 1・2.2)

#### Scenario: 終わりまで出していない
- **WHEN** 画面に入りきらない agent の artifact の案の上で `space` を押す
- **THEN** 続きが出るだけで入らず、`y` を押しても送られない

#### Scenario: 見たあとに書き換わる
- **WHEN** agent の返信の案を差分で `a` で入れたあと、agent が本文を書き換え、`S` を押す
- **THEN** その行は外れて「見ていない」になる

#### Scenario: store を直に書き換える
- **WHEN** DB の下書きの本文か見た記録を直に書き換え、書き手を利用者にして `S` を押す
- **THEN** 「見ていない」と出て、そのまま承認しようとしても断られる

#### Scenario: 差分で a を押した案
- **WHEN** agent の返信の案を差分で終わりまで出して `a` を押し、`S` を押す
- **THEN** その行は初めからチェックが付いている

#### Scenario: push のときに動くもの
- **WHEN** 差分のタブで送る範囲を開いたあとに `.git/hooks/pre-push` が足され、`S` を押す
- **THEN** push の行は外れて注意が出て、中身の画面で一覧を出して `space` を押すまで承認できない

#### Scenario: 開いてそのまま送る
- **WHEN** 自分で書いた返信と、前にレビューした人への依頼が初めから選ばれている画面で、何も変えずに `y` を押す
- **THEN** 断られずに両方が届く

### Requirement: 待つ相手が届いたものから送る
yugao は、push → PR を出す → 題と本文 → 返信とレビュー → 解決 → 依頼 → artifact の順に送る (MUST)。同じ `y` の push があれば残りの全部が push を、解決は同じスレッドの返信を、依頼は返信の全部を、レビューの承認の返信と解決はレビューを待ち、待つ相手が済んで (`done`) いなければ送らない。保留か失敗になった操作は、それを待つものだけを保留にし、ほかを止めない。GitHub の API につながらない・認証が切れた・回数の制限のときは全部を、git の remote だけにつながらないときは push を待つものだけを、待ちのままにする。
根拠: Issue #419 (send-all の design-approve.md 4 章)

#### Scenario: 返信の 1 つが断られる
- **WHEN** 返信 2 件と題と本文を承認し、1 件目の返信を偽の GitHub が断る
- **THEN** 2 件目の返信と題と本文は届き、1 件目だけが失敗で残る

#### Scenario: 照合を待つものがある
- **WHEN** 届いたか分からない返信 1 件と、まだの返信 1 件がある
- **THEN** まだの返信は届き、分からない返信は 1 回の送り出しで 1 度だけ確かめる

#### Scenario: つながらない
- **WHEN** 3 件を承認し、1 件目のあとに偽の GitHub が切れる
- **THEN** 残りは失敗にならずに待ちのままで、つながったあとに 1 つずつ届く

### Requirement: 残ったものは同じ画面でやり直す
「送るもの」は、保留・失敗になったものだけを、わけとともに残し、同じ `space` と `y` でやり直せる (MUST)。GitHub の側か中身が変わった保留は「見ていない」に戻し、GitHub に断られて中身が同じものはチェックを付けたままにする。届いたか分からないものは、照合が終わるまで選べず、GitHub に見つかれば送ったものとして二度送らない (MUST NOT)。
根拠: Issue #419 (send-all の design.md 2.4)・design-approve.md 4.2)

#### Scenario: 一部だけ失敗
- **WHEN** 返信 2 件と artifact を送り、artifact だけが 422 で断られる
- **THEN** 返信は「送りました」にまとまり、artifact がチェックの付いたまま残り、`y` で artifact だけがもう一度送られる

#### Scenario: 返事を受け取れなかった
- **WHEN** 返信が GitHub に届いたのに応答が切れ、画面を開き直す
- **THEN** 「確かめています」と出て選べず、照合のあと「送った」になり、同じ返信は 1 つだけになる

### Requirement: 1 枚だけ足すときも GitHub の stack に入れられる
「送るもの」は、PR を出す段のすぐ下が自分の開いた PR のとき、`stack` の行を 1 つ出す (MUST)。下の PR が GitHub の stack のいちばん上なら、その stack に足す行を初めから選んでおき、どの stack にも入っていなければ、土台までの自分の PR と新しい stack にする行を、初めは外して出す (MUST)。もっと下の PR だけが stack に入っていれば、間の PR も一緒にその stack に足す行を、初めは外して出す (MUST)。足せないときは選べない行とわけを出し、PR を出すことを止めてはならない (MUST NOT)。行を外せば、base でつないだだけのふつうの PR になる。承認はほかの行と同じ `y` 1 回で、足す stack・下の PR・PR の中身に結ぶ (MUST)。エージェントの案だけで stack に足してはならない (MUST NOT)。
根拠: Issue #413 (stack-add-one の design.md 2〜4 章)

#### Scenario: stack の上に 1 枚足す
- **WHEN** 自分の PR #363・#364 の stack の上に積んだ変更で `S` を押し、push と本文を見て `y` を押す
- **THEN** `stack` の行は初めから選ばれていて、PR が 1 つでき、GitHub の stack は 3 枚になる

#### Scenario: 外して出す
- **WHEN** 同じ画面で `stack` の行を `space` で外して `y` を押す
- **THEN** PR は #364 のブランチを base にしてでき、GitHub の stack は 2 枚のまま変わらない

#### Scenario: 下の PR がまだ stack に入っていない
- **WHEN** どの stack にも入っていない自分の PR の上に積んだ変更で `S` を押す
- **THEN** `stack` の行は外れたまま出て、`space` で入れて承認すると 2 枚の stack ができる

#### Scenario: 下の PR が stack の途中
- **WHEN** すぐ下の PR の上に、もう別の PR が積まれた stack で `S` を押す
- **THEN** `stack` の行は選べずわけが出て、PR だけを出せる

#### Scenario: 承認のあとで下の PR が merge された
- **WHEN** `stack` の行を入れて承認してから送るまでの間に、下の PR が merge される
- **THEN** push も PR の作成もされず、保留になってわけが出る

#### Scenario: 前の版の承認
- **WHEN** 前の版で承認した、ふつうの PR を出す操作が残っている
- **THEN** ふつうの PR としてだけ送られ、stack には足されない

### Requirement: エージェントの stack の案は初めのチェックになるだけ
「送るもの」の `stack` の行は、今の状態に合うエージェントの案 (足す・新しく作る・しない) があれば、それを初めの値にし、エージェントの案であることを行に出す (MUST)。前の承認で人が選んだ値があれば、案より先に使う。案のあとに base か下の変更が変わった・足す先が案と違う形になった・もう足せないときは、案を使わず、わけを出し、案が無いときの初めの値にする (MUST)。ほかに `stack` の行が出ない場面でも、使えない案のわけは選べない行で出す (MUST)。開いている間に案が変わったと読み直して分かったら、`y` を止めて知らせる (MUST)。人はいつでも `space` で変えられる。
根拠: Issue #413 (stack-add-one の design-agent.md 3・4 章)

#### Scenario: 新しい stack を作る案
- **WHEN** どの stack にも入っていない自分の PR の上の変更に、エージェントが `new` の案を置き、`S` を押す
- **THEN** `stack` の行がエージェントの印付きで選ばれていて、`space` で外せる。`y` を押すまで GitHub には何も届かない

#### Scenario: stack にしない案
- **WHEN** stack のいちばん上の PR に積んだ変更に、エージェントが `none` の案を置き、`S` を押す
- **THEN** `stack` の行は外れて出て、エージェントの案であることが見える

#### Scenario: 案のあとに base が変わった
- **WHEN** `new` の案を置いたあとに base を別の PR のブランチに変え、`S` を押す
- **THEN** 案は使われず、わけが出て、行は案が無いときの初めの値になる

#### Scenario: もっと下の PR だけが stack に入っている
- **WHEN** すぐ下の #364 はどの stack にも無く、その下の #363 が stack のいちばん上の変更に、`new` の案を置いて `S` を押す
- **THEN** 案は使われずわけが出て、#363 の stack に 2 枚足す行が外れて出る

### Requirement: stack に足す所だけが残ったら、そこだけをやり直す
PR はできたが GitHub の stack に入れられなかったとき、「送るもの」は `stack` の行だけを、わけとともに残す (MUST)。失敗なら `y` は、前に承認した同じ操作をもう一度送り、PR を作り直してはならない (MUST NOT)。足す先は承認した stack だけで、ほかの stack には足さない (MUST NOT)。`x` でやめると、PR は base でつながったまま残る。レビューの依頼もまだなら、その名前と、やめると依頼も送らないことを出す (MUST)。この残りを、あとの返信・push・依頼の承認 (TUI・ブラウザ・下の段の変更からのものも) で捨ててはならない (MUST NOT)。
根拠: Issue #413 (stack-add-one の design.md 5 章)

#### Scenario: もう一度送る
- **WHEN** PR ができたあと GitHub が stack に足すのを断り、`stack` の行だけが残った画面で `y` を押す
- **THEN** stack に足す頼みだけがもう一度届き、PR は 1 つのまま

#### Scenario: 上に別の PR が足されていた
- **WHEN** PR ができてから stack に足すまでの間に、下の PR の上に別の PR が足される
- **THEN** stack は変えず、`stack` の行が失敗として残り、`x` でやめると PR はそのまま残る

#### Scenario: 残したまま返信する
- **WHEN** `stack` の行が残っている変更で、その行を外し、返信だけを `y` で送る
- **THEN** 返信が届き、`stack` の行は残っている
