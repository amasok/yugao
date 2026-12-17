# 設計: 出来事の JSONL・TUI を指して開く・PR を写す (`external-tools`)

Issue #197 の案 A・B・C。このファイルは全体と案 A (`yugao events`・`list_events`)・セキュリティ・決めること。`--reviews` の見回りは design-reviews.md。案 B (`yugao tui <どこ>`) と案 C (`agent_request`・`y`/`Y`) の画面は design-tui.md。

前提: #196 (`openspec/changes/tui-redesign/`) を段階 12 まで取り込んだあとの形。使う #196 の決まりは、ダッシュボード (design-dashboard.md)・移動の履歴 (design.md 3.1)・頼みごと `agent_requests` と `app.Request` (design-agent.md 3 章・design-store.md 4 章)・道具の一覧 25 (specs/agent-interface)。名前は架空 (acme/*・alice・bob)。

## 1. 全体

| 案 | 入り口 | 中身 | 段階 (tasks.md) |
|---|---|---|---|
| A | CLI `yugao events` | store の出来事をカーソルで読む・出し続ける。`--reviews` で GitHub の新着も | 1・2・3 |
| A | MCP `list_events` | store の出来事をカーソルで読む・待つ (GitHub の見回りは出さない、4 章) | 2 |
| B | `yugao tui <どこ>`・`--approvals` | 開いたときの画面を選ぶ | 4 |
| C | `app.Request` の出来事・TUI の `y`/`Y` | 頼みごとを出来事に。PR を指す文字列を写す | 1 (出来事)・5 (キー) |

## 2. store の出来事

### 2.1 種類

| `kind` | いつ書くか (同じ Tx で) | 書く所 | 欄 |
|---|---|---|---|
| `thread_handed` | 人がスレッドを agent に渡した | `app.Review.HandOff` (`internal/app/review.go`) | `count` (渡したスレッドの数) |
| `approval_queued` | 確認の画面が承認待ちになった | `Review.RequestReview` (番が人へ)・`Review.UpdateDescription` (PR を出したあとの書き換えの案)・`Review.ProposeReview` (ほかの人の PR の案)・`Sync.startTheirs` (`theirs.go`。ほかの人の PR を人の番で作ると `review_pr` が並ぶ)・`Sync.proposeLink` / `prepareLinkStart` (`link_propose.go` の `PutLinkProposal` の所。`link_pr`) | `approval` |
| `approval_sent` | 1 つの承認の操作が全部送れた | `sender.finish` (`internal/app/sender.go`) と `sender.recordFound` (`respond_send.go`。送れていたのを見つけて `done` にする所)。その `approval_id` の最後の操作が `done` になったとき | `approval`・`count` (送った操作の数) |
| `approval_rejected` | 人が承認待ちを捨てた | `Publish.Discard`・`Review.DiscardEdit`・`Sync.DiscardLinkProposal`。書き手が人 (`user:*`) のときだけ (agent が自分の案を取り下げたときは書かない) | `approval` |
| `approval_failed` | 送れなかった・保留になった | `sender.finish` で操作が `failed` か `held` に移ったとき。1 つの承認が移るたびに 1 回 (同じ承認の 2 つ目の操作では書かない。もう一度送ってまた失敗すれば、もう 1 行) | `approval`・`reason` (`failed`・`held`) |
| `agent_request` | 人が agent に頼んだ (#196 段階 10) | `app.Request` (`internal/app/requests.go`、#196 で新) | `request` (`req_…`)・`request_kind` (`reply`・`fix`・`review`)・`count` (対象のスレッドの数) |

- `approval` は `approval list` と同じ種類の名前 (`publish_pr`・`respond_pr`・`merge_pr`・`review_pr`・`edit_pr`・`link_pr`)。
- `approval_queued` は「承認待ちの一覧に行が増えうる時」に書く。一覧そのものは今どおり状態から作る (`approval list`)。出来事は知らせで、一覧の代わりではない。
- 書き手の欄 `by` は、入り口の種類 (`user`・`agent`) だけを書く。MCP のクライアントの名前は書かない (クライアントが名乗る文字列のため)。送り出しの `approval_sent`・`approval_failed` は、承認した人 (`user`)。
- 書かない所: 人が番を取り戻す (`TakeBack`)・agent が案を取り下げる (`DiscardReviewProposal`・agent の `DiscardEdit`。一覧の行は番で決まり、案の有る無しで消えないため)。
- 書くのは操作が成り立った Tx の中だけ。Tx が戻れば出来事も残らない。読むだけの操作・同期 (GitHub からの取り込み) では書かない。

### 2.2 表 (マイグレーション 1 つ。番号は #196 の 16〜19 のあと)

```sql
CREATE TABLE events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,      -- カーソルの元。消しても使い回さない
  at TEXT NOT NULL,                            -- 手元の時計 (RFC 3339、UTC)
  kind TEXT NOT NULL CHECK (kind IN ('thread_handed','approval_queued','approval_sent',
                                     'approval_rejected','approval_failed','agent_request')),
  change_id TEXT NOT NULL,                     -- 外部キーにしない (変更を消しても出来事は残る)
  approval TEXT CHECK (approval IS NULL OR approval IN
    ('publish_pr','respond_pr','merge_pr','review_pr','edit_pr','link_pr')),
  reason TEXT CHECK (reason IS NULL OR reason IN ('failed','held')),
  request TEXT CHECK (request IS NULL OR (length(request) <= 64 AND substr(request,1,4) = 'req_')),
  request_kind TEXT CHECK (request_kind IS NULL OR request_kind IN ('reply','fix','review')),
  count INTEGER NOT NULL DEFAULT 0 CHECK (count BETWEEN 0 AND 100000),
  by TEXT NOT NULL CHECK (by IN ('user','agent'))
);
CREATE TABLE event_meta (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  epoch TEXT NOT NULL CHECK (length(epoch) = 12)  -- 作ったときの乱数 (16 進 12 字)。store を作り直すと変わる
);
```

- 文の欄を持たない。本文・一言・題・パス・エラーの文は、表に入らない (7 章)。PR の番号・リポジトリ・変更の名前は、読むときに `changes`・`repo_meta` から引く。
- 書く関数は `internal/store/events.go` (新) の `Tx.AddEvent(e store.Event)` の 1 つ。値は型で決まった種類だけを受ける。
- 古い行: 書くたびに、行が 10,000 を超えていれば古い方から 1,000 行消す (同じ Tx)。
- `event_meta` はマイグレーションのときに 1 行作る。

## 3. `yugao events`

### 3.1 形

```sh
yugao events --jsonl                              # 今のカーソルを 1 行だけ出して終わる
yugao events --since <カーソル> --jsonl           # カーソルより後を出して終わる
yugao events [--since <カーソル>] --follow --jsonl # 出し続ける
yugao events --follow --reviews [--interval 5m] --jsonl   # GitHub の新着も見回る
```

- `--jsonl` は要る (無ければ「今は --jsonl だけです」で終わる、終了コード 2)。人の読む形は作らない。
- 範囲は `approval list` と同じ: リポジトリの外は全体の登録のすべて、中はそのリポジトリだけ。リポジトリの鍵は登録の `scope` (`owner/name`)。2 度登録したもの・`owner/name` の無いものは読まず、標準エラーに 1 行出す。
- store は読むだけで開く (`store.OpenReadOnly`)。作らない・移さない・git を動かさない。版が違う store・`events` の無い古い store は読まず、標準エラーに 1 行出す (`--follow` では、版が合ったら次の見張りから読む)。
- 書き手は無い (何も書かない)。`--reviews` のときだけ、今の `status --reviews` と同じく state のフォルダの `others-read.json` (時刻だけ) を書く。

### 3.2 1 行の形

```json
{"v":1,"kind":"cursor","cursor":"e1_a1b2c3d4.3f9a0c1b2d4e.120_c0ffee12.7a7b7c7d7e7f.9"}
{"v":1,"cursor":"e1_a1b2c3d4.3f9a0c1b2d4e.123_c0ffee12.7a7b7c7d7e7f.9","at":"2026-12-16T09:00:00Z","kind":"approval_sent","repo":"acme/api","change":"add-limiter","number":42,"approval":"respond_pr","count":3,"by":"user","summary":"承認した 3 件を送りました"}
{"v":1,"cursor":"e1_a1b2c3d4.3f9a0c1b2d4e.124_c0ffee12.7a7b7c7d7e7f.9","at":"2026-12-16T09:01:10Z","kind":"agent_request","repo":"acme/api","change":"add-limiter","number":42,"request":"req_01J…","request_kind":"reply","count":2,"by":"user","summary":"agent に返信案を頼みました (スレッド 2)"}
{"v":1,"at":"2026-12-16T09:05:00Z","kind":"review_requested","repo":"acme/web","number":318,"title":"Fix header layout","author":"bob","to":"team","team":"acme/frontend","summary":"レビューを頼まれました (チーム)"}
{"v":1,"at":"2026-12-16T09:05:00Z","kind":"my_pr_activity","repo":"acme/api","number":61,"title":"Cap webhook retry","reviews":1,"comments":2,"summary":"自分の PR にレビュー 1・コメント 2"}
{"v":1,"at":"2026-12-16T09:05:00Z","kind":"wait","retry_after_sec":1800,"summary":"GitHub の読みの上限です。1800 秒待ちます"}
{"v":1,"at":"2026-12-16T09:00:00Z","kind":"interval","interval_sec":720,"requested_sec":300,"summary":"登録の数から、見回りの間隔を 12 分にします"}
{"v":1,"cursor":"e1_a1b2c3d4.3f9a0c1b2d4e.4870_c0ffee12.7a7b7c7d7e7f.9","at":"2026-12-16T09:05:00Z","kind":"gap","repo":"acme/api","summary":"古い出来事は消えています。status を読み直してください"}
```

- 欄は種類ごとに決まり、無い欄は出さない。`v` は行の形の版 (今は 1)。
- `repo`・`change`・`number` は store から引く (`number` は PR が無ければ出さない)。`change` は CLI の `<change>` に渡せる名前。
- `summary` は yugao の決まった文 (i18n の組、言語は今の決め方) に、数と種類だけを差し込んで作る。外から来た文字列 (題・名前・一言) を入れない。
- `title`・`author`・`team` は GitHub から来た文字列で、GitHub の行 (design-reviews.md) にだけ出す。termsafe を通し、1 行に畳み、題は 200 バイト・名前は 100 バイトまでに切る。
- 1 行は 1 回の書き出しで、行ごとに flush する。出力先が閉じたら (EPIPE) 終わる (終了コード 0)。

### 3.3 カーソル

- 中を読まない前提の文字列。形は `e1_` のあとに、store ごとの `<鍵>.<epoch>.<seq>` を `_` でつないだもの (鍵の順)。`<鍵>` は登録の `scope` を小文字にそろえてから sha256 にかけた先頭 8 字 (16 進)。字は `[a-z0-9._]` だけ、8 KiB まで。合わない `--since` は「カーソルの形が違います」で終わる (終了コード 2)。
- 鍵でどのリポジトリの位置かを決め、epoch でその store が同じものかを決める。scope の名前そのものは入れない。
- 行の `cursor` は「その行までを読んだ」位置。ほかの store の位置は、それまでに読んだ所のまま入る。最後の行の `cursor` を残せば、次はその続きから読める (同じ秒の出来事や時計のずれで取りこぼさない)。
- 並べ方: store ごとの列は `seq` の順のまま崩さない。いくつかの store の列を、各列の先頭の `at` (同じなら鍵) で比べて 1 本に合わせる (k 本のマージ)。時計が戻って同じ store の中で `at` が逆になっても、`seq` の順は崩れず、途中でやめても取りこぼさない。
- 次のときは `kind: "gap"` の行を出してから読む。`gap` の行にも、読み直したあとの位置の `cursor` を付ける:
  - カーソルの鍵の store の epoch が違う (store を作り直した) → その store の初めから。
  - カーソルの seq が、残っている一番古い行より 2 つ以上前 (間を消した) → 残っている一番古い行から。
  - カーソルの seq が、その store の今までの最大の番号 (`sqlite_sequence`) より大きい (写しから戻した) → その store の初めから。
- カーソルに無い鍵の store (あとで登録したリポジトリ) は、今の終わりから読む (過去を出さない)。その位置は次の `cursor` に入る。
- 一時的に読めない store (版が違う・開けない) は、カーソルの位置をそのまま運ぶ。外すのは登録から消えたときだけ。
- カーソルの行 (`kind: "cursor"`) を出すとき:
  - `--since` を省いたときは、最初に 1 行 (`--follow` でも)。
  - 一度だけの読み (`--follow` なし) の終わりに、カーソルが渡されたものから変わっていて、最後に出した行の `cursor` と違えば 1 行 (出来事が 0 行でも、あとで登録した store の位置を運ぶため)。
  - `--follow` では、出来事の行なしにカーソルが変わったとき (登録が増えた・減った) に 1 行。
- 残すべきカーソルは、いつも「最後に出た行の `cursor`」だけ。

### 3.4 `--follow` と `--reviews`

- `--follow`: 各 store の `data_version` を 1 秒ごとに見て (今の TUI の見張りと同じ `app.DataVersioner`。読むだけの store `store.ReadOnly` に `DataVersion` を足す)、変わった store だけ読む。見張りのたびに、store のファイルが入れ替わっていないか (dev と inode) と版 (`Version`) も確かめ、変わっていれば開き直す (開いたままの読むだけの接続は、作り直した store の新しいファイルを読まないため)。版が合わなくなった store は 3.3 のとおり位置を運んで読まない。登録は 10 秒ごとに読み直す (`CachedBook`)。SIGINT・SIGTERM で終わる (終了コード 0)。
- `--reviews` (GitHub の新着の見回り) は design-reviews.md。

## 4. MCP の `list_events`

| 入力 | 型 | |
|---|---|---|
| `since` | 文字列 (省ける) | 3.3 のカーソル。省けば「今」から: `wait_sec` が 0 なら今のカーソルだけを返し、0 より大きければ今より後の出来事を待つ |
| `wait_sec` | 整数 0〜600 (既定 0) | 0 より大きければ、出来事が 1 つ来るまでその秒数まで待つ (`wait_for_review` と同じ待ち方) |
| `limit` | 整数 1〜500 (既定 200) | 返す行の数の上限 |
| `repo` | `[mcp] repos` のときだけ | 今の道具と同じ決まり。省けば、許したリポジトリのすべて (`get_status` と同じ) |

- 結果: `{"events":[…], "cursor":"…", "more":false}`。`events` の 1 つは 3.2 の store の行と同じ形 (`v`・`cursor` を含む)。`more` が true なら、`cursor` から続きを読む。
- 範囲: リポジトリの中のサーバーはそのリポジトリ、`[mcp] repos` では許したリポジトリだけ。CLI のリポジトリの外の範囲 (全体の登録) より狭い。カーソルの形は CLI と同じ。範囲が違うカーソルを渡すと、範囲に無い store の位置はそのまま運び、範囲にあってカーソルに無い store は今の終わりから読む (3.3)。互いに渡して続きが読めるのは、範囲が同じときだけ。
- 読むだけの道具: store に書かない・書き込みの回数に数えない (`get_approval` と同じ)。待つ道具なので、同時の数は `wait_for_review` と同じ数え方。
- GitHub の見回り (`--reviews`) は出さない。わけ:
  - 出来事を前回と比べて作るには、長く動くプロセスのメモリが要る。MCP の道具は呼ばれたときだけ動く。
  - 同じものは `get_status` の `reviews: true` (同じ上限の中) で読めて、前回との比べは agent の側でできる。
- `--tool-prefix` の名前の一覧・`testdata/repos_off.golden.json`・`guides.go`・instructions に足す。道具の数は 26 (`repos` があれば 27)。

## 5. TUI・CLI・MCP の表

| できること | TUI | CLI | MCP |
|---|---|---|---|
| store の出来事を読む・待つ | (画面に出る: 承認待ち・agent のタブ) | `events --since` / `--follow` | `list_events` (`since`・`wait_sec`) |
| GitHub の新着を見回る | ダッシュボード (60 秒の間隔の読み) | `events --follow --reviews` | 出さない (4 章。`get_status` の `reviews`) |
| 画面を指して開く | `yugao tui <どこ>` | (TUI を開くコマンドそのもの) | 出さない (agent は利用者の端末を開けない。web の画面を開く `open_approval_page` は今のまま) |
| PR を指す文字列を写す | `y`・`Y` | `status --json` の `repo`・`number` で組める | `get_status` で同じ |
| 頼みごとを受け取る | (頼む側 `@`) | `agent wait` (#196)・`events` の `agent_request` | `wait_for_request` (#196)・`list_events` の `agent_request` |

TUI に出来事の一覧の画面は足さない。出来事の中身は、すでにダッシュボードの承認待ちと agent のタブに出ている。

## 6. 案 B・C

design-tui.md。

## 7. セキュリティ

### 7.1 出すもの・出さないもの

| 出す | 出さない |
|---|---|
| 種類・時刻・数・カーソル | コメント・返事・下書き・提案の本文 |
| リポジトリの `owner/name`・PR の番号・変更の名前 | 頼みごとの一言 (`note`)・agent の申告 (`result_note`) |
| 承認の種類・失敗の種類 (`failed`・`held`) | 失敗のエラーの文 (GitHub から来た文を含みうる) |
| 頼みごとの id と種類と対象の数 | 承認の鍵・署名・指紋・web の URL とトークン・GitHub のトークン |
| 書き手の種類 (`user`・`agent`) | MCP のクライアントの名前・メール・手元のパス (worktree・store の場所) |
| GitHub の行だけ: PR の題・作成者・チームの名前 (termsafe・1 行・上限つき) | 自分の PR のレビューとコメントの中身 (数だけ) |

- **頼みごとの一言を出さないわけ**: 一言は人が agent に宛てた文で、`take_request` で受け取った agent だけが読む (#196 design-agent.md 3.1)。出来事のファイル (`>> events.jsonl`) は誰が読むか決まらないので、id だけを出し、中身は受け取りの道で読ませる。
- **他者の文を agent に見せない決まり**: 出来事には他者の文 (コメント) を出さない。`thread_handed` も数だけ。中身は今どおり、渡したスレッドを `list_threads` で読む。GitHub の題と作成者は、今の `get_status` の `reviews` と同じ範囲で、増やさない。
- **表に文を入れない**: `events` は文の欄を持たず、種類は CHECK で決まった値だけ。表を読まれても、出力より多くは漏れない。
- **端末の制御文字**: 出力は readmodel の型を termsafe の JSON (`termsafe.JSON`) で書く。`summary` は決まった文。GitHub の文は termsafe → 1 行 → 上限。
- **入力**: `--since`・`since` は字と長さ (8 KiB) を先に確かめ、epoch は 12 字の 16 進、seq は 10 進の 1〜2^63-1 だけ。store を名指すのは epoch だけで、パスや名前を入力から取らない。`wait_sec`・`limit`・`--interval` は範囲の外を断る。
- **大きさ**: MCP は 500 行・512 KiB (今の結果の上限) まで。CLI の一度の読みは store の残りの行 (10,000 まで) で上限がある。
- **書き込みの量**: 出来事を書くのは人の操作・送り出し・agent の `RequestReview`・`UpdateDescription`・`ProposeReview` で、agent の分は今の書き込みの回数 (1 時間 600 回) の中。行の数は 10,000 で切る。
- **GitHub**: `--reviews` は今の読みの道 (`internal/github`、トークンは api.github.com だけ) と上限を使い、新しい問い合わせを足さない (検索の欄を 2 つ足すだけ)。
- **出力の置き場所**: yugao はファイルを作らない (標準出力だけ)。docs に「リポジトリの中に置かない (git add -A で巻き込む)」と書く。

### 7.2 案 B・C の守り

design-tui.md 4 章。

## 8. 決めること

1. **MCP に出すもの** (4 章)
   - A (おすすめ): `list_events` で store の出来事だけを出す (`wait_sec` で待てる)。GitHub の見回りは出さず、`get_status` の `reviews` を使う。
   - B: GitHub の見回りも出す (MCP サーバーのプロセスが前回の一覧を持つ)。サーバーが落ちると基準が消え、agent ごとに上限を食う。
2. **`--reviews` を `--follow` なしで使えるか** (design-reviews.md)
   - A (おすすめ): 使えない。GitHub の行を store に残さないため、一度だけの読みでは前回と比べられない。
   - B: 前回の一覧を state のフォルダのファイルに残し、一度だけの読みでも比べる。始め直しの間の新着も出せるが、PR の番号と数をファイルに持つことになる (今の `others-read.json` は時刻だけ、という決まりから外れる)。
3. **`my_pr_activity` の数に自分の分を入れるか** (design-reviews.md)
   - A (おすすめ): 入れる (検索の `totalCount` だけで、問い合わせを増やさない)。自分が返事をしても 1 行出る。
   - B: 入れない。レビューとコメントの書き手を読むので、検索の大きさが増える (1 回の読みの費用が上がる)。
4. **PR を写すキー** (design-tui.md 3 章)
   - A (おすすめ): `y` で `acme/api#42`、`Y` で URL。
   - B: `y` で小さな選びを出し、`r` (`acme/api#42`) か `u` (URL) を選ぶ。
5. **見回りの間隔と GitHub の読みの上限** (design-reviews.md。2026-12-17 に #197 で質問者が A に決めた。延ばしたことは `kind: "interval"` の JSONL の 1 行で出す)
   - A (おすすめ・決定): 既定は 5 分のまま、見回りが上限の半分 (1 時間 15 回) を越えるときは間隔を延ばし、そう出す (リポジトリ 1 つ・owner 1 つで 12 分)。agent の読みの分を残す。
   - B: 見回りに、エージェントの読みとは別の上限を設ける (人が動かす入り口として数える)。5 分を保てるが、数える仕組みが 1 つ増える。
   - C: 5 分のまま。見回りだけで上限を越え、`wait` が続き、agent の `sync_reviews`・`get_status` の読みも止まることを docs に書く。

## 9. #196 と食い違う・確かめる点

- **道具の数**: #196 の specs/agent-interface は「25 (repos があれば 26)」と書く。この変更で 26 (27) にする。#196 を先に取り込み、この変更の spec はそれを書き換える (MODIFIED)。
- **頼みごとの届け方**: `agent_request` は、#196 の決めること 1 が A (store に積み MCP で受け取る) のときに意味を持つ。B (設定のコマンドを yugao が動かす) なら、出来事は「頼んだ」の知らせだけになり、外の agent は受け取れない。#196 で A に決まっていれば食い違いはない。
- **`y` のキー**: #196 のダッシュボードとレビューの画面のキーの一覧 (段階 12 の R7) に `y`・`Y` は無い。送る前の確認 (`sendAllView`) の `y` (承認) とは画面が違うのでぶつからないが、段階 12 のキーの一覧に足す。
- **起動の画面**: #196 の 7b はリポジトリの中を `repo:<ここ>` のダッシュボードで始める。`yugao tui <change>` もその上に積む形にし、起動の決まりは変えない。
