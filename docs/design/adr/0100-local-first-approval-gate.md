# ADR 0100: レビューはローカルで行い、GitHub への書き込みはユーザーの承認のあと送り出しからだけ行う

- 状態: 採用
- 日付: 2026-12-04
- 関係: [集約と不変条件](../aggregates.md) の「送り出しの操作」、[ADR 0101](0101-actor-by-entry-point.md)

## 背景

- yugao では、エージェントがコメントの下書き・修正コミット・返信を作る。GitHub に一度出したものは他者に通知が飛び、取り消せない。
- エージェントは利用者の指示を取り違えたり、PR の本文やコメントに書かれた指示 (プロンプトインジェクション) に従ったりする。だから、エージェントの判断だけで GitHub に書く経路があってはいけない。
- 一方で、ローカルの往復 (ユーザーのコメント → エージェントの修正 → ユーザーの確認) は何度してもよく、速くあってほしい。

## 決めたこと

1. **レビューのデータはローカルが持ち主**。変更・スレッド・コメント・下書きはローカルの SQLite に置く ([ADR 0106](0106-local-store.md))。流れ 1 の往復は GitHub に触れない。
2. **GitHub に書く経路は送り出し (outbox) の 1 つだけ**。push・PR の作成・返信・スレッドの解決・レビューの作成・merge は、すべて送り出しの操作として積んでから送る。`internal/github` の書き込みの関数を呼んでよいのは `internal/ghsync` の送る部品だけ、`git push` を呼んでよいのは `internal/gitrepo` の push の関数を送る部品から呼ぶときだけにし、archtest で確かめる。
3. **操作を積むのは承認だけ**。承認 (`Approve`) は TUI の確認の画面から、書き手が `user:tui` のときだけ呼べる。CLI と MCP には承認・送り出しの道具を作らない。本人確認 (WebAuthn) を通った手元の Web の承認 (`user:web`) を、のちに 2 つ目の人の入口として足した ([ADR 0112](0112-web-approval-with-user-verification.md))。
4. **承認は内容に結ぶ**。承認は送る内容の指紋 (SHA-256) を持ち、送る直前に今の内容から計算し直して違えば送らない (`held`)。承認したあとにエージェントがコミットを足したり本文を直したりしても、ユーザーが見ていない内容は送られない。
5. **送ったか分からないときは照合する**。作成の操作は印 (`<!-- yugao:op=… -->`) を付けて送り、分からなければ GitHub を探してから決める。利用者に判断を押し付けない (asagao の照合の作りを持ってくる)。
6. **承認したらすぐ送る**。TUI は承認のあとその場で送り出しを動かし、結果 (送れた / 分からないので照合中 / 断られた / 止めた) を表示する。オフラインなら積んだままにし、次に TUI を開いたときか `r` で送る。
7. **承認に署名する**。ホストだけが持つ鍵 (`$XDG_CONFIG_HOME/yugao/approval.key`、32 バイト、0600、初めて承認するときに作る。リポジトリの中には置かない) で、承認で積んだ操作の行 (指紋と payload を含む、変わらない列) に HMAC-SHA256 を付ける。送る前 (承認の直後・起動時・`ctrl+r`・`r`) に必ず確かめ、合わない・無い行は送らずに `held` にして、TUI にわけを出す。
8. **push のときに動くものを見せて、承認に含める**。push はリポジトリの設定とフック (`pre-push` など) をそのまま使う。そのかわり確認の画面に、push のときに動くフック (`core.hooksPath` の先を含む) と、コマンドを動かす・送り先を変える git の設定 (`core.sshCommand`・`credential.*`・`url.*.insteadOf` など) を、どこで決まっているか (リポジトリの `.git/config` か、利用者の `~/.gitconfig` か) と一緒に出す。この一覧の digest を指紋に含め、承認のあとに変われば `held` にする。

## 理由

- 経路を 1 つにすると、「承認なしに書かない」を 1 か所 (送り出しの入口と送る直前) で確かめられ、テストも 1 か所で済む。
- 指紋で内容に結ぶと、承認と送信の間の書き換え (エージェントの割り込み) を見つけられる。asagao の確認札 (`--dry-run` → `--confirm`) はエージェント自身が送る前提の手すりだったが、yugao ではエージェントに送る道具をそもそも渡さないので、札は要らない。
- 承認のあとすぐ送ると、ユーザーは結果をその場で見られる。積むだけにすると「送ったつもり」が起きる。

## 結果

- エージェントに「PR を出して」と頼んでも、エージェントは確認の画面を開くよう案内するだけになる (MCP の道具の説明にそう書く)。往復は 1 回増えるが、送る前にユーザーが必ず中身を見る。
- 同じ OS ユーザーで動くプロセスは DB を直に書けるので、この関門はローカルのセキュリティの境界ではない。エージェントが `gh` や `git push` を直に使うことも yugao では止められない。README に、エージェントの許可の設定で `gh pr create`・`gh api`・`git push` を確認つきにすることを勧める ([ADR 0101](0101-actor-by-entry-point.md))。
- **Docker Sandboxes (sbx) のときは、sandbox が境界になる**。エージェントは sandbox の中で動き、yugao はホストで動いて MCP gateway 越しに使われる (`sbx mcp add … --command <yugao> --args mcp`)。トークンは sandbox に入らない。ただし sandbox はワークスペース (リポジトリ全体、`.git` を含む) をホストと同じパスでマウントして書けるので、`.git/yugao/yugao.db`・`.git/config`・`.git/hooks` は sandbox の中から書き換えられるものとして扱う。
  - DB に操作の行を書き足しても、承認の鍵はワークスペースの外にあるので署名を作れず、送られない (決めたことの 7)。
  - `.git/config` やフックを書き換えて、ホストでの push のときにコマンドを動かそうとしても、確認の画面に出て (リポジトリの中のものには印を付ける。clone したままの `remote.<remote>.url`・既定の `fetch` は、見せ方だけ「ふつうの設定」として印なしで最後に出すが、一覧と指紋には入る)、承認のあとの書き換えは `held` になる (決めたことの 8)。
  - `git ls-remote` はリポジトリの外の空のフォルダで動かすので、リポジトリの設定を読まない (確認の画面を開いただけでは、リポジトリの中の設定は何も動かない)。`git push` と upstream の設定には、値が 1 つの設定 (`core.sshCommand`・`core.hooksPath` など) を承認したときの値で `-c` を付けて固定する (コマンドラインの `-c` はリポジトリの設定より強い)。
  - git が読む歴史と送る歴史をそろえる。`refs/replace/*` と `info/grafts` は sandbox が書けるが、置き換えは読む git (差分・ログ・プレビュー) にだけ効き、push の pack-objects は置き換えを使わない。そのままだと、確認の画面には無害なコミットを見せ、本当のコミットを送れる (承認の指紋は oid だけを縛るので気づけない)。そこで yugao の git はすべて (`gitrepo.Environ` の `Read`・`Net`・`Ghq`)、`GIT_NO_REPLACE_OBJECTS=1` で置き換えを使わず、`GIT_GRAFT_FILE` を存在しえないパス (null デバイスの下の名前) に向けて grafts を読まない。git 2.42 より前はリポジトリの `core.useReplaceRefs=true` が環境より強いので、`-c core.useReplaceRefs=false` もコマンドラインに付ける (`gitCmd`)。`objects/info/commit-graph` も sandbox が書け、git はコミットの tree と親をそこから読んでコミットの中身と比べないので、`-c core.commitGraph=false` で読まない (push の子の git にも `GIT_CONFIG_PARAMETERS` で伝わる)。grafts を見つけたら断る形にしなかったのは、確かめから送るまでの間に書かれると防げないため。git がそもそも読まなければ、その間がない。`GIT_GRAFT_FILE` を null デバイスそのものに向けないのは、git が grafts の廃止の案内を毎回出すため。(test-env の design-process.md 3.4 では `GIT_REPLACE_REF_BASE`・`GIT_NO_REPLACE_OBJECTS` を「わざと外さない」としていたが、この決まりで置き換える。`GIT_REPLACE_REF_BASE` は置き換えを使わないので効かない。)
  - git は tree と blob を読むとき、中身のハッシュが oid と合うかを確かめない。sandbox がオブジェクトのファイル (loose や pack。同じ oid で中身の違う写しを別の pack や loose に置く) の中身を差し替えると、読む git には別の中身が見え、送る側はリモートにすでにある本当のオブジェクトで済ませられる (承認の指紋は oid だけを縛る)。そこで yugao は、見せる前と送る前に、読むオブジェクトを `git cat-file --batch` で読み直し、Go でハッシュ (oid の長さで SHA-1 か SHA-256。リポジトリの設定は読まない) を計算し直して oid と比べる (`gitrepo/objcheck.go`)。合わなければ見せず、承認も送り出しもしない。GitHub は受け取った中身のハッシュを計算し直すので、送られて届くものは必ず oid の本当の中身になり、yugao が確かめて見せたものと一致する。
    - 差分 (`Diff`): 両側のコミットと root の tree、`git diff-tree -r -t --no-renames` に出る両側の tree と blob をすべて確かめ、確かめた bytes を yugao の一時のオブジェクトのフォルダ (リポジトリの外) に loose として書き、git diff はそのフォルダだけを読む (`GIT_OBJECT_DIRECTORY`、alternates なし)。確かめる git と見せる git を別々に `.git` から読ませると、同じ oid を 2 つの pack に置いたとき、git が pack をたどる順 (前に見つけた pack を先に見る) が読む順で変わるので、確かめる側に本物・見せる側に偽物を決まって読ませられるため。base 側も確かめるのは、base 側の blob を差し替えると、消した行を隠すなど見せ方を偽れるため。確認の画面の前だけでなく、レビューのときの差分も毎回確かめる (レビューのときだけ偽物を見せて、承認の前に戻す、を防ぐ)。
    - ファイルのプレビュー (`File`): コミット → tree → blob を 1 つずつ読んでは確かめ、tree の中身は Go で解いてたどる。返す中身は確かめたその bytes そのもの。
    - 承認の画面のコミットの一覧 (`Commits`): コミットを 1 つずつ読んで確かめ、件名は確かめた bytes から Go で取る。
    - 承認の画面・承認・送り出し (`app` の `approvalLocal.current` から `CheckObjects`): 送る範囲 `rev-list --objects <head> --not <merge-base>` のすべて (コミット・tree・blob)、base (remote-tracking) から merge-base までのコミット、画面がコミットを並べる起点 (変更の base) からのコミット。`current` は画面・承認 (`build`)・送り出し (`sendPublish`) のどれでも通るので、承認のあとに差し替えても送らない (保留になる)。
    - 上限: 1 回の確かめで 200,000 個・1 GiB まで、読む時間は 2 分まで。超えたら「確かめられない」として断る (見せない・送らない)。黙って通さない。大きすぎて断られたときは、手で `git push` するなど yugao の外で扱う。
    - コミットと root の tree は、git 自身も読むとき (rev-parse・merge-base などの parse) にハッシュを確かめるので、差し替えると git のエラーで止まることもある。どちらでも断る。
    - 案 b (オブジェクトをリポジトリの外の一時リポジトリへ移し、`index-pack` に確かめさせて、そこで読む) はとらなかった。読むたびに写しを作る重さに見合わない。
    - 差分の git は、確かめた写しを置いた yugao の一時の bare リポジトリ (設定・`info/`・index・作業ツリーなし、HEAD は生まれていないブランチ) で動かし、属性を読ませない (`core.attributesFile` は空、`GIT_ATTR_NOSYSTEM=1`、属性は空の tree から。環境の `GIT_ATTR_*` は外す)。どのファイルをバイナリとして出すかは、git が中身の bytes から決める。
  - 残るもの: 修正コミットの trailer を読む `Log` は、確かめずに git log で読む (見せる中身ではなく、スレッドとのつなぎに使う)。ファイルの大きさ (`FileSize`) も確かめずに読む (中身は `File` が確かめる)。merge-base より古い base の歴史 (確かめない) のコミットを差し替えると、送る範囲のコミットの一覧から一部を隠せる。そのとき push の pack-objects も同じ歴史で除くので、GitHub にないコミットは届かず push が失敗する。SHA-1 は Go の `crypto/sha1` で計算するので、git の sha1dc のような衝突攻撃の検出はない (GitHub の側の sha1dc が断る)。
  - 承認の base (remote 追跡の ref。refspec のない bare ではローカルの base のブランチ) は、手元の ref なので sandbox が動かせる。差分・コミットの一覧・オブジェクトの確かめ・承認の指紋は base..head だけを見るが、push は base の GitHub にないコミットも送る。そこで、確認の画面を開くとき (`completePublish`) と push を送る直前 (`sendPublish`) に、base を GitHub と照らし合わせる (`githubBase`): GitHub の base (ls-remote) と同じか、手元の git でその祖先なら通す。GitHub の base が手元にない (fetch していない) ときは、GitHub に base のコミットがあるか (`CommitExists`) を問い合わせ、あれば通す (GitHub にあるコミットは歴史ごとある)。どれでもなければ画面を開かず、送る前なら `held` にする。GitHub を読めないときは送らずに `pending` のまま。
    - 手元の git での祖先の判定は sandbox が書き換えうるオブジェクトで行うが、git push も同じ歴史で送るものを除くので、偽の歴史で通しても GitHub にないコミットは届かない (push が失敗する)。同じ歴史を見せるため、yugao の git には replace・grafts・commit-graph に加えて pack の bitmap も読ませない (`pack.useBitmaps=false`・`push.useBitmaps=false`)。
    - 残るもの: GitHub の `object(oid:)` は、同じ fork のネットワークのほかのリポジトリのコミットも返しうる。そのコミットは既に GitHub にあるので、通しても新しい中身は出ない。
  - 修正コミットの件名 (`Subjects`、スレッドの修正コミットの表示) も、見つかったコミットを読み直してハッシュを確かめてから出す。ハッシュの合わないコミットは、無いものと同じく出さない。
  - 承認を捨てたとき・PR を作り終えたときは、その承認の id を鍵の隣のファイル (`revoked-approvals`) に書く。DB の状態を `pending` に書き戻しても送らない。
  - 残るもの: 値が複数になる設定 (`credential.helper`・`url.*.insteadOf`) と、フックの中身は固定できない。一覧は送る操作の前と、`git push`・upstream の設定の直前にもう一度読んで比べるが、その直後から git がそれらを読むまでの間 (数 ms) に書き換えられると防げない。フックがワークツリーのファイル (sandbox が書ける) を呼ぶときは、その中身も確かめられない。確認の画面の「⚠ リポジトリの中」の印は、そのことをユーザーに知らせるためのもの。
  - 残るもの: 保留・失敗のままの承認 (捨てても済んでもいないもの) は、DB の状態を書き換えれば送り直させられる (署名は合う)。送られるのはユーザーが見て承認した内容だけで、同じ PR の二重作成は照合で防ぐ。sandbox の外の、同じ OS ユーザーのプロセスは引き続き境界ではない。
