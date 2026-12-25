# 困ったとき

[English](en/troubleshooting.md)

症状ごとに、考えられる原因と、くわしい説明のある場所を並べています。後半に、データの置き場所・消し方・やり直し方をまとめています。

## 入れる・起動する

### macOS で「開発元を確認できない」と止められる

リリースのバイナリには署名も公証もしていません。ブラウザで落としたときは、中身を確かめてからダウンロードの印を外します (`curl` で落とせば止められません。[入れ方](install.md#リリースから落とす))。

```sh
xattr -d com.apple.quarantine "$(command -v yugao)"
```

### 「git のリポジトリの中で実行してください」と出る

CLI (`yugao review …`・`thread`・`diff`) と MCP サーバー (`yugao mcp`) は、起動したフォルダのリポジトリを扱います。リポジトリの中で動かしてください。`yugao` (TUI) と `yugao status` は、リポジトリでないフォルダでは[横断の画面](tui.md#横断の画面)の登録を使います。

### 「bare のリポジトリです。worktree の中で開いてください」と出る

bare のリポジトリ (`git clone --bare`・`ghq get --bare` で作ったもの、`.bare` など) の中では、作業ツリーがないので開きません。そのリポジトリに `git worktree add` でつないだ worktree の中で動かしてください。store は bare のフォルダの下 (`<bare>/yugao/yugao.db`) にでき、同じリポジトリの worktree はどれも同じ store を使います。

### 「この bare には remote-tracking の ref がありません。…」と出る

`git clone --bare` は `remote.origin.fetch` を書かないので、`refs/remotes/origin/*` ができません。そのため yugao は、base を手元のブランチで読み (概要の base に「手元のブランチ」と付きます)、既定のブランチを bare の `HEAD` から決めます。PR を出すときの base もこの手元のブランチです。base を進めるには、base のブランチを出した worktree があればそこで `git pull --ff-only`、なければ `git fetch origin main:main` のように手元のブランチを取ってきてください (worktree で出しているブランチに `git fetch origin main:main` をすると、git が断ります)。yugao は利用者のリポジトリの設定を変えないので、refspec は書き足しません (足したいときは `git config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'`)。

### 「この作業ツリーの .git が、git の見つけたリポジトリのものと確かめられないため、…」と出る

yugao は、store を開く前に、作業ツリーの `.git` がリポジトリ自身のものかを確かめます ([github.md](github.md#sandbox-の中のエージェントから守ること))。`.git` がシンボリックリンク・ほかのリポジトリを指す gitfile・リポジトリの記録が指し返さない worktree のときは開きません。リポジトリの作業ツリーか、`git worktree add` で作った worktree か、submodule で動かしてください。worktree を動かしたあとなら、`git worktree repair` で記録を直せます。`git init --separate-git-dir`・`git clone --separate-git-dir` で `.git` をほかの場所に置いたリポジトリも、付け替えと見分けられないため開けません。

### 「ローカルのストアが、この yugao より新しい版で作られています」と出る

新しい版の yugao がこのリポジトリの store の形を進めたあとに、古い版で開いています。新しい版に揃えてください。よくある原因は次の 2 つです。

- 版を上げる前から動いている MCP サーバー (`yugao mcp`) や TUI が、古い版のまま残っている。エージェント (Claude Code など) と TUI を起動し直します。
- sbx の sandbox の中に別の版の yugao を入れて、同じ `.git/yugao/yugao.db` を開いた。sandbox の中では yugao を動かさないでください ([sbx で使う](agents.md#docker-sandboxes-sbx-で使う))。

古い版に戻したいときは、[前の版に戻す](#前の版に戻す) を見てください。

### `$EDITOR` が開かない

入力欄の `ctrl+e` は、設定の `[ui] editor`、なければ `$VISUAL`、なければ `$EDITOR`、どれもなければ `vi` を動かします。「エディター (…) が見つかりません」と出るときは、その名前のコマンドが `PATH` にありません。「設定ファイルをほかの人が書けるので [ui] editor を使いません」と出るときは、`config.toml` の持ち主を自分にし、`chmod 600` などで `g+w`・`o+w` を外してください。

## GitHub とつなぐ

### 「GitHub にログインしていません。`gh auth login` を実行してください」と出る

yugao は `gh auth token` のトークンを借ります。`gh auth login` でログインし、`gh auth status` で確かめてください。CLI はトークンを使いません ([トークン](github.md#トークン))。

### 「GitHub のリポジトリではありません」と出る

レビューを始めたときの remote が github.com でないと、PR を出せません。push 先の remote (ふつうは `origin`) を github.com のリポジトリに向けてから、レビューを始め直してください (概要の `X` で閉じ、エージェントに `start_review` し直してもらいます)。

### 「PR の結び付きが確かめられません。概要の B で結び直してください」と出る

手元の変更と PR の対応に付けた署名が合いません。第 1 段階の版で PR を出した変更・別の PC で結んだ変更・DB を書き換えられた変更で起きます。概要の `B` で、同じ head と base のブランチの開いた PR を探して結び直します ([既にある PR を結ぶ](tui.md#既にある-pr-を結ぶ-bpr-から始める-n))。

### 取り込みが休む・断られる

- 「GitHub の上限のため n 分休みます」: GitHub が上限 (429・二次の上限) を返しました。1 分から倍々で最大 15 分、自動の取り込みと手での取り込み (`r`・`ctrl+r`)・`sync_reviews` を休みます。待てば戻ります。
- 「取り込みの上限です。n 分後に」: エージェントの `sync_reviews` は、すべてのリポジトリを合わせて 1 時間に 30 回までです。TUI の `r`・`ctrl+r` は数えません。
- 「大きいので一部だけ取り込みました」: 1 回の取り込みの上限 (スレッド 2,000 など) に当たりました。読めたところまでを写しています。

くわしくは [取り込み](github.md#取り込み-github-を読む) と [sync_reviews](mcp.md#sync_reviews) にあります。

## レビューの往復

### エージェントに、書いたコメントが見えない

自分の変更に TUI で書いたコメントは、保存するとすぐエージェントに見えます (`list_threads`・`list_messages`)。ただし `wait_for_review` で待つエージェントは、概要の `s` で番を渡すまで動きません。ほかの人の PR に `C` で書いたコメントは下書きで、`s` で渡すまで見えません。渡したあとは、エージェントの番になります (一覧に `◆ エージェント`)。PR を出したあとの GitHub のスレッドも、`s` で渡したものだけがエージェントに見えます。

### `P`・`S`・`M` を押すと「エージェントの番です」と出る

エージェントに渡したままです。`P`・`S` (と `s`) は「取り戻して…開きますか (y/N)」と聞くので、`y` で番を取り戻して進めます。`M` は断るので、概要の `T` で番を取り戻してから押します。`yugao tui open` や MCP の `open_in_tui` で開いた画面と、組の画面の `enter` からは聞かずに断ります。概要で `T` か、もう一度 `P`・`S` を押してください。

PR を出す前の自分の変更では、エージェントが全部のスレッドに答えると番は自動で戻ります。戻らないときは、答えていないスレッドか、終わっていない頼みごとが残っています。

### `yugao thread addressed` が「commits か body のどちらかが要ります」と断る

対応済みにするには、直したことの説明 (`--body`) か、直したコミットの oid (`--commit <oid>`、7 字以上の 16 進。`HEAD` のような名前は使えないので `"$(git rev-parse HEAD)"` のようにする) のどちらかが要ります。コミットの trailer (`Yugao-Thread: …`) を書いたときも同じで、そのときは `--body` で直したことを書けば足ります (trailer のコミットは `review request` のときに結ばれます)。

### 修正コミットが結ばれない

コミットメッセージの trailer `Yugao-Thread: <スレッドの id>` から結びます。trailer はメッセージの最後の段落に、`Co-Authored-By` などと一緒に書きます (git の trailer の決まり)。空行をはさんだ別の段落に書いても、行の頭から `Yugao-Thread: <id>` だけの行なら読みます (行の途中や `>` の引用の中のものは読みません)。id は末尾の 6 字ではなく全部 (`th_01M95DQD00HJ9YMY2DCF5RYQKZ` のような形) を書きます。merge のコミットの trailer は結びません。結ぶのは `review request` (`request_review`) のときと、TUI の `ctrl+r` のときです。結べなかった trailer は、画面の下の行に ⚠ で出ます。trailer を書けなかったときは、`thread addressed --commit <oid>` で結びます。

### `yugao review wait` がすぐ終わる・終了コード 3 で終わる

- 終了コード 3 は時間切れです (既定 300 秒、`--timeout` で 1〜1800)。もう一度待ちます。
- PR を出した変更で、まだ渡されていないのに待ち続けたいときは `--after-publish` を付けます。
- `published` (PR を出した)・`closed` (閉じた) が返ったら、その変更の往復は終わりです。

### エージェントが worktree で作業しているのに、別のブランチの変更を見る

`change` を省くと、CLI は動かしたフォルダの今のブランチの変更を、MCP サーバーは起動したフォルダの今のブランチの変更を使います。worktree で作業したときは、`start_review` に `head` を、ほかの道具に `change` (ブランチの名前か、変更の id) を渡してもらいます。

## 送り出し (GitHub に送る)

承認した操作の状態は、概要の「PR を出す」(返信・merge) の段に出ます。状態の一覧は [GitHub とのやりとりの「状態」](github.md#状態) にあります。

### まだ送っていない (`…`)

承認したが、まだ送っていない操作です。TUI を開くか、`ctrl+r` で送ります。TUI を閉じていると送りません (送るのは TUI だけです)。

### 送れたか分からない

応答が切れて、送れたか分からないときは、yugao が GitHub を見て照合します。あなたが何かを選ぶ必要はありません。

- 概要に「送れたか分からないので確かめています」と出ているあいだは、待つか `ctrl+r` を押します。
- PR の作成は、本文の末尾の印 (`<!-- yugao:op=… -->`) で GitHub の PR を探し、見つかれば「PR #n を見つけて結び付けました」と出して結びます。見つからず、最初に送ってから 1 分たっていれば送り直します。
- 返信と PR へのコメントは、送れたか分からないときに限らず、送る前に必ず GitHub の最後の 100 件を見て照合し、同じ返信を二度送らないようにします。

くわしくは [送れたか分からないとき (照合)](github.md#送れたか分からないとき-照合) にあります。

### 保留になった

`⏸ 保留` は、承認したときと今とで何かが違うので、送らずに止めた操作です。わけが添えて出ます。

| わけの例 | 起きること |
|---|---|
| 承認したあとにコミットした・題や本文が変わった | 承認した内容と違うものは送らない |
| push のときに動くもの (フック・git の設定) が変わった | 承認していないコマンドを動かさない |
| GitHub のアカウントが変わった | 別の人として送らない |
| 承認の署名が合いません | この PC の TUI で承認したものでない (DB に書き足された承認など) |
| merge の前に PR の head・base が変わった | 承認していない head を merge しない |
| GitHub の下書きのレビューがなくなりました | 積む先の下書きのレビューを、ブラウザで消した・Submit した |

今の内容で送るなら、概要で `P` (返信は `S`、merge は `M`) を押し、確認の画面で中身を見て承認し直します。送らないなら `x` で捨てます。

### 失敗した

`✗ 失敗` は、GitHub か git に断られた (non-fast-forward・保護のルール・権限・印のない PR が既にある、など)、または 5 回送れなかった操作です。わけを読んで直してから、`r` (照合から始めてもう一度) か `P` (承認し直す)、または `x` (捨てる) を選びます。PR はできてレビューの依頼だけが失敗したときは、`P` で承認し直すと依頼だけを送り直します。

### 送り出しの操作が終わっていない変更を閉じられない

送り出しの操作 (保留・失敗を含む) が残っている変更は閉じられません。`x` で捨ててから `X` で閉じます。PR が閉じられた・merge された・結び付きを確かめられない変更は、`X` で、送れていない操作を捨てて閉じられます。

## 横断の画面

### 「設定のフォルダ (…) がこのフォルダの中にあるので、登録を使えません」と出る

`$XDG_CONFIG_HOME/yugao` が、開いたフォルダ (か登録したリポジトリ) の中にあります。sandbox から書ける場所の登録は使いません。`XDG_CONFIG_HOME` をフォルダの外にしてください ([入れ方](install.md#横断の画面の登録-folderstoml))。

### 「… のファイルシステムではファイルのロック (flock) が使えないため、書き込めません」と出る

yugao のフォルダ (`$XDG_CONFIG_HOME/yugao`・`$XDG_STATE_HOME/yugao`) が、ファイルのロックを使えないファイルシステム (一部のネットワークのディスクや FUSE) の上にあります。登録などの書き込みは、ほかの yugao と同時に書かないようロックを取ってから行うので、ロックなしでは書きません。`XDG_CONFIG_HOME` と `XDG_STATE_HOME` を、ロックの使えるローカルのディスクのフォルダに変えてください。前の場所の `yugao/` の中身は、新しい場所に写せばそのまま使えます。

### 行に「データなし」「版が違います」「読めません」と出る

[横断の画面の状態の行](tui.md#横断の画面) の表を見てください。「版が違います (古い yugao のデータ)」は、`enter` → `y` で移してから入れます ([版の古い store を移して入る](tui.md#版の古い-store-を移して入る))。

## Chrome の拡張

使い方は [chrome.md](chrome.md) にあります。

### サイドパネルに「yugao につながりません」と出る

- `yugao chrome install` を動かしていないか、そのあとで `yugao` や `git` の場所が変わっています。端末でもう一度動かしてから、「もう一度確かめる」を押します。
- `yugao chrome install` は、動かした端末の `XDG_*` を写します。端末の設定を変えたときも、もう一度動かします。
- Google Chrome のためのものです。Chromium・Brave・Edge などには、つなぎの設定を置きません。

### 行に重ねても花が出ない

- 印に `off` と出ているなら、隠しています。パネルの「GitHub のページに出す」を入れます。
- 印に `!` と出ているなら、行を読めていません ([GitHub の画面が変わったとき](chrome.md#github-の画面が変わったとき))。
- 花が出るのは、PR の差分の全体の画面だけです。1 つのコミットの画面では出ません。
- 拡張を入れる (読み直す) 前から開いていたページは、読み込み直してください。

### 「この行は手元の差分と合いません」と出る

GitHub の画面と手元の差分が違います。たいていは PR が新しくなっているので、TUI で取り込み直してから、「もう一度確かめる」を押します。「空白の変更を隠す」で見ているときは、外してください。書いた文は残っています。

### 「yugao と拡張の版が違います」と出る

`yugao chrome install` を動かし、`chrome://extensions` で yugao の「再読み込み」を押し、GitHub のページを読み込み直します。

### PR を開いているのに「PR のページを開くと、ここに会話が出ます」と出る

拡張を入れる (読み直す) 前から開いていたページです。ページを読み込み直してください。

### 「このリポジトリは登録されていません」「この PR はまだ手元にありません」と出る

登録は `yugao repos add <owner/name>`、PR の取り込みは `yugao tui <owner/name>#<番号>` で行います。拡張からは取り込みません。

### macOS で「Google Chrome が "書類" フォルダ内のファイルにアクセスしようとしています」と聞かれる

Chrome が動かした yugao が、登録したリポジトリの store と git を読むためです (macOS は、Chrome の名前で聞きます)。書類・デスクトップ・ダウンロードなどの中にリポジトリがあるときに出ます。許さないと、そのリポジトリの会話は「手元の記録を読めません」になります。あとから許すには、「システム設定」→「プライバシーとセキュリティ」→「ファイルとフォルダ」の Google Chrome を開きます。

### 質問したのに答えが来ない

agent が会話を見張っていないと、答えは来ません。パネルに「見張っている agent が見つかりません」と出ていたら、agent に「この変更の会話を見張って」と頼みます。版を上げたあとは、agent の MCP サーバーも起こし直します。

## データの置き場所

| もの | 場所 | 中身 |
|---|---|---|
| store | `<リポジトリ>/.git/yugao/yugao.db` (と `-wal`・`-shm`) | 変更・スレッド・コメント・送り出しの操作。リポジトリごとに 1 つ |
| store の写し | `<リポジトリ>/.git/yugao/backups/yugao-v<版>-<時刻>-<乱数>.db` | store の形を移す前の写し |
| 送り出しのロック | `<リポジトリ>/.git/yugao/send.lock` | 同時に 1 つのプロセスだけが送るため |
| ほかの人の PR | ref `refs/yugao/pr/<番号>/` (`git for-each-ref refs/yugao/` で見る) | 取ってきた head と base、前の head (`keep/`) |
| 設定 | `$XDG_CONFIG_HOME/yugao/config.toml` (ふつうは `~/.config/yugao/config.toml`) | `[ui] theme`・`[ui] editor`・`[review] reviewers`・`[review] send`・`[review] approve_proposal`・`[store] migrate`・`[merge] cleanup`・`[agent] auto_request` |
| 横断の画面の登録 | `$XDG_CONFIG_HOME/yugao/folders.toml` | フォルダと、直下のリポジトリの名前と `owner/name` |
| 承認の鍵 | `$XDG_CONFIG_HOME/yugao/approval.key` (0600) と隣の `revoked-approvals` | 承認と PR の結び付きの署名。初めて承認するときに作る |
| エージェントの取り込みの数 | `$XDG_STATE_HOME/yugao/agent-sync.json` (ふつうは `~/.local/state/yugao/`) | `sync_reviews` の 1 時間 30 回を数える |
| 概要の左右の幅 | `$XDG_STATE_HOME/yugao/tui-layout.json` (0600) | TUI の概要の左の割合 (20〜80) 1 つだけ。消すと元の 40% に戻る |
| Chrome の拡張 | `$XDG_DATA_HOME/yugao/chrome/` (ふつうは `~/.local/share/yugao/chrome/`) と、Chrome の設定の `NativeMessagingHosts/io.github.amasok.yugao.json` | `yugao chrome install` が置くもの。会話は入らない。`yugao chrome uninstall` で消す |
| Chrome からの書き込みの数 | `$XDG_STATE_HOME/yugao/chrome-writes.json` (0600) | 1 分 10 回・1 時間 120 回を数える |

`XDG_CONFIG_HOME`・`XDG_DATA_HOME`・`XDG_CACHE_HOME`・`XDG_STATE_HOME` と `HOME` は、絶対パスのときだけ使います。XDG の変数が相対パスなら無視して `HOME` の下の既定を使い、`HOME` が空か相対パスなら、yugao は動かずに終了コード 2 で止まります (`version` を除く)。

`.git/yugao/` は、正しくは git の共通ディレクトリの下です。worktree やサブフォルダでは `.git` が別の場所を指すので、場所は `git rev-parse --git-common-dir` で確かめます (下のコマンドはこれを使っています)。

GitHub のトークンは保存しません (`gh` が持っています)。

## 消す・やり直す

**消す前に、yugao (TUI と MCP サーバー。sandbox の中のエージェントが使うものも) をすべて止めてください。**

### 1 つの変更をやめる

概要の `X` で閉じます。GitHub には何も送りません。送り出しの操作が残っているときは、先に `x` で捨てます。

### 1 つのリポジトリのデータを全部消す

```sh
d="$(git rev-parse --path-format=absolute --git-common-dir)/yugao" && ls "$d" && rm -rf "$d"   # store・写し・ロック
git for-each-ref --format='delete %(refname)' refs/yugao/ | git update-ref --stdin            # ほかの人の PR の ref
```

- 承認して送れていない操作も消えます。GitHub に出した PR・返信はそのまま残ります。
- このあとレビューを始め直すと、PR を出した変更は yugao から見えなくなっています。続けるときは、一覧の `N` (PR から始める) か、新しく始めた変更の概要の `B` で PR と結び直します。

### 前の版に戻す

store の形を移したあとは、古い版の yugao では開けません。yugao をすべて止めてから古い版に戻し、`$(git rev-parse --git-common-dir)/yugao/` の `yugao.db` と隣の `yugao.db-wal`・`yugao.db-shm` をよけて、`backups/` の写しを `yugao.db` の名前で置きます。移したあとに書いたものは消えます ([版を上げるとき](install.md#版を上げるとき-store-の形))。

写しがいくつもあるときは、いちばん新しいもの (名前の時刻が新しいもの) を使います。写しから戻した store は、`[store] migrate = "auto"` では移しません (同じ版の写しがもうあるため)。`enter` → `y` で移します。

### 「[store] migrate を使いません」と出る・自動で移らない

`[store] migrate = "auto"` ([開いたときに自動で移す](tui.md#開いたときに自動で移す-store-migrate)) を使わなかったわけが、続けて出ます。どのときも、`enter` → `y` では今までどおり移せます。

- 「リリース版でないビルドです」: `go install` や `go build` で作った yugao では効きません。リリースのバイナリ (Homebrew・リリースのページのもの) を使います。
- `config.toml` をほかの人が書ける・リポジトリの中にある・誤りがある: `chmod 600` にする、リポジトリの外に置く、誤りを直す。かっこの中にリポジトリの名前が出ているときは、その登録の場所を確かめられません (`R` でその行を見ます)。
- 何も出ずに移らない行は、リポジトリの管理 (`R`) の行にわけがあります: 「bare は自動で移しません」「前に作った写し (版 n) があるので、自動では移しません」「自動で移せませんでした: …」。開く先を指して起動したとき (`yugao tui acme/api#42` など) は、その起動では移しません。

### 承認の鍵を作り直す

`approval.key` を消すと、次に承認するときに新しく作ります。前の鍵で署名した、まだ送っていない承認は「承認の署名が合いません」で保留になり、PR の結び付きも確かめられなくなります (概要の `B` で結び直します)。鍵はリポジトリの外に置いてください (リポジトリの中の鍵は使いません)。

### 「取り消しの一覧 (revoked-approvals) が上限に近づいています」と出る

済んだ・捨てた承認の一覧が、上限 (4 MiB、およそ 10 万件) の 9 割を超えました。上限に達すると、済んだ承認の取り消しを記録できず、承認を捨てる・承認し直すこともできなくなります。動いている yugao をすべて終えてから、`approval.key` と `revoked-approvals` を**両方とも**消してください。**`revoked-approvals` だけを消さないでください** (捨てた承認が、また送れるものに戻りえます)。鍵と一覧は、使っているすべてのリポジトリで共通なので、影響もすべてのリポジトリに及びます。上の「承認の鍵を作り直す」と同じく、まだ送っていない承認は承認し直し、PR は結び直します。Web の承認の鍵 (passkey) も、TUI の `W` で登録し直します。

### 横断の画面の登録をやり直す

横断の画面の `x` で登録を外し、`a` で選び直します。`folders.toml` を消すと、すべての登録が消えます (リポジトリのデータは消えません)。
