# 設計: 動いている `yugao tui` に開く先を渡す (`tui-open`)

Issue #217。合意した案 (Issue のコメント) の 1〜6 と、あとから足した MCP の道具 `open_in_tui` を形にする。同じ求めの asagao (asagao#297、`asagao open`。承認済みの設計は asagao の `openspec/changes/tui-open/`) と、呼ぶ側 (hub) から見て同じになるようにそろえ、yugao の作りの上でそろえられないものだけを残す (0 章)。

この文書は、ソケットの土台・受け口・やりとり・選び方・CLI・MCP・守りを書く。受けた TUI の動き (移るか届けるだけか・書きかけ・`ctrl+o`・`--approval`) は design-tui.md。

## 0. asagao とそろえたもの・残した違い

### 0.1 そろえたもの

| 項目 | 決め |
|---|---|
| 名前の形 | `^[A-Za-z0-9._-]{1,64}$`。大文字と小文字は別、完全一致で比べる |
| 同じ名前 | 後から起動するほうを端末を取る前に断る (終了コード 4)。名前で答えた TUI が答えない・名前のソケットにつながらないがロックが持たれている → `not_answering` (2)。名前が合わない答え → 3。asagao の `ambiguous_name` は、yugao では名前のソケットが 1 つ (`n-<鍵>.sock`) だけなので起きず、出さない |
| 受け口の置き場所 | いつも `$XDG_STATE_HOME/yugao/tui/` (0700)。名前の無い TUI は `<pid>.sock`、名前のある TUI は `n-<鍵>.sock` と `n-<鍵>.lock` (`<鍵>` は名前の SHA-256 の先頭 16 バイトの 16 進) |
| やりとり | `info` と `open` の 2 つ。答えは `{"info":{…}}`・`{"state":…}`・`{"error":<短い印>}`。1.5 秒で答えなければ `queued` |
| 選び方 (名前なし) | `--to` → 1 つだけ → (フォルダの鍵にあたるもの) → 最後に操作したもの。名前のある TUI と、受け口を切った TUI は入れない |
| `--json` | `v`・`delivered`・`state`・`pid`・`name`・`chosen_by`・`candidates`・`tui` |
| `--list`・`--to` | 同じ |
| 人かエージェントか | `from` は `cli` か `mcp:<名前>`。送るコードの経路だけで決める |
| 届けるだけにする条件 | 1.5 秒より遅れた・エージェントから・書きかけ・最後のキーから 2 秒以内・承認を見ている最中に `--approval`・移ってから 1 秒以内 (design-tui.md 1 章) |
| 届いた先 | 1 つだけ覚え、10 分で捨てる。`ctrl+o` で移る |
| 移った直後 | 0.4 秒はキーとマウスを捨てる。承認の確認画面は、開いてから 1 秒は確定のキーを受けない |
| 回数 | `open` は 1 分に 10 回 (超えたら 2)。`info` は数えない |
| 設定 | `[ui] remote_open` (既定は有効、`false` で `open` を断る `off`、2) |
| MCP | `open_in_tui` の答えは CLI の `--json` と同じ形。届かないときもエラーにせず `delivered: false` と `reason` |

### 0.2 残した違い

| 項目 | asagao | yugao | わけ |
|---|---|---|---|
| 開く先 | `--task`・`--project`・`--view`・`--approval <apv_…>` | 引数 `<owner/name>:<change>`・`<owner/name>#<番号>` と `--approval` (その変更の確認画面) | 開くものが違う (合意どおり) |
| フォルダの鍵 (`--folder`) | 呼んだフォルダと TUI のフォルダの鍵を比べる | 開く先のリポジトリと、TUI が中で起動したリポジトリ (`scope`) を比べる (`chosen_by: "repo"`)。ほかのリポジトリの中の TUI には渡さない。`--folder` は無い | 合意 2。yugao の開く先は自分のリポジトリを名指している |
| 形の誤りの終了コード | 1 | 2 | yugao の CLI (`yugao tui <形の誤り>`・`web open`) は形の誤りを 2 にしている (合意 3 の「`web open` と同じ」) |
| 別のデータの印 | `store` (store.db のパスのハッシュ) | `home` (`HomeMark`、設定・データ・キャッシュのフォルダのハッシュ) | yugao の store はリポジトリごとで、TUI は複数の store を開く。設定のフォルダの印が同じ役 (web と同じ) |
| 回数の数え方 | `open` を TUI ごとに 1 分 10 回 | `from` の種類 (`cli`・`mcp`) ごとに 1 分 10 回 | エージェントが回数を使い切って hub の切り替えを止めないため (設計レビューの指摘) |
| 1 回の大きさ | 4 KiB | 1 KiB | 開く先は 1 つの文字列 (300 バイトまで)。合意 6 |
| 画面に出す長さ | 24 桁 (名前は 16 桁) | 80 字 (書き手の名前は 16 桁) | 合意 6 |
| `open_in_tui` の範囲 | 制限なし | `target` は MCP サーバーのリポジトリ (と `[mcp] repos` で許したもの) だけ | yugao の MCP は扱うリポジトリを決めている (ADR 0115) |
| `--json` の `scope` | 無し | 選んだ TUI の範囲 (`"acme/api"` か `""`) | 合意 4 |
| 移った先で出る y/N | 無い | ソケットから移ったことで出た y/N (入る途中・store を移す・worktree の確かめ) にも、出てから 1 秒は `y` を受けない守りを付ける (design-tui.md 5 章の 7) | yugao は入るときに問いが出ることがあり、打っている途中のキーで答えないため |
| 届いた先の印とキー | `▸`・キーは設定できる | `↪` の印。`ctrl+o` は設定で変えられない。入力欄の中では `ctrl+o` を入力欄に渡し、書きかけがあれば「書きかけを閉じてから ctrl+o」を出す | `[keys]` (#218) は入力欄のキーだけを扱う。入力欄のキーとぶつけないため |

## 1. ソケットの土台 `internal/localsock` (段階 1)

`internal/webui` から、web にも TUI にも要るものだけを移す。web の振る舞い・文言・終了コードは変えない (今のテスト `socket_test.go`・`socket_attack_test.go`・`socket_home_attack_test.go` がそのまま通ること)。

| 移すもの (今の場所) | `localsock` での名前 |
|---|---|
| `sockdir.go` の `CheckSocketDir`・`PrivateDir`・`socketPathOK`・`ownSocket`・`maxSocketPath` | `CheckDir`・`PrivateDir`・`PathOK`・`OwnSocket`・`MaxPath` |
| `socket.go` の `listenSocket`・`removeStale`・`removeStaleWith`・`knockSocket`・`passingKnockError`・`removeOwnSocket`・`errLiveSocket` | `Listen(dir, path)`・`RemoveStale`・`RemoveStaleWith`・`RemoveOwn`・`ErrLive` |
| `peer_darwin.go`・`peer_linux.go`・`peer_other.go` の `peerUID` | `PeerUID`。新しく `PeerPID` (Linux の `SO_PEERCRED`、macOS の `LOCAL_PEERPID`。ほかは取れない) |
| `serveConn` の「uid を確かめる → 2 秒で 1 行・上限まで読む」 | `ReadLine(conn, max, wait, peer func) ([]byte, error)`: 相手の uid が自分でなければ `ErrOtherUser`、1 行でない・大きすぎる・遅いは `ErrBadLine` |
| `ServeSockets` の受け付けの輪 (同時 4 つ・それより多ければすぐ閉じる) | `Serve(ctx, lns, max, handle func(*net.UnixConn))` と、止める `Sockets.Close` |
| `dial.go` の「フォルダを確かめ → ソケットが自分のものか → つなぐ → 相手の uid」 | `Dial(ctx, dir, path, timeout) (*net.UnixConn, error)`: 断るわけは `ErrUnsafe`・`ErrNotThere` |
| `sockproto.go` の `HomeMark` | `HomeMark(e)`。`webui.HomeMark` はこれを呼ぶだけにして残す |

- `webui` は `localsock` を使うように書き換えるだけ。web のコード (`CodeXxx`)・文言・回数・`SocketRequest` は `webui` に残す。
- 層: `localsock` は adapter (`filelock` と同じ)。`webui` (入り口) から使うので `entryAdapters` に足す。`golang.org/x/sys` を使ってよいパッケージの表は、`webui` を `localsock` に替える。
- Windows では、ソケットの関数は `ErrUnsupported` を返す。

## 2. 受け口 (段階 2)

### 2.1 フォルダとファイル

- フォルダ: いつも `$XDG_STATE_HOME/yugao/tui/` (無ければ 0700 で作る)。`XDG_RUNTIME_DIR` は使わない (TUI と呼ぶ側で有無が違うと別のフォルダを見て「TUI が無い」(3) になり、hub が二重に起動するため。web の候補の決め方 `xdg.WebRunDirs` とは別にする)。使うたびに `localsock.CheckDir` で確かめ、リンク・ほかの人のもの・0700 でないものは使わない (直さない)。
- ファイル名の決まり: `^[1-9][0-9]{0,9}\.sock$` と `^n-[0-9a-f]{32}\.(sock|lock)$`。ほかの名前は読まず、消さない。パスが 103 バイトを超えるなら待ち受けない。

### 2.2 TUI の待ち受け

`tui.RunCross` で動く TUI (リポジトリの外・中・bare の形の中) が、端末を取る前に待ち受ける。`wire.OpenCrossHere` に失敗して `tui.Run` (1 つのリポジトリの画面) で動くもの・Windows・相手の uid を確かめられない OS (`peer_other`) は待ち受けない (`--name` があれば終了コード 1)。

1. 名前があれば、名前のロック `n-<鍵>.lock` を `flock` (`O_NOFOLLOW`・0600) で取り、TUI が終わるまで持つ。取れなければ 50 ミリ秒あけて 3 回まで試し (呼ぶ側の確かめ (4.2) と一瞬ぶつかっても断らない)、だめなら端末を取らずに終了コード 4 (`名前 prj-security の yugao tui はもう動いています (pid 48213)`。pid はソケットに `info` で聞く。答えなければ pid なしの文)。
2. 自分のパス (`<pid>.sock` か `n-<鍵>.sock`) に古いソケットがあれば、自分の持ち物のソケットなら消す (名前のソケットはロックを持っているので、前の TUI のもの)。そうでなければ待ち受けない。
3. `net.ListenUnix` のあとすぐ `chmod 0600` (umask は変えない)。
4. 待ち受けに失敗したら、名前の無い TUI は動き、上の帯に 1 回「外から開く口を作れません: <わけ>」を出す。名前のある TUI は端末を取らずに終了コード 1 (ロックも外す)。`tui.Run` の形に `--name` を付けたときも 1。
5. `[ui] remote_open = false` でも待ち受け、`open` には `off` を答える (`info` は `accepts: false`)。名前のロックも持つ。
6. 名前のある TUI は、待ち受けたソケットの `dev`・`ino` を覚え、30 秒ごとと `info`・`open` を受けるたびに `Lstat` で比べる。変わっていれば消して待ち受け直し、下の行に 1 回「外から開く口 (prj-security) が置き換えられていたので作り直しました」。3 回 (1 秒ずつ) 失敗したら待ち受けを閉じてロックを外し、下の行に「外から開く口 (prj-security) を作れないので、名前を手放しました。開き直してください」を出し続ける。
7. 終わるとき: ソケットを閉じ、パスの `dev`・`ino` が自分の待ち受けたものと同じときだけ消し、ロックを放す。

### 2.3 古いソケットの片付け

呼ぶ側 (`yugao tui open`・`--list`・MCP) が読むときに片付ける。名前のソケットは消さない (消すのはロックを持った TUI だけ)。

- `Lstat` でソケットでない・自分の持ち物でない → 触らない。
- `<pid>.sock` につないで (1 つ 300 ミリ秒) `ECONNREFUSED`・`ENOENT` で、しかもその pid のプロセスが無い (`kill(pid, 0)` が `ESRCH`) ときだけ、`localsock.RemoveStale` (消す直前に `SameFile` で確かめ直す) で消す。プロセスがあれば (待ち受けを作っている途中など) 飛ばす。
- 名前の合うものを 128 個まで読み、答えた TUI を 32 個まで使う。つなぐのは 8 本ずつ並べ、全部で 1 秒まで。

## 3. やりとり

1 つの接続で 1 回だけ、JSON を 1 行送り、1 行受ける。

```json
{"v":1,"op":"info","home":"<HomeMark>"}
{"v":1,"op":"open","home":"<HomeMark>","from":"cli","target":"acme/api:add-limiter","approval":true}
```

```json
{"info":{"pid":48213,"ppid":48190,"name":"prj-security","accepts":true,"home":"<HomeMark>","inside":false,"scope":"","started_at":"…","folder":"/Users/me/prj/security","last_input_at":"…"}}
{"state":"opened"}            // または "held"・"queued"
{"error":"bad target"}        // または "bad request"・"too many"・"off"・"other repo"・"not registered"・"other home"
```

### 3.1 受ける側の検査 (順に。どれかで断ったら先を読まない)

1. 相手の uid が自分 (`localsock.ReadLine`)。違えば答えずに閉じる。
2. 2 秒・1 KiB・改行で終わる 1 行。`DisallowUnknownFields`・`v` は 1・`op` は `info` か `open`。`open` の `from` は `cli` か `mcp:<名前>` (名前は書き手の名前の決まり `actor` の MCP のクライアントの名前と同じ)。違えば `bad request`。
3. `home` が自分の `HomeMark` と同じ。違えば `other home`。
4. `open` は `from` の種類 (`cli`・`mcp`) ごとに 1 分に 10 回まで。超えれば `too many`。`info` は数えない。
5. `remote_open = false` なら `off`。
6. `target` は 300 バイトまで、形は `readmodel.ParseRemoteTarget` で確かめ直す (design-tui.md 2 章)。違えば `bad target`。画面には何も出さない。

- 同時に答える接続は 4 本まで。モデルへ渡すのを待つ `open` は 1 つだけにし、2 つ目は前のものを置き換える (最後に頼まれたものだけが届く)。
- モデルが 1.5 秒で答えない (`$EDITOR`・`ghq get` を `tea.Exec` で動かしている間はループが止まる) ときは `queued` を答える。開く先は届いていて、TUI はあとで届けるだけにする (design-tui.md 1 章)。
- 答えは 4 KiB まで。`error` は決まった短い印だけで、受けた値を入れない。JSON は `SetEscapeHTML(false)` で書く。
- 呼ぶ側は `open` の答えを 5 秒まで待つ。待ちきれなければ終了コード 1。

### 3.2 `info` の中身

| 項目 | 中身 |
|---|---|
| `pid`・`ppid` | TUI の pid と親 (ペインのシェル) の pid |
| `name` | 起動の `--name` (無ければ `""`) |
| `accepts` | `open` を受けるか (`remote_open`) |
| `home` | `HomeMark` |
| `inside`・`scope` | リポジトリの中で起動したか、その登録の `owner/name` (外か、まだ読めていなければ `""`) |
| `started_at`・`last_input_at` | 起動した時刻・最後にキーを押した / クリックした / 前に出た時刻 (RFC 3339。無ければ `started_at`) |
| `folder` | 起動したフォルダの実際のパス |

- tty・端末の環境変数は入れない (合意 4)。

### 3.3 呼ぶ側の、答えの検査

`info` の答えは、ほかのプロセスが作ったソケットかもしれないものとして確かめる。4 KiB まで・`DisallowUnknownFields`。相手の uid が自分で、pid が取れる OS では相手の pid が `info.pid` と同じ。名前の無いソケットは `pid` がファイル名と同じ、名前のソケットは `name` が名指しと完全一致で `n-<鍵>` が `name` から作った鍵と同じ。`home` が自分のものと同じ。`name` は 0.1 の形か空、`ppid` は正、`scope` は `readmodel.ValidScope` か空、時刻は RFC 3339 で今より 1 分以上先でない、`folder` は絶対パスで 1024 バイトまで・termsafe を通しても変わらない。外れたら、その TUI は無いものとして飛ばす。端末に出すときも termsafe を通す。

## 4. 選び方

### 4.1 名前なし

1. `--to <pid>`: `pid` か `ppid` がその数の TUI (名前のある TUI も)。無いか、`ppid` で 2 つ以上当たれば 3。`chosen_by: "to"`。
2. 候補: 名前の無い TUI のうち、`accepts` が真で、ほかのリポジトリの中で起動したもの (`inside` で `scope` が開く先の `owner/name` と違う (大文字小文字を区別しない) か `""`) でないもの。候補が無く、`accepts` が偽のために外したものがあれば 2 (`off`)。ほかは 3。
3. 候補が 1 つだけ → それ (`only`)。
4. 開く先のリポジトリの中で起動した TUI がある → その中で `last_input_at` が新しいもの (`repo`)。
5. ほか → `last_input_at` が新しいもの (`recent`)。同じなら `started_at` が新しいもの、それも同じなら pid の大きいもの。

### 4.2 名前で名指し (`--name`)

1. `n-<鍵>.sock` だけにつなぐ。ほかのソケットは読まない。
2. つながらない → ロック `n-<鍵>.lock` が持たれていなければ 3 (`not_running`)。持たれているか (`LOCK_SH|LOCK_NB` を試し、取れたらすぐ外す) 、100 ミリ秒あけて 2 回まで試し、だめなら 2 (`not_answering`。hub が二重に起動しないよう 3 にしない)。
3. `info` を 3.3 で確かめる。名前・`home` が違えば 3 (`reason` に `name_mismatch`・`other_home`)。
4. `open` を送る。名指しした TUI がほかのリポジトリの中で起動したものなら、TUI が `other repo` で断る (2)。

## 5. `yugao tui open` (段階 2)

```sh
yugao tui open [--name <名前> | --to <pid>] [--approval] [--json] <target>
yugao tui open --list [--json]
```

- `<target>` は `<owner/name>:<change>` か `<owner/name>#<番号>` (`readmodel.ParseRemoteTarget`)。`--name` と `--to` は一緒に使えない。形の誤り (300 バイトを超えるものも) は何もつながずに 2。`from` は環境変数によらずいつも `cli`。
- 子のコマンド `open` を足すので、リポジトリの中で `open` という名前の変更を開くときは `yugao tui <owner/name>:open` と書く。起動の `--approvals` (セクション 4) と、渡す `--approval` (確認画面) は別のもの (docs に並べて書く)。

| とき | 終了コード | 出力 (`--json` なしは標準エラーに 1 行) |
|---|---|---|
| 渡して、TUI が移った | 0 | `yugao tui (prj-security, pid 48213) に開きました` |
| 渡したが、TUI が届けるだけにした・`queued` | 0 | `yugao tui (prj-security, pid 48213) に届けました。TUI で移るかを聞きます` |
| TUI が断った (`off`・`too many`・`bad target`・`other repo`・`not registered`)・`not_answering` | 2 | `yugao tui (prj-security, pid 48213) が断りました: <短い印>` |
| 形の誤り・`--name` と `--to` の両方 | 2 | 何がおかしいかの 1 行 (値は termsafe と 80 字) |
| TUI が無い・名前の TUI が無い・`--to` の pid が無い・Windows | 3 | `名前 prj-security の yugao tui は動いていません` / `動いている yugao tui がありません` |
| そのほか (答えの形が違う・つないだあとに切れた) | 1 | |

- 名前の無い TUI は、出力の名前の所を `pid 48213, ~/src/acme` にする。文はすべて組 (`i18n.New`)。
- `--json` (標準出力に 1 行。型は `readmodel.TUIOpened`):

```json
{"v":1,"delivered":true,"state":"opened","pid":48213,"name":"prj-security","scope":"",
 "chosen_by":"name","candidates":1,
 "tui":{"pid":48213,"ppid":48190,"name":"prj-security","scope":"","started_at":"…","folder":"/Users/me/prj/security","last_input_at":"…"}}
```

  - `chosen_by`: `name`・`to`・`only`・`repo`・`recent`。届かないとき (3 と 2 の `not_answering`): `{"v":1,"delivered":false,"reason":"not_running","name":"prj-security","candidates":0}`。TUI が断ったとき: `"reason":"refused","detail":"<印>"`。`detail` は asagao にそろえて snake_case (`off`・`too_many`・`bad_target`・`other_repo`・`not_registered`、MCP だけ `not_allowed`)。ソケットの答えの印 (3 章) は空白のままで、呼ぶ側が置き換える。
- `--list`: 動いている TUI を、名前・pid・範囲 (`scope`)・起動したフォルダ (家を `~` に縮める)・最後の操作の順に並べるだけで、何も渡さない。`--json` は `{"v":1,"tuis":[<上の tui と同じ形>, …]}` (最後に操作した順、無ければ `[]` で 0)。asagao の `▸` (名前なしで選ばれるもの) は出さない (yugao は開く先によって選ぶものが変わる)。

## 6. MCP の道具 `open_in_tui` (段階 3)

- 引数: `target` (要る)・`approval` (bool)・`name`・`to_pid` (どれも任意。`name` と `to_pid` は一緒に使えない)。`[mcp] repos` があれば `repo`。検査は CLI と同じ関数。選び方は CLI と同じ (4 章。`name` のときはほかの TUI につながない)。
- `target` の `owner/name` は、`readFace` の面の `ApprovalList.List` の `Repos[0].Scope` と同じでなければ断る (`Unscoped` も断る)。
- `from` は `mcp:<クライアントの名前>`。TUI はいつも届けるだけにする (design-tui.md 1 章)。
- 答え: `yugao tui open --json` と同じ形。届かないときもエラーにせず `{"v":1,"delivered":false,"reason":…}` で、`reason` は `not_running`・`not_answering`・`refused` (`detail` に `off`・`too_many`・`bad_target`・`other_repo`・`not_registered`・`not_allowed`)。
- store に書かない。書き込みの回数に数えない。道具の説明: 「利用者の yugao tui に開く先を知らせる。画面は利用者が ctrl+o を押したときだけ移る。承認はできない」。

## 7. 設定 `[ui] remote_open`

```toml
[ui]
remote_open = true   # false: TUI は open を断る (yugao tui open は 2 で終わる。--name のときも)
```

既定は有効 (`*bool`、空は有効)。`internal/settings` と `internal/config`。

## 8. 守り (段階 1〜3 の全部で)

| 脅威 | 守り |
|---|---|
| ほかのユーザーが TUI を動かす | フォルダは 0700 で自分のもの (リンクでない)、ソケットは 0600。つないだら読む前に相手の uid を確かめる。呼ぶ側も TUI の uid (と取れれば pid) を確かめる |
| ほかの設定フォルダの yugao | `home` が同じでなければ断る・飛ばす |
| 同じユーザーのほかのプロセス (agent など) | `from` は自己申告で、境ではない (表示と「届けるだけ」の判断にだけ使う)。同じユーザーのプロセスは `from: "cli"` で送れ、`--approval` で登録したどのリポジトリの確認画面でも開ける。守りは、ソケットでできるのが表示を移すまでであること: 承認・outbox への書き込み・送り出しはしない。ただし移った先を開くことは手で開くときと同じで、`--approval` は `S` と同じ読み直し (GitHub を読み、同期を store に書く) をし、変更を開けば今と同じ読みが走る。操作の最中 (最後のキーから 2 秒) は移らない。移った直後 0.4 秒のキーを捨て、確認画面の確定のキーは開いてから 1 秒受けない。ソケットから開いた確認画面には「外から開きました」を出す |
| 名前のソケットの置き換え・偽の名前 | 名前のソケットを消すのはロックを持った TUI だけ。TUI は `dev`・`ino` を見張って作り直す (2.2 の 6)。呼ぶ側は `info` の名前・鍵・pid・`home` を比べる (3.3)。同じユーザーが名前の動いていないソケットを作って待つことは、守りの外 (asagao と同じ) |
| 偽のソケットがいつも選ばれる | `last_input_at`・`started_at` が今より 1 分以上先なら飛ばす |
| 大きい・遅い・壊れた要求 | 1 行 1 KiB・2 秒・知らないキーを断る・`target` 300 バイト・同時 4 本 |
| `target` に仕込まれた字 | TUI の側で `ParseRemoteTarget` (今の `parseTUITarget` と同じ形) を通す。変更の名前は store の中を名前で探すだけ。画面に出すときは `termsafe.Clip` で 80 字 |
| 登録していないリポジトリ | 開けるのは登録したリポジトリだけ (`not registered`) |
| 古いソケットの片付けで、動いている TUI やほかのファイルを消す | 名前の無いソケットだけを、pid のプロセスが無く、自分のソケットで、つないで断られるときだけ消す |
| エージェントが回数を使い切る | `from` の種類ごとに数える |
