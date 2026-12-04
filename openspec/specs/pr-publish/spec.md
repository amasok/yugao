# pr-publish Specification

## Purpose
ユーザーが承認したものだけを GitHub に送る振る舞いの基準 (第 1 段階は push と PR の作成)。確認の画面、承認の指紋と署名、送り出し (outbox) の状態の移り方、送れたか分からないときの照合、push のときに動くものの一覧と sandbox (sbx) の守りを書く。コンテキストは「送り出し」「GitHub 連携」(docs/design/context-map.md)。今の実装は `internal/domain/outbox`、`internal/app/publish.go`、`internal/ghsync`、`internal/github`、`internal/approvalkey`、`internal/tui` の確認の画面。第 1 段階の変更 `local-self-review` (archive) から作った。

## Requirements

### Requirement: GitHub に書くのは承認した送り出しだけ
yugao は、GitHub への書き込み (push・PR の作成) を送り出しの操作としてだけ行い、送り出しに操作を積むのは TUI の確認の画面での承認 (書き手 `user:tui`) だけにする (MUST)。GitHub の書き込みの関数と `git push` を呼ぶのは送り出しの送る部品だけで、archtest で確かめる。
根拠: 実装で書く (ADR 0100、design.md 7・9 章)

#### Scenario: 承認なしでは何も届かない
- **WHEN** エージェントが CLI と MCP のすべての道具を呼び、ユーザーは確認の画面を開かない
- **THEN** 偽の GitHub に mutation が届かず、push の先の bare リポジトリにブランチができない

### Requirement: 確認の画面
TUI の確認の画面は、開くときに head を読み直して GitHub の viewer を問い合わせ、viewer・push 先の URL (新しく作るか、進めるか)・base (remote 追跡の ref) とその oid・head とその oid・push するコミットの一覧・draft にするか (`D` で切り替え、既定はしない)・題・本文の全文・未解決のスレッドの数・最後に頼まれたあとのコミット (未レビュー) の数を出す (MUST)。
根拠: 実装で書く (design.md 3.7)

#### Scenario: draft にして出す
- **WHEN** 確認の画面で `D` を押してから `y` を押す
- **THEN** 偽の GitHub に届く `createPullRequest` の `draft` が真になる (`D` を押さなければ偽)

#### Scenario: レビューしていないコミットがある
- **WHEN** エージェントが最後にレビューを頼んだあとにコミットを 1 つ積んだ状態で、確認の画面を開く
- **THEN** そのコミットが「未レビュー」の印つきで出て、「レビューしていないコミットが 1 件あります」と出る

#### Scenario: 未解決のスレッドがある
- **WHEN** 未解決のスレッドが 1 件ある状態で、確認の画面を開く
- **THEN** 「未解決のスレッドが 1 件あります (ローカルにだけ残り、PR には載りません)」と出て、承認はできる

### Requirement: 確認の画面を開かないとき
TUI は、つながらない、`gh` がない・ログインしていない、push 先の URL が最初に `start_review` したときに記録した `owner/name` を指さない、base の remote 追跡の ref がない、番がエージェント、PR を出したあと、のどれかのときは、理由を出して確認の画面を開かない (MUST)。終わっていない送り出しの操作があるときも開かない。ただし `held`・`failed` の操作から「承認し直す」で開くときは、`pending`・`sending` の操作がなければ開く。
根拠: 実装で書く (design.md 3.7・7.2)

#### Scenario: gh にログインしていない
- **WHEN** `gh auth token` が失敗する状態で、概要で `P` を押す
- **THEN** 「GitHub にログインしていません。`gh auth login` を実行してください」と出し、確認の画面を開かない

#### Scenario: remote が始めたときと違う
- **WHEN** `start_review` のあとに `git remote set-url origin` で別の `owner/name` を指すようにして、概要で `P` を押す
- **THEN** 「remote が始めたときと違います」と出し、確認の画面を開かない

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
yugao は、同じ承認の操作を積んだ順に 1 つずつ送り、前の操作が済んで (`done`) いなければ後ろを送らず、送るのは 1 つのプロセスだけにする (MUST)。終わっていない操作がある変更には、新しい承認を作らない。承認し直すときは、古い承認の残りを捨てて (`discarded`) から新しい承認を作る。送っている途中でプロセスが終わった操作は、次に送る前に照合の印を付けて未送信に戻す。TUI を起動したときと `r` で、承認済みで指紋の合う未送信の操作を送る。
根拠: 実装で書く (aggregates.md の送り出しの操作の 4・7)

#### Scenario: push の途中で落ちる
- **WHEN** push の操作が `sending` のままプロセスが終わり、TUI を起動し直す
- **THEN** push の操作はリモートの oid を確かめてから済み、そのあと PR が 1 つだけ作られる

#### Scenario: 2 つの TUI から承認する
- **WHEN** 2 つの TUI で同じ変更の確認の画面を開き、両方で `y` を押す
- **THEN** 承認は 1 つだけ積まれ、もう一方は「送り出しの操作が終わっていません」で断られ、PR は 1 つだけ作られる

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
