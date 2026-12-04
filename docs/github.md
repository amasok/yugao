# GitHub とのやりとり

yugao が GitHub に送るのは、ユーザーが TUI の確認の画面で承認した **ブランチの push** と **PR の作成** だけです。スレッドやコメントは手元にだけ残り、PR には載りません。

## トークン

- `gh auth token` のトークンを借ります。yugao は自分ではトークンを保存しません。ログインしていなければ「GitHub にログインしていません。`gh auth login` を実行してください」と出します。
- トークンは `https://api.github.com/graphql` にだけ送ります。リダイレクトには従いません。GitHub に断られた (401) トークンは、次に gh から借り直します。
- push は git に任せます。git の認証 (credential helper・SSH の鍵) をそのまま使い、yugao はトークンを git に渡しません。

## PR を出す流れ

1. 概要で `P`。yugao は GitHub に、あなた (viewer) とリポジトリを問い合わせ、`git ls-remote` でリモートのブランチを見て、確認の画面を出します。
2. `y` で承認すると、画面の値 (push 先の URL・base と head の oid・題・本文・draft・viewer・push のときに動くもの) を指紋にして、push と PR の作成の 2 つの操作を手元に積みます。
3. すぐ送ります。それぞれの操作の前に、指紋を git と手元の DB から読み直して比べます。違えば送らずに `保留` にします (承認したあとのコミット、push 先の書き換え、push のときに動くものの変化、別の GitHub のアカウント、など)。その前に、承認の署名を確かめます (下の「sandbox の中のエージェントから守ること」)。
4. push: `git push --porcelain --no-follow-tags -- <push 先> <oid>:refs/heads/<ブランチ>`。リモートが既に承認した oid なら送りません。
5. PR の作成: その前に、リモートのブランチが承認した oid のままかを確かめます (違えば `保留`)。本文の末尾に印 `<!-- yugao:op=<22 字> -->` を付けて作ります。作れたら、変更を `published` にして PR の番号と URL を書きます。

### push は利用者の git の設定のまま

- `pre-push` フックなど、リポジトリの git の設定はそのまま動きます。yugao は `--no-verify` を付けません。
- `--force` で送りません。リモートが先に進んでいたら (non-fast-forward)、断られて `失敗` になります。手元で取り込んでから、承認し直してください。
- push 先は `git remote get-url --push` の URL で、`github.com/<owner>/<name>` を指すものだけです。

## 送れたか分からないとき (照合)

応答が切れて、PR を作れたか分からないことがあります。yugao は同じ PR を 2 つ作らないよう、送り直す前に GitHub を見て照合します。

- head のブランチの PR のうち、作った人が viewer で、base が同じで、本文の末尾の印がこの変更のどれかの作成の印と同じものを、作れた PR とみなして結び付けます (TUI には「PR #n を見つけて結び付けました」と出ます)。
- 見つからず、最初に送ってから 1 分たっていれば、送り直します。1 分たっていなければ、次に確かめ直します (概要に「送れたか分からないので確かめています」と出ます)。
- 時間は GitHub の応答の `Date` で数えます。

## merge

TUI の `M` で承認した merge は、`mergePullRequest` で送ります ([tui.md](tui.md#merge))。

- 承認の指紋には、PR (リポジトリ・番号・node id)・head のブランチと oid・base のブランチとリポジトリ・方法・GitHub のアカウントが入ります。
- 送る前に、指紋の確かめより先に PR を GitHub から読み直します (ブランチを自動で消すリポジトリでも、merge のあとに照合が止まらないように)。
  - 承認した head で merge 済み: 済んだものにします (yugao か、ほかの誰かが merge した)。違う head で merge 済みなら、済んだものにして ⚠ を出します。
  - 開いていて、head・base のブランチ・base のリポジトリのどれかが承認と違う: `保留` にします。
  - 閉じられている: `失敗` にします。
- 次に、手元の head・PR の結び付きの署名・GitHub のアカウントが承認のときと同じかを確かめ、`expectedHeadOid` に承認した head を付けて送ります。GitHub は head が違えば merge しないので、承認していない head を merge することはありません。
- 応答が切れたら、次に送るときに読み直して、merge されていれば済んだものにし、開いていて head が同じなら送り直します。保護のルール・conflict・CI・権限で断られたら、GitHub の文を添えて `失敗` にします。
- merge できたら、変更を閉じます。ブランチは消しません (GitHub の設定に任せます)。

## 状態

| 状態 | わけ | すること |
|---|---|---|
| `…` (pending) | 承認して、まだ送っていない | TUI を開くか `ctrl+r` で送ります |
| `✓` (done) | 送れた | |
| `⏸ 保留` (held) | 承認したあとに内容・push のときに動くもの・GitHub のアカウントが変わった、承認の署名が合わない、push のあとにブランチが進んだ、merge の前に PR の head・base が変わった | `P` (返信は `S`、merge は `M`) で今の内容を承認し直すか、`x` で捨てる |
| `✗ 失敗` (failed) | GitHub や git に断られた (印のない PR が既にある、non-fast-forward など)、5 回送れなかった・照合し切れなかった | 直してから `r` (照合から始めます) か `P`、または `x` |

送り出しは、同時に 1 つのプロセスだけが行います (`.git/yugao/send.lock`)。送り出しの操作が終わっていない変更は閉じられません。

## sandbox の中のエージェントから守ること

エージェントを Docker Sandboxes の中で動かすと ([mcp.md](mcp.md#docker-sandboxes-sbx-の中の-claude-code-から使う))、トークンは sandbox に入りません。ただし sandbox はリポジトリ全体 (`.git/yugao/yugao.db`・`.git/config`・`.git/hooks` を含む) を書けるので、yugao は次のことで、承認していないものを送らないようにします。

- **承認の署名**: 承認で積む操作に、ホストだけが持つ鍵 `$XDG_CONFIG_HOME/yugao/approval.key` (32 バイト、0600、初めて承認するときに作る) で HMAC-SHA256 の署名を付けます。送る前 (承認の直後・TUI の起動時・`ctrl+r`・`r`) に、照合を含むほかの何よりも先に確かめ、合わない・無い操作は送らずに `保留` にします (「承認の署名が合いません」)。鍵がシンボリックリンク・ほかの利用者のもの・0600 でない・リポジトリの中にあるときは使いません。
- **push のときに動くもの**: 確認の画面に、push のときに動くフック (`pre-push`・`reference-transaction`。`core.hooksPath` の先を含む) を、パス・大きさ・SHA-256 で出し、コマンドを動かす・送り先を変える git の設定 (`core.sshCommand`・`credential.*`・`url.*.insteadOf`・`url.*.pushInsteadOf`・`http.*`・`remote.<remote>.*` など) を、scope と決めているファイルと一緒に出します。リポジトリの中で決まっているものには `⚠ リポジトリの中` と (フックとコマンドを名指す設定には `・コマンドを動かす` も) 付け、一覧の先頭に出します。警告に慣れてしまわないよう、どのリポジトリにもある値 (push 先の remote の `url` が push 先と同じとき、既定の `fetch`) と、リポジトリの外の `include.*`・`includeIf.*` は「ふつうの設定」として最後に薄く出し、印を付けません (見せ方だけで、一覧と指紋には全部入ります)。値に秘密が入りうる設定 (`http.*.extraheader` など) は値を隠します。この一覧は承認の指紋に入り、送る操作の前と `git push`・upstream の設定の直前に読み直して比べます。承認のあとにフックの中身や設定が変われば `保留` になり、push もフックも動きません。
- `git ls-remote` はリポジトリの外で動かすので、リポジトリの設定を読みません。`git push` と upstream の設定には、値が 1 つの設定 (`core.sshCommand`・`core.hooksPath` など) を承認したときの値で `-c` を付けて固定します。
- 承認を捨てたとき・PR を作り終えたときは、その承認を鍵の隣の `revoked-approvals` に書き、DB の状態を書き戻されても送りません。
- 確認の画面では、設定の名前と値に入った URL の `user:token@` を隠します。
- 残るもの: 値が複数になる設定 (`credential.helper`・`url.*.insteadOf`) とフックの中身は固定できず、直前に読み直してから git がそれらを読むまでの、ごく短い間に書き換えられると防げません。フックがワークツリーのファイル (sandbox が書ける) を呼ぶとき (husky など) は、その中身も確かめられません。`⚠ リポジトリの中` のフックがあるときは、承認の前に中身と、それが呼ぶものを確かめてください。
- 残るもの: 保留・失敗のままの承認は、DB の状態を書き換えれば送り直させられます (送られるのはユーザーが承認した内容だけで、同じ PR の二重作成は照合で防ぎます)。sandbox の外の、同じ OS ユーザーのプロセスは境界ではありません。

## GitHub にだけあるコミットの早送り

TUI の `F` ([tui.md](tui.md#早送り-github-にだけあるコミットを取り込む)) で、GitHub のブランチにだけあるコミットを取り込みます。sandbox の中のエージェントが `.git/config`・`.git/hooks`・`.gitattributes`・`.git/worktrees/*/gitdir`・作業ツリーを書き換えられる前提で、ホストでリポジトリの中の設定が決めるコマンドが動かない形にしています (ADR 0110)。

- **通信は一時のリポジトリでだけ**: リポジトリの外の一時のフォルダ (`yugao-ff-*`) に bare のリポジトリを作り (手元の object を alternates で借りる)、そこで `git fetch` します。手元のリポジトリでは fetch しないので、リポジトリの中の `remote.*`・`url.*.insteadOf`・`credential.helper`・`core.gitProxy`・`protocol.*` は読まれません。受け取ったコミットは pack として手元に流し (`index-pack`)、ブランチは画面に出した oid を名指しして進めます。
- **取り先**: PR の結び付き (署名を確かめたもの) から yugao が作る `https://github.com/<owner>/<name>.git` か `git@github.com:<owner>/<name>.git` だけです (どちらにするかは push 先の remote の URL の形で決めます)。リポジトリの外の `insteadOf` がほかの場所に向けるときは取り込みません。PR の head がフォークのブランチのときも取り込みません。
- **使う設定**: 値が 1 つの通信の設定 (`core.sshCommand`・`http.proxy`・`http.ssl*` など) は、確認の画面に出した値を `-c` で付けます。リポジトリの中のものは `⚠ リポジトリの中` と出します (ユーザーごとの鍵の指定などに要るため)。値が複数になる設定のうちリポジトリの中のものは使わず、「使わない」と出します。リポジトリの外 (`~/.gitconfig` など) のものは、git がそのまま読みます。
- **動かさないもの**: フックはどの手順でも動かしません (`core.hooksPath` を yugao の空のフォルダにします)。`core.fsmonitor`・自動の maintenance と gc・署名の確かめ・外部の diff も止めます。husky などの `post-merge` に頼るリポジトリでは、その処理は走りません。
- **作業ツリー**: ブランチをチェックアウトしている作業ツリーは、場所 (作業ツリーの `.git` と `.git/worktrees/<id>/gitdir` の指し返し・`commondir`・持ち主・シンボリックリンクがないこと) を確かめ、git に `--git-dir` と `--work-tree` を渡して動かします (`core.worktree` に頼りません)。きれいで、途中の操作がなく、取り込むコミットが足すパスに手元のファイル (ignore されたものを含む) がなく、リポジトリの中に `filter.*`・`lfs.*`・`hook.*` の設定がないときだけ、`git merge --ff-only` で進めます。リポジトリの中に `hook.*` があるときは、チェックアウトしていないブランチも進めません。
- 早送りは送り出しのロック (`.git/yugao/send.lock`) を持って動くので、push と重なりません。
- 作業ツリーを動かす git (`status`・`merge`) には、`credential.helper` (と、リポジトリの中で決まっている `credential.<url>.helper`) を空にしてから、リポジトリの外のものだけを付け直します。`~/.gitconfig` の filter (git-lfs) が `git credential fill` を呼んでも、リポジトリの中の helper は動きません。
- rebase・bisect の途中のブランチ (HEAD が切り離されている) は、どこにもチェックアウトされていないように見えても進めません。画面を開いたあとにブランチがチェックアウトされた (または作業ツリーが変わった) ときは、何もせずに画面を開き直します。
- 残るもの: 作業ツリーの場所は `merge` の直前にもう一度確かめますが、確かめてから git がフォルダを開くまでのごく短い間に、作業ツリーかその git ディレクトリをシンボリックリンクに差し替えられると防げません (書かれるのは GitHub のコミットの中身です)。
- 残るもの: object の置き場所は信じます。sandbox が GitHub の head と同じ oid の object を先に置けば、それが使われます。新しいコミットの中のパスとシンボリックリンクの扱いは、`core.protectHFS`・`core.protectNTFS` を固定したうえで git の守りに任せます (`git pull` と同じ)。

## ローカルの store の写し

yugao の版を上げて store の形が変わるとき、移行の前に `.git/yugao/backups/` に写しを作ります (移行は元に戻せず、古い yugao は新しい store を開けないため)。
