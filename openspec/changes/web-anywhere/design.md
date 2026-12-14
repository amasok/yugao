# 設計: 横断の `yugao web` (段 a) と、決めること

Issue #167 の後半。直リンク (`yugao web open`・ソケット・トークン・MCP) とテストは design-open.md。鍵 `scope`・`web_path` は spec `repo-scope`、今の `yugao web` は `openspec/changes/archive/2026-12-07-web-approval/` (以下「web-approval の design」)。

## 1. 段の分け方

| 段 | ブランチ | 中身 | 大きさ |
|---|---|---|---|
| a | `fix-167-wa` | 横断の `yugao web`、challenge v2、リポジトリごとのロック・版、`/c/<scope>/<change>` の道 (起動のトークンで入ったあとに使える)、ADR 0114、docs | 大 |
| b | `fix-167-wb` | 一度きりのトークンを複数、UNIX ソケット、`yugao web open [--print-url]`、裏で起こす、MCP の `open_approval_page`、docs | 中 |

段 a だけでも、利用者は端末から 1 つの `yugao web` で全部を承認できる。

## 2. 起動と、開くリポジトリ

```
$ cd /tmp && yugao web
yugao web: ブラウザで開きました。登録した 12 のリポジトリのうち、承認待ちは 3 つです
           (15 分なにもしなければ止まります。ctrl+c で止める)
```

- `wire.Locate` が `Cross` のとき (今は `ErrWebOutside`)、`wire.OpenCrossWeb` で横断の web を組む。リポジトリの中では今のまま。段 b の `web --serve` は、作業のフォルダと `Locate` によらず横断で起動する (ホームが dotfiles のリポジトリの中にある利用者でも同じに動く)。
- 起動の条件は今と同じ 3 つ (`[web_approval] enabled`・本人確認の鍵・承認の鍵) に、次の 2 つを足す。欠ければ終了コード 2。
  1. 横断の web のロック `<run>/web.lock` (`filelock`、待たない) が取れる。`<run>` は design-open.md 2.1 の 2 つの候補のフォルダで、**使える候補すべて**で取り、取った候補すべてでソケットを待つ (環境の違う 2 つの起動が別の候補を選んでも 2 つ目が断り、どちらの環境の `web open` もつながる)。取れなければ、ほかの横断の web が動いている (決めること 2)。
  2. 承認の鍵 (`approval.key`) が、**登録したすべてのリポジトリの外**にある (Issue のコメントの 10)。今の「起動したリポジトリの外」を、登録の各項目のパス (登録に書いたパスと、`FindRepo` が Lstat で見つけた共通ディレクトリ) に広げ、名前とファイルの両方で比べる (`safefile.Within`・`Under`)。git は動かさない。1 つでも中にあれば起動を断る。`web-credentials.json` と `<run>` のフォルダも同じに確かめる。段を開くとき (3 章) にも、そのリポジトリの作業ツリーと共通ディレクトリで確かめ直す (登録の変化、登録したパスの外の worktree)。
- **起動のときは store を読むだけ**。`approval list` と同じ `registryApprovals` (`wire/approval_list.go`) で登録を読み、`scope` ごとの段と件数を作る。git を動かさない・store を作らない・移さない・`web.lock` を取らない (ADR 0111 の決まりのまま)。
- **段を開いたとき** (利用者が段を押す・直リンクで来る) だけ、そのリポジトリを開く (3 章)。開けるのは同時に 20 リポジトリまで。

### 2.1 段の状態

段は `approval list` の `repos[]` の行と同じ状態に、web だけのものを足す。開けない段は理由を出し、選べない。

| 状態 | 出す文 | どこで決まる |
|---|---|---|
| `ok` | (件数) | 一覧の読み |
| `duplicate`・`mismatch`・`unreadable`・`missing`・`nodata` | `approval list` と同じ文 (名前は `readmodel` の定数のまま) | 一覧の読み |
| `older` | store の版が古いです。TUI で開いて移してください | 一覧の読み・開くとき |
| `newer` | この yugao より新しい store です。yugao web を止めて、新しい yugao で起動し直してください | 一覧の読み・開いたあと (5 章) |
| `no_meta` | GitHub の名前がまだありません。TUI で開いてください (`repo_meta` が空) | 開くとき |
| `bare` | bare の形は、まだ web で開けません。TUI で開いてください | 登録 (ghq-anywhere の段 8 まで) |
| `held` | ほかの yugao web が開いています | 開くとき (4 章) |
| `limit` | 同時に開けるのは 20 リポジトリまでです | 開くとき |

## 3. リポジトリを開く (段を開いたとき)

`POST /api/repos/open` (`{"scope": "acme/api"}`。状態を変える要求なので今の POST の守りを通す)。サーバーは次の順に行い、どれかで止まれば段の状態にする。

- **冪等と並行**: 開く処理は `scope` ごとに 1 つずつ (`CrossWeb` の mutex と `scope` → `webRepo` の表)。開いている段への要求は何もせずに成功を返す (ソケットの要求とページの `POST` が続けて・同時に来るため)。同じプロセスが同じ `web.lock` を 2 回取りにいかない。

1. 一覧の読みをやり直し、`scope` が `ok` で、bare でないことを確かめる。登録の `owner/name` から作った `scope` だけを鍵にする (spec `repo-scope`)。ブラウザから来た文字列は鍵を引くのに使うだけで、パスにしない。
2. store の版を開かずに読み (`store.OpenReadOnly` の版)、このビルドの版でなければ `older`・`newer` (移さない)。承認の鍵の置き場所を、このリポジトリで確かめ直す (2 章)。
3. `wire.Open` と同じ組み立て (`WithCommonDir(<登録の共通ディレクトリ>)`、`cross_repos.go` と同じ形) で、そのリポジトリの `Services` を開く。ただし **store を作らない・移さない** 開き方 (`openExisting`) にする。
4. `store.LockWeb` (待たない) を取る。取れなければ `held` にして閉じる。
5. `repo_meta` の `owner/name` が `scope` と同じか比べる (違えば `mismatch`、空なら `no_meta` にして閉じる。web の承認でも別のリポジトリに見せかけない)。
6. `Publish.WithWebCredentials` (鍵のファイルは全部で 1 つを分け合う)、`Publish.WithScope(scope)` (4.2) をつなぎ、確認の画面を作る (今の `WebScreens`、git を読む)。

開いたリポジトリは、サーバーが止まるまで (または 5 章で外すまで) 開いたままにし、`web.lock` を持ち続ける。20 が埋まっていて新しい段を開くときは、進行中の承認 (`session`) の項目にも、まだ結果を取りに来ていない送り出しにも関わらない段のうち、いちばん前に使ったものを 5 章の手順で放してから開く (決めること 4)。どれも放せなければ `limit`。

## 4. 同じリポジトリを 2 つの `yugao web` が扱わない

- ロックは今の `<共通ディレクトリ>/yugao/web.lock` 1 つ。横断の web は、**開いたリポジトリの分だけ**取る。
- 後から来た方が断る:
  - 横断の web が開いている (段を開いた) リポジトリで、中の `yugao web` を起動すると、今と同じく `ErrWebRunning` で断る。文を「ほかの yugao web (横断のものを含む) が開いています。`yugao web open` で開けます」に替える。
  - 中の `yugao web` が動いているリポジトリの段を、横断の web で開くと `held`。サーバー全体は動き続ける。
- 横断の web どうしは、2 章の `<run>/web.lock` で 1 つ。

## 5. 版と止まり方

- 止まるとき: ctrl+c・SIGTERM・利用が 15 分ないとき。利用に数えるのは、cookie つきの画面の読み・`POST`・トークンの使用だけ。**ソケットでトークンを作ることは数えない** (MCP やダッシュボードが呼び続けても止まる)。ただし作ったトークンが使えるよう、止まるまでの残りを 90 秒より短くしない。止まると、メモリの中のすべてを捨て、開いたリポジトリの `web.lock` と store を閉じ、`<run>/web.lock` を放す。
- **版**: 開いたリポジトリごとに版を見る (今の `VersionChanged` を `webRepo` ごとに)。変わったら、**そのリポジトリだけ**を外す (段を `older`・`newer` に)。
- **外す・放す手順** (版の変化と、決めること 4 の放し): `webRepo` は使っている処理の数 (`sync.WaitGroup` と閉じ始めの印、または RWMutex) を持つ。(1) 閉じ始めの印を付ける (2) 新しい処理 (`WebScreenAgain`・`ApproveVerified`・`Send`) を断る (3) 進行中のものを待つ (4) store を閉じる (5) `web.lock` を放す。その画面は一覧から除き、begin のあとの項目は finish で「閉じました」になる (ほかは承認する)。承認して積んだ操作は store に残り、次に開いた入口 (TUI・web) が送る。リポジトリの中の `yugao web` は今のまま (版が変わるとサーバーごと止まる)。

## 6. 画面

### 6.1 一覧 (`GET /`・`GET /c/<scope>/<change>`)

```
┌ yugao · 承認 ─ 登録した 12 のリポジトリ ──────────── 読んだ時刻 14:02:31 [読み直す] ┐
│ ▼ acme/api   承認待ち 2                                                            │
│   ☑ feat/login       PR を出す       push 3 コミット → main、PR「ログインの画面」 fp 3f9a1c0d22be │
│   ☐ fix/timeout      返信を送る      返信 2・解決 1                              fp 7c01e95b4a10 │
│ ▼ acme/web   承認待ち 1                                                            │
│   ☑ pr:34 (octocat)  レビューを送る  行のコメント 4・判定 COMMENT                 fp b2d8e04f9931 │
│ ▶ acme/cli   承認待ち 3   (押すと開きます)                                         │
│ ⊘ acme/infra 承認待ち 1   ほかの yugao web が開いています                          │
│ ⊘ acme/docs  承認待ち 2   bare の形は、まだ web で開けません。TUI で開いてください │
│                                                                                    │
│ 選んだ 2 件 (2 つのリポジトリ)                    [選んだ 2 件を Touch ID で承認]  │
└────────────────────────────────────────────────────────────────────────────────────┘
```

- 段は `scope` の順。初めはすべて閉じていて (▶)、押すと 3 章で開く (▼)。直リンクで来たときは、その段だけを開き、その画面を開いて目立たせる (行の枠)。
- 行の中身・選べない画面・「中身を開いた画面だけ選べる」は web-approval の design-web.md 1 章のまま。
- 「読み直す」は、開いた段の画面を作り直し (今の refresh、5 秒に 1 回まで)、閉じた段の件数を読み直す。
- 承認待ちのない段・`unscoped` の数は、末尾に 1 行でまとめる。

### 6.2 Touch ID の前の確かめ (`<dialog>`)

```
┌ 次の 2 件を承認します ─────────────────────────────┐
│ acme/api  feat/login     PR を出す     fp 3f9a1c0d22be │
│ acme/web  pr:34          レビューを送る fp b2d8e04f9931 │
│ 2 つのリポジトリにまたがります                         │
│                         [やめる] [Touch ID で承認]     │
└────────────────────────────────────────────────────┘
```

一覧はサーバーが `begin` で返したもの (`scope` を足す) から描く。

### 6.3 結果

画面ごとに `scope`・変更・結果 (承認した・送った・外れた「中身が変わりました」・「閉じました」) を出す。送り出しはリポジトリごとに動かし、リポジトリごとの送り出しの結果を出す。

## 7. 1 回の UV でリポジトリをまたぐ承認

### 7.1 challenge v2 (Issue のコメントの 3、案 A)

```
部分 (リポジトリごと)  P_s = JSON ["yugao-web-approval-part/v2", <部分の乱数 32 バイト>, <scope>,
                                    [[<change>, <kind>, <承認の指紋の全体>], …]]   (change の順)
全体                    T   = JSON ["yugao-web-approval/v2", <乱数 32 バイト>, [<SHA-256(P_s) の hex>, …]]  (hex の順)
challenge               = SHA-256(T)
```

- 全体には `scope` を書かず、部分のハッシュだけを並べる。部分ごとの乱数で、ほかのリポジトリの部分をハッシュから当てられないようにする。
- 項目は (`scope`, `change`) で区別する。1 つの変更から 1 画面・全部で 20 画面まで (Issue のコメントの 3)。`scope` は比べる形 (`ScopeKey`) で重なりを断る。
- リポジトリの中の `yugao web` も v2 (部分が 1 つ) にする。`scope` は今の `repoOf(preview)` (store の `owner/name`) のまま。v1 は作らなくなり、読み手もない (`web_approvals` は送る前の確かめに使わない)。

### 7.2 型と置き場所

- `app.ChallengeInput` を v2 の形にする: `NewChallengeInput(parts map[string][]ChallengeItem)` (ポート `Publisher` から外し、`app.WebProver` のメソッドにする)、`JSON()` は T、`Part(scope) ([]byte, bool)` は P_s。
- `app.WebProver` (新): 鍵のファイル (`WebCredentials`)・乱数・使った challenge の表 (`webProved`) を持つ。今の `Publish.NewWebProof` をここへ移す。**1 つのサーバーに 1 つ**で、横断の web では全リポジトリの `Publish` が分け合う。sign count は証明 1 つにつき 1 回だけ上げる (Issue のコメントの「sign count を 2 回上げない」)。
- `WebProof.take(scope, change, kind)`: 項目を使い切る。同じ (`scope`, `change`) の 2 回目は断る。
- `Publish.ApproveVerified(ctx, by, preview, proof)` は形を変えず、中で:
  1. `p.scope` (wire が `WithScope` で渡したもの。中の web では空で、`repo_meta` の `owner/name` を使う) の部分 P_s が証明にあり、その SHA-256 が T の並びにあり、SHA-256(T) が確かめた challenge と同じ。
  2. トランザクションの中で `repo_meta` の `owner/name` が `scope` と同じ (今と同じ比べ)。
  3. 作り直した指紋が P_s の項目と同じ (今と同じ)。

### 7.3 記録 (各 store に `user:web`)

- 操作の行の `approved_by = 'user:web'` と承認の鍵の HMAC は今のまま。
- `web_approvals.challenge_input` には、base64url の `["yugao-web-approval-record/v2", <T のバイト列の base64url>, <自分の P_s のバイト列の base64url>]` を入れる (JSON の値として入れ子にしない。書き直しでバイト列が変わると SHA-256 を確かめ直せないため)。T にはほかのリポジトリの部分のハッシュしかないので、sandbox が読める `.git/yugao/yugao.db` に、ほかのリポジトリの名前と change の ID は残らない。記録から「この P_s が、署名した challenge に入っていた」を確かめ直せる。
- マイグレーションは足さない (列は TEXT のまま)。

### 7.4 流れ

```
ブラウザ                     横断の yugao web                                      各リポジトリ
 begin {ids} ────────────▶ 画面ごとに作り直して比べる (今の 1・2)  ─── WebScreenAgain ─▶ acme/api, acme/web
                           変わった画面だけ外す
                           scope ごとに部分を作り、T と challenge
 ◀──── challenge・一覧 (scope つき)
 get (Touch ID 1 回)
 finish {assertion} ─────▶ 確かめ (web-approval の design 3.2)
                           WebProver.NewWebProof (sign count 1 回)
                           画面ごとに、その scope の Publish.ApproveVerified ─▶ それぞれの store に user:web
                           承認したリポジトリごとに Send
 ◀──── 画面ごとの結果
```

- **選んだあとに 1 つが変わったら、その画面だけ外れる**: begin では作り直した指紋・出した JSON・最後の承認を比べて外す (今のまま)。finish では画面ごとに別のトランザクションで `ApproveVerified` し、変わった画面は `ErrChangedSinceProof` で外れ、ほかは承認する (web-approval の design 8 章の 5 のまま)。
- 画面の id は今と同じくサーバーの乱数で、(`scope`, change, kind) はサーバーのメモリにだけある。ブラウザから `scope` を受け取って承認先を決めない。
- `session` に (`scope` → 部分) を持ち、begin のあとに外したリポジトリ (5 章) の項目は finish で「閉じました」にする。

## 8. TUI・CLI・MCP のそろえと層

| できること | TUI | Web | CLI | MCP |
|---|---|---|---|---|
| 横断の承認待ちの一覧 | 横断の画面 (●⏸✗) | 横断の web の段 | `approval list --json` | `list_approvals` (サーバーのリポジトリ) |
| その画面を開く | 行から入る | `/c/<scope>/<change>` | `yugao web open` (段 b) | `open_approval_page` (段 b、決めること 3) |
| 承認 | ○ | ○ (本人確認) | × | × |

- **層**: `internal/webui` は今と同じ入口の層。リポジトリごとの口 (`Publisher`) を `scope` で引く表 `Repos` (ポート) を `Options` に足す。登録・ロック・store の開き方は `wire` (`web_cross.go`) に置き、`webui` は `workspace`・`store` を import しない。
- **archtest**: `WebProver.NewWebProof` は webui だけ (今の `NewWebProof` の決まりを移す)。`wire.OpenCrossWeb` は `cmd/yugao` だけ。

## 9. 決めること

推奨を先頭に置く。

1. **横断の web が git を動かす時機**
   - A (推奨): 段を開いたとき (と直リンクで来たとき) だけ。起動と閉じた段は store を読むだけ。ADR 0111 の「利用者が開いていないリポジトリで git を動かさない」をそのまま守れ、登録が多くても起動が速い。
   - B: 起動のときに、承認待ちのある 20 リポジトリまでをすべて開く。1 画面目で全部見えるが、起動のたびに最大 20 のリポジトリで git が動き、`web.lock` も全部取るので、中の `yugao web` が使えなくなる。
2. **横断の web が動いているときに、もう一度リポジトリの外で `yugao web` を起動したら**
   - A (推奨): 動いているものを開く (段 b のソケットで `/` のトークンを頼み、ブラウザで開いて終わる。`--print-url` なら URL を出す)。段 a の間は B のふるまい。
   - B: 「ほかの yugao web が動いています。`yugao web open` で開けます」と断る (終了コード 2)。
3. **MCP に出すか** (TUI・CLI・MCP をそろえる方針。承認の口は渡さない)
   - A (推奨): `open_approval_page` (`change`) を足す。サーバーのリポジトリの変更の画面を、**動いている** `yugao web` に頼んで、web のプロセス自身が利用者のブラウザで開く。トークンは web のプロセスの外に出ず、MCP にも URL を返さない。web を起こさない。1 分に 1 回まで。承認はできない (Touch ID は利用者が押す)。エージェントが「承認をお願いします」と画面を出せる。
   - B: A に加えて、動いていなければ起こす。エージェントの環境 (XDG など) で web が起きるので勧めない。
   - C: 出さない (`list_approvals` の `web_path` だけ)。エージェントが画面を出せず、利用者がダッシュボードか端末から開く。
4. **開いた段 (リポジトリ) をいつ放すか**
   - A (推奨): サーバーが止まるまで持つ。20 が埋まったら、承認中でない段のうちいちばん前に使ったものを放して開く (3 章)。止まるのは利用が 15 分ないとき (ソケットの呼び出しは数えない)。
   - B: A に加えて、ページで段を閉じたら放す。中の `yugao web` とすぐ入れ替えられるが、閉じる要求と画面の扱いが増える。
   - C: 止まるまで持ち、20 で `limit`。作りは最も小さいが、直リンクが開けなくなることがある。
5. **Windows での `yugao web open`**
   - A (推奨): 使えない (「Windows では使えません。`yugao web --print-url` を使ってください」)。横断の `yugao web` 自体は動く。ソケットがないので、決めること 2 は B のふるまいになる。Windows の AF_UNIX は相手の利用者を確かめにくい。
   - B: 名前つきパイプで作る。作る量と確かめが増える。

## 10. 残るもの

- **トークンは同じ uid のプロセスに対して秘密ではない**。sandbox の外で同じ OS ユーザーとして動くプロセス (シェルを使えるエージェントを含む) は、`yugao web open --print-url` を動かしてトークンつきの URL を得られ、`config.toml`・鍵のファイルも書ける (ADR 0100・0112 のまま)。トークンを持つ者ができること: 画面 (エージェントに見える範囲) を読む、ページの CSRF を使って begin を送り利用者の進行中の承認を捨てさせる (邪魔はできる)、段を開いて git を動かし `web.lock` を取る。できないこと: 承認 (UV と origin の結び付きが要る)。ADR 0114 にも書く。
- `open`・`xdg-open` の引数の URL (トークンつき) は、一瞬、ほかの OS 利用者にも `ps` で見える (今からある。トークンは 60 秒・1 回)。
- **cookie は port で分かれない**: `yugao_<port>` の cookie は、同じブラウザで開いたほかの `localhost:<別の port>` のサーバー (ダッシュボードなど) にも送られる。そのサーバーは画面を読めるが、承認はできない (UV が要る。POST は `Origin` と `Sec-Fetch-Site` も見る)。今の `yugao web` から変わらない。docs に「ダッシュボードの側で cookie をログに書かない」を足す。
- 横断の web で開いた段のリポジトリでは、利用者が段を押したときに git が動く (読むだけの git、`gitrepo.Environ` の `Read`)。
