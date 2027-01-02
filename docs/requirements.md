# yugao 要件定義 (v0)

> ステータス: 草案。第 1 段階の振る舞いは `openspec/changes/archive/2026-12-04-local-self-review/`、第 2 段階は `openspec/changes/archive/2026-12-04-review-response/` に詳しく書く。第 3 段階はここと [段階の計画](design/stages.md) の概要だけで、詳しい仕様はその段階に入るときに書く。

## 1. 背景・目的

- AI エージェントがローカルで実装する時間が増え、人が見るのは「エージェントが書いたコード」と「それに付いた他者のレビュー」になった。どちらも GitHub のブラウザで見ると、送ってから直すことになり、往復が多い。
- yugao は、GitHub の PR レビューをターミナルで行う道具。**まずローカルで、ユーザーとエージェントがレビューをやりとりし、ユーザーが承認したものだけを GitHub に送る**。
- 入り口は 3 つ。人は TUI、エージェントは MCP サーバー (と JSON を出す CLI)。3 つは同じユースケース層と読み取りモデルを使う。
- 将来、asagao と yugao を使い、Asana・GitHub と連携する Web UI を別のリポジトリで作る構想がある。今回は作らないが、ユースケース層と読み取りモデルは入り口に依存しないようにしておく (Web UI は 4 つ目の入り口として足せる)。

## 2. 想定する利用者

| 利用者 | 入り口 | できること |
|---|---|---|
| ユーザー (人) | TUI | 差分を見る、行と全体にコメントする、スレッドを解決する、エージェントに渡す、**承認する** (GitHub に送ってよいと決める) |
| エージェント (Claude Code など) | MCP (`yugao mcp`)・CLI (`--json`) | レビューを始める、差分とスレッドを読む、返信する、修正コミットを指摘に結ぶ、ユーザーに渡す、下書きを作る |
| 他者 (GitHub の利用者) | GitHub | PR にレビューする。yugao はその内容を取り込むだけ |

エージェントは承認できない。GitHub に書き込むのは、ユーザーの承認のあとの送り出し (outbox) だけ ([ADR 0100](design/adr/0100-local-first-approval-gate.md))。

## 3. 全体構成

```
              ┌──────────────────────── yugao (単一バイナリ) ─────────────────────────┐
  ユーザー ──▶ │ TUI (Bubble Tea)                                                       │
  エージェント ▶ │ MCP サーバー (`yugao mcp`, stdio)  /  CLI (`yugao thread list --json`)   │
              │        │ すべて app のユースケースを呼び、読み取りは読み取りモデルから        │
              │        ▼                                                              │
              │  app (ユースケース) ── domain (レビュー・位置・書き手・送り出しの決まり)      │
              │        │                                                              │
              │   ┌────┴──────────────┬──────────────────────┐                        │
              │   ▼                   ▼                      ▼                        │
              │ store (SQLite)     gitrepo (git CLI)      github (API) ──────────────────▶ GitHub
              │ レビュー・送り出し    差分・コミット・push     取り込み・送り出し・merge    │
              └────────────────────────────────────────────────────────────────────┘
```

- 差分は**常にローカルの git から**作る。他者の PR も `refs/yugao/...` に取ってきて、手元の git で差分を出す (チェックアウトはしない)。
- レビューのデータ (変更・スレッド・コメント・送り出し) は、リポジトリごとに git の共通ディレクトリの下の SQLite (`.git/yugao/yugao.db`) に置く ([ADR 0106](design/adr/0106-local-store.md))。worktree をいくつ切っても 1 つの store を共有する。clone を消すとレビューのデータも消える。設定は利用者ごと (`$XDG_CONFIG_HOME/yugao/config.toml`)。

## 4. 3 つの流れ

### 4.1 流れ 1: 自分のエージェントの実装をローカルでレビューする (第 1 段階)

```
エージェント: ブランチで実装してコミット
   │  start_review (題・説明・base)            ← MCP / CLI
   ▼
ユーザー: TUI で差分を見て、行や全体にコメントする (保存するとすぐエージェントに見える)
   │  「エージェントに渡す」(番を渡す)
   ▼
エージェント: wait_for_review で受け取る → 指摘ごとに直してコミット (1 指摘 1 コミット)
   │  reply / mark_addressed (修正コミットを指摘に結ぶ) → request_review
   ▼
ユーザー: 「前回から変わったところ」と「指摘ごとの修正コミット」を見る
   │  納得したらスレッドを解決 / まだなら返信して、もう一度エージェントに渡す
   ▼  (往復をくり返す)
ユーザー: 承認して「PR を出す」 → 確認の画面 → push と PR の作成 (送り出し)
```

- 利用者の望み: エージェントの実装を、他者に見せる前に自分で見て直させたい。openspec の proposal・design・spec のような Markdown の文書も、整形したプレビューで読んでコメントしたい。GitHub に出す前なので、何度往復しても他者に通知が飛ばない。
- 自分の変更に書いたコメントは、エージェントとの会話として、保存するとすぐエージェントに見える。「エージェントに渡す」(`s`) は番を渡すキーで、往復を少なくしたければ、全部書いてから押す。ほかの人の PR に書いたコメントは下書きで、`C` のものは `s` で渡すまでエージェントに見えず、行のコメントは GitHub に送る下書きとして、承認するまで送らない。
- PR の題と本文は、エージェントが `start_review` で書いた説明を下書きにし、ユーザーが確認の画面で直せる。
- ローカルのスレッドは GitHub に送らない (自己レビューの記録としてローカルに残る)。

### 4.2 流れ 2: 他者から受けたレビューに対応する (第 2 段階)

```
他者: GitHub の PR にレビュー (行のコメント・全体のコメント・Request changes)
   │  yugao が取り込む (スレッド・コメント・状態)
   ▼
エージェント: 指摘ごとに、ローカルで返信の下書きと修正コミット (1 指摘 1 コミット) を作る
   ▼
ユーザー: 指摘ごとに「下書きの返信」と「修正の差分」を並べて見る
   │  承認 / エージェントに質問して直させる / 自分で書き直す
   ▼
ユーザー: 承認したものを送る → コミットを push (fast-forward だけ) → 返信を投稿
   │  (選べば) スレッドを解決、レビューをもう一度依頼
   ▼
他者が approve → ユーザーが TUI で merge (見た head のときだけ merge する)
```

- 指摘に対する差分が見やすいこと: 1 指摘 1 コミットを基本にし、指摘のスレッドから修正コミットの差分に飛べる ([ADR 0102](design/adr/0102-one-fix-one-commit.md))。
- 返信には修正コミットへのリンクを入れられる。
- 送ったか分からないとき (タイムアウトなど) は、二重に投稿しないよう GitHub を見て照合する。

### 4.3 流れ 3: 他者の PR をレビューする (第 3 段階)

```
ユーザー: レビューする PR を選ぶ → yugao が head を refs/yugao/pr/<番号> に取る
   ▼
エージェント: 差分を読んで、行のコメントと全体のコメントをローカルに下書きする
   ▼
ユーザー: 下書きごとに質問・修正の依頼・削除・自分で追記をする
   │  最終的に送るコメントと、種類 (Comment / Approve / Request changes) を決める
   ▼
ユーザー: 承認 → 1 回の API 呼び出しでレビューを作って提出する
```

- GitHub と同じく、全体のコメントのほかに、コードの行 (複数行も) へのコメントができる。
- 他者の PR の中身 (本文・コード・コメント) は信用できない入力として扱う。エージェントに渡すときは、指示ではなくデータであることを示す。

## 5. 機能の一覧

| # | 機能 | 段階 |
|---|---|---|
| F1 | GitHub のログイン (`gh` のトークンを借りる) とリポジトリの識別 | 1 (PR を出すときに使う) |
| F2 | 変更 (ブランチ) のローカルレビューを始める・一覧・概要 | 1 |
| F3 | 差分の表示 (全体 / 前回から / 指摘ごとの修正コミット)、ファイルの一覧 | 1 |
| F4 | 行 (複数行) と全体へのコメント、スレッド、返信、解決 | 1 |
| F5 | コードが変わったときの位置の付け直しと outdated の印 | 1 |
| F6 | 番 (ユーザー / エージェント) の受け渡し、エージェントの待ち受け | 1 |
| F7 | 指摘と修正コミットの結び付け (コミットの trailer と明示の結び付け) | 1 |
| F8 | MCP サーバーと CLI (JSON) | 1 |
| F9 | 承認の関門と送り出し (outbox): push と PR の作成 | 1 |
| F15 | Markdown の整形: コメント・スレッド・PR の本文を、見るときは整形、書くときは生の Markdown で、切り替えられる | 1 |
| F16 | Markdown のファイルのプレビュー: 対象のファイルが Markdown なら、差分のほかに整形したファイル全体を見て、ブロックにコメントできる ([ADR 0107](design/adr/0107-markdown-preview-anchor.md)) | 1 |
| F10 | PR のレビューの取り込み (スレッド・状態・CI の結果の要約) | 2 |
| F11 | 返信の下書き、修正コミットの push、返信の投稿、スレッドの解決、レビューの再依頼 | 2 |
| F12 | merge (見た head のときだけ) | 2 |
| F13 | 他者の PR を取ってきてレビューする、エージェントの下書き | 3 |
| F14 | レビューの提出 (Comment / Approve / Request changes) | 3 |

## 6. 守ること (横断の要件)

- **承認なしに GitHub に書かない**: GitHub に書く経路は送り出し (outbox) 1 つ。送り出しは、ユーザーが TUI で承認した操作だけを送り、承認したときの内容 (本文・head のコミット) と送るときの内容が違えば送らない。
- **送ったか分からないときは照合する**: 作成の操作は再送する前に GitHub を見て、既にあれば記録して終える。
- **force push で他者のコミットを消さない**: 公開したあとの履歴は書き換えない。どうしても要るときは、ユーザーの承認と `--force-with-lease` (取ってきた oid を指定) で、手元にないリモートのコミットがあれば断る。
- **書き手を詐称させない**: 書き手は入り口が決める (TUI はユーザー、MCP と CLI はエージェント)。本文や引数で書き手を変えられない。エージェントの入り口には、承認・解決・送り出しの操作がない。
- **信用できない文字列を表示で害にしない**: エージェント・GitHub・差分から来る文字列は、端末に出す前に制御文字を取り除く。双方向制御文字 (Trojan Source) は、差分の本文とパスでは見える形にし、ほかの文字列では落とす。ブランチ名とパスは、洗うと値が変わるものを識別子として受けない。大きさに上限を設ける (本文 64 KiB など、[段階 1 の design](../openspec/changes/archive/2026-12-04-local-self-review/design.md) の 8 章)。
- **Markdown を描いて害にしない**: エージェントと GitHub の Markdown は、描く前に制御文字を落とし、描いたあとも色と太字以外のエスケープの列を端末に届かせない。リンクは URL を必ず見せ (端末のハイパーリンクにしない)、画像は取ってこず、生の HTML は文字として出す。大きなもの・時間のかかるものは整形せずに生の文字で出す。
- **他者のコードを実行しない**: 他者の PR はチェックアウトせず、git のオブジェクトから差分を作る。差分は `--no-ext-diff --no-textconv` で作り、リポジトリの設定の外部コマンドを動かさない。
- **オフラインでもローカルのレビューはできる**: 流れ 1 の往復は GitHub に触れない。

## 7. やらないこと

- GitHub の Web の代わりのすべて (Issue・Actions の操作・リポジトリの設定・通知の一覧) はしない。PR のレビューに要るものだけにする。
- GitHub Enterprise Server と GitLab などのほかのサービスは、今は対象にしない (API の基点は設定にしておくが、確かめない)。
- エージェントそのもの (LLM の呼び出し) は yugao に入れない。エージェントは外 (Claude Code など) にいて、MCP / CLI で yugao を使う。
- エージェントの入り口から GitHub に書くことはしない (承認の関門を通らない経路を作らない)。
- 流れ 1 のローカルのスレッドを GitHub に送ること (自己レビューの記録はローカルに残すだけ)。
- 分割表示 (side-by-side) の差分は第 1 段階では作らない (unified だけ)。そのあと、TUI の差分のタブに入れた (`openspec/changes/archive/2027-01-02-side-diff/`)。
- Web UI は作らない (別リポジトリの構想)。作るときは、設定に並べたリポジトリのパスから、各リポジトリの store を読む。
- リポジトリを横断して書くこと。横断の画面 (#15) は一覧を読むだけで作り、書くのは自分の PR の取り込みと、利用者が確かめた移行だけ。そのほかの書き込みは各リポジトリの画面で ([ADR 0111](design/adr/0111-cross-repo-view.md))。
- bare リポジトリの中 (作業ツリーなし) での利用。bare のリポジトリにつないだ worktree の中では使える (store は bare のフォルダの下。ghq-anywhere の design-bare.md 4 章)。
- 同じ OS ユーザーで動く悪意のあるプロセス (DB を直に書き換えるなど) は防げない。承認の関門は「エージェントがうっかり、または指示に従って送る」ことを防ぐもので、ローカルのセキュリティの境界ではない ([ADR 0101](design/adr/0101-actor-by-entry-point.md))。

## 8. 未確認

- MCP の道具の呼び出しの待ち時間の上限 (クライアントごとに違う)。`wait_for_review` の既定の待ち時間は、Claude Code で確かめてから決める (仮に 300 秒)。
- GitHub の `mergeStateStatus` の値のうち、`UNSTABLE`・`HAS_HOOKS` の出方と、返らない (preview の扱い) ときがあるか。今は、返らないときは空として扱い、`mergeable` と CI と必須のレビューで決める。本物では、条件のそろった PR (CI なし・レビューの判定なし) で `CLEAN`、`mergeable` は `MERGEABLE` だった。
- `mergePullRequest` の断り方。承認のあとに GitHub のブランチが進んだときは、yugao が送る前の読み直しで止めて `保留` にすることを本物で確かめた。GitHub 自身が `expectedHeadOid` で断る動きは、本物では通していない。
- 返信の mutation (`addPullRequestReviewThreadReply`・`addComment`・`resolveReviewThread`・`requestReviews`) の断り方。スレッドが消えた・ロックされた・返信できなくなったときに GitHub が返すエラーの形と、「既に解決している」の返り方 (段 3 の本物の確認で確かめる)。今は、返信できない (`viewerCanReply` が偽) と分かるものを `failed` にし、ほかは第 1 段階と同じ分け方にしている。
- レビューの再依頼 (`requestReviews`) を本物で送ること (確かめたリポジトリに viewer のほかにレビューする人がいなかった)。
- 横断の画面のほかの人の PR の分け方 (#15)。本物の GitHub で読むだけの検索を試した (2026-12-05、`read:org` を含むトークン): `is:pr is:open review-requested:@me`・`user-review-requested:@me`・`team-review-requested:@me` は、どれもエラーにならずに受け付けられた。ただし、そのとき頼まれているレビューが 0 件だったので、次は確かめられていない。
  - チームへの依頼が実際にあるとき、`review-requested:@me` に入るか (GitHub の文書では、`review-requested` は自分の入っているチームへの依頼を含み、`user-review-requested` は直接の依頼だけ、とされている)。
  - `read:org` のないトークンで、チームの判定がどうなるか (失敗するか、黙って直接の依頼だけを返すか)。
  - 今は、検索が失敗したときは、チームの依頼のある PR を「指定なし」に `チーム?` の印で出す。
- GitHub の「1 人が持てる pending review は 1 つ」の制約で、ユーザーがブラウザで作った pending review があるときの、レビューの作成の失敗の形 (第 3 段階で確かめる)。
- 第 3 段階 (ほかの人の PR のレビュー、`openspec/changes/archive/2026-12-06-review-others/`) は、偽の GitHub でだけ確かめている。本物の GitHub で確かめる点 (利用者の承認のあと、確認用のリポジトリで):
  - `addPullRequestReviewThreadReply` に `pullRequestReviewId` を渡すと、その pending review の返信として積まれ、Submit するまで相手に見えないこと (#29)。
  - `reviews(states: PENDING)` が viewer の pending review だけを返し、`reviewThreads` の comments に pending のものが `pullRequestReview.state = PENDING` で入ること。pending のコメントの node id が Submit のあとも変わらないか。
  - `addPullRequestReview` の `threads` (複数行・LEFT) の受け付け方と、`commitOID` が古い (作者が push した) とき・`threads` の 1 つが断られたとき・本文も行のコメントもないコメントと変更の依頼の断り方。途中で断られたときに PENDING のレビューが残らないか。
  - `addPullRequestReviewThread` の位置が、pending review のコミットで読まれるか。
  - fork の PR を含めて、`refs/pull/<番号>/head` を取ってこられること。
  - スレッドの `comments(first: 1)` の書き手と id が、最初のコメントが pending だった・消されたときにどう返るか。解決してよいのは、確認の画面を開いたときと送る直前に GitHub から読み直した最初のコメントの書き手が viewer で、かつその id が、手元が前にそのスレッドの最初のコメントとして記録した id (移行 10 の `threads.gh_first_comment`。記録がなければ、yugao が行のコメントとして送って記録したコメントの id) と同じときだけにしている。最初のコメントが消されて viewer の返信が先頭になったスレッドは、記録と食い違うので解決を断り、理由を画面に出す (自分の PR への対応と、ほかの人の PR のレビューの両方)。記録は、スレッドを初めて写したときの最初のコメントで、あとから書き換えない。移行 10 より前に写したスレッドは、手元の一番古いコメントの書き手が、初めて写したときにスレッドを立てた人 (`threads.created_by`) と同じときだけ記録する。限界: yugao が一度も読まないうちに最初のコメントが消されていたスレッドは、見分けられない。
  - viewer が立てたスレッドへの返信と解決を、レビューを作らずに (返信と解決だけ) 送れること。force push で元のコミットが消えたあとの「修正の差分」の出方。

第 3 段階は、2026-12-06 に、非公開の試験用リポジトリで 1 つのアカウントを使い、本物の GitHub で確かめた。

- 想定どおりだったもの
  - `event` なしの `addPullRequestReview` は PENDING のまま残り、`reviews(states: [PENDING])` で読める。2 つめの pending review は `User can only have one pending review per pull request` で断られる。
  - `pullRequestReviewId` を付けた返信はその pending review に積まれ、保留中のコメントは `reviewThreads` に PENDING で出る。Submit の前後で、保留中のコメントの node id は変わらない。pending の間は `viewerCanResolve` が偽。yugao の取り込みは pending のコメントを写さない。
  - 範囲と LEFT の値 (1 行のスレッドでは `startLine` は `line` と同じ値で、`originalStartLine` と `startDiffSide` は null。push で古くなると `line`・`startLine` が null)。yugao の取り込みは正しく読む。
  - `addPullRequestReview` の `threads` は、1 つでも位置が悪いと全体が `Line could not be resolved` で断られ、PENDING は残らない。
  - 自分の PR への APPROVE・REQUEST_CHANGES は断られる (`Can not approve your own pull request` など)。自分の PR では `authorAssociation: OWNER`・`viewerDidAuthor: true` で、MCP の `start_review` は自分の PR を断る。
  - 最初のコメントを消すと、返信が先頭になる。yugao は記録と食い違うので解決を断る。コメントが 1 つだけのスレッドは、スレッドごと `NOT_FOUND` になる。
  - `refs/pull/<番号>/head` の fetch と、`FetchPR` による `refs/yugao/pr/<番号>/head`・`base` の書き込み。
  - 自分を依頼先にすると、GraphQL の `requestReviews` は黙って無視して成功を返し、REST は 422 で断る。yugao は自分を外している。
  - 古い `expectedHeadOid` での merge は `Head branch was modified. Review and try the merge again.` で断られる。
- 想定と違い、直したもの (#37)
  - 本文なしで作った pending review には、あとから本文を置けない (`updatePullRequestReview` が `Could not edit a review with a missing body.` で断る。REST も 422)。作るときに `body` を付けた pending review なら書き換えられる。yugao は、会話への返事とレビューの本文を、pending review を作るときの `body` に付け、既にある pending review には積まないようにした。
  - viewer の pending review があると、`pullRequestReviewId` なしの返信もその pending review に積まれる (`pullRequestReview.state = PENDING`)。yugao は、すぐ送るの確認の画面で止め、承認のあとにできていたときは応答の state を読んで「積んだ」ものとして記録するようにした。
  - 必須でない status が実行中のときも `mergeStateStatus` は `UNSTABLE` になる。merge の画面の注意と MCP の `checks.failing` は、実行中のものを失敗と言わないようにした。
- 害はないが、知っておくこと
  - `resolveReviewThread` は、既に解決したスレッドでもエラーにならず、成功 (`isResolved: true`) を返す。`github.IsAlreadyResolved` の道は本物では通らない。
  - `addPullRequestReviewThread` の位置は、pending review のコミットではなく PR の head で読まれる (コメントの `commit` は head で、pending review の `commit` は古いまま)。yugao は、pending review のコミットが head と違えば行のコメントを積まない (`LinesBlocked`)。
  - PR の持ち主は、ロックした PR でも `viewerCanReply: true` で、返信・コメント・解決が通る。yugao は意図して、ロックした PR には返信しない (`CanReply` をロックで偽にする)。
- まだ確かめていないもの
  - 2 つめのアカウントか組織が要るもの: ほかの人の PR への APPROVE・REQUEST_CHANGES の送信、ほかの人の PR での `authorAssociation` と `viewerDidAuthor`、フォークからの PR の参照、チームへの依頼とトークンの範囲、協力者でない人への依頼を断る動き、draft の PR にほかの人を頼めるか、ほかの人の pending review が見えないこと、`pullRequestReviewId` で積んだ返信が Submit まで相手に見えないこと、最初のコメントがほかの人の pending のときの `comments(first: 1)`。
  - 1 つのアカウントでできるが、まだしていないもの: `HAS_HOOKS` の出方、force push で元のコミットが消えたあとの「修正の差分」、`wait_for_review` の待ち時間の上限。

第 2 段階の機能のうち、返信・PR へのコメント・viewer が立てたスレッドの解決・照合 (GitHub に届いたあと、手元に記録する前に止まった状態から送り直しても、二重に付かない)・早送り・squash の merge は、本物の GitHub で設計どおりに動くことを確かめた (2026-12-04)。
