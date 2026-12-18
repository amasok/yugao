# 設計: 動いている `yugao tui` に開く先を渡す (`tui-open`)

Issue #217。合意した案 (Issue のコメント) の 1〜6 と、あとから足した MCP の道具 `open_in_tui` を形にする。この文書は、ソケットの土台・`yugao tui --name`・`yugao tui open`・`open_in_tui`・検査を書く。受けた TUI の動き (保留・y/N・`--approval`) は design-tui.md。

## 0. 決めたこと (合意の外で、設計で決めたもの)

| 論点 | 決め | 理由 |
|---|---|---|
| 名前の形 | 英小文字・数字・`-`・`_` の 1〜32 字で、初めは英小文字か数字 (`^[a-z0-9][a-z0-9_-]{0,31}$`)。比べるのは字のまま | `prj-security` の形がそのまま入る。大文字を許すと「`Prj` と `prj` は同じか」が生まれる。ファイルの名前に使っても `.`・`/`・`..` にならない |
| 同じ名前の TUI | 後から起動するほうを、端末を取る前に断る (終了コード 2、「prj-security という名前の TUI が動いています」)。名前ごとのロックファイルで決める | 名指しは「この 1 つ」に渡すためのもの。2 つを許すと、名指ししても別の prj に渡ることがある (名指しを足した理由そのもの) |
| 名前の無い TUI | 名指しの無い `tui open` の候補にはなる。名指しされることは無い | 合意の「名指しが無いときは A のまま」 |
| 名前を付けた TUI | 名指しの無い `tui open` の候補にもなる (順位は A のまま) | A の決まりを名前で変えない。名前を付けた TUI に名指し無しで渡したくないときは、呼ぶ側が名指しする |
| `<target>` の形 | `<owner/name>:<change>` と `<owner/name>#<番号>` だけ。`<change>` 単独は断る | 呼ぶ側の作業フォルダと TUI の作業フォルダは別。どのリポジトリか決まらない |
| 受けた TUI が答えるもの | `opened` (書きかけが無く、起動時と同じ開き方を始めた) か `held` (保留した)。見つからない・GitHub をまだ読めないは、TUI の下の行に出し、呼ぶ側には `opened` を返す | 起動時の開き方は、ダッシュボードの最初の読みや GitHub の一覧を待つことがある。呼ぶ側を待たせない (合意の「すぐ終わる」) |
| 確認の画面にいるとき | 書きかけと同じに扱う (保留) | 確認の画面は選び (送るもの・レビュアー) を持ち、承認の途中 (鍵の確かめ) もある。移ると選びが消える |
| だれから届いたか | 要求に `from` (`cli` か `agent`) を持たせる。`yugao tui open` は `cli` (人の操作)、MCP の `open_in_tui` は `agent`。決めるのは呼び出しの経路 (どのコードが送るか) だけで、環境変数などから推さない | 質問者の求め (asagao#297 の 3 と同じ)。hub は人の CLI で切り替えるので、CLI を人として扱わないと切り替わらなくなる |
| `agent` から届いたとき | 書きかけが無くても移らない。いつも保留にし、人が y/N で移る (design-tui.md 5 章) | 人の画面をエージェントが勝手に動かさない |
| `open_in_tui` の `name` | 要る (省けない) | エージェントは、人がどの TUI を見ているかを知らない。「最後にキーが押されたもの」で選ぶと、人が今使っている別の prj の TUI に届く。名前は hub (人) が付けて、エージェントに教える |
| CLI を agent が使ったら | `yugao tui open` は `cli` として届く (移る) | 経路で決める約束による。できるのは表示を移すことだけで、承認・書き込みには届かない (4 章) |

## 1. ソケットの土台 `internal/localsock` (段階 1)

`internal/webui` から、web にも TUI にも要るものだけを移す。web の振る舞い・文言・終了コードは変えない (今のテスト `socket_test.go`・`socket_attack_test.go`・`socket_home_attack_test.go` がそのまま通ること)。

| 移すもの (今の場所) | `localsock` での名前 |
|---|---|
| `sockdir.go` の `CheckSocketDir`・`PrivateDir`・`socketPathOK`・`ownSocket`・`maxSocketPath` | `CheckDir`・`PrivateDir`・`PathOK`・`OwnSocket`・`MaxPath` |
| `socket.go` の `listenSocket`・`removeStale`・`removeStaleWith`・`knockSocket`・`passingKnockError`・`removeOwnSocket`・`errLiveSocket` | `Listen(dir, path)`・`RemoveStale`・`RemoveStaleWith`・`RemoveOwn`・`ErrLive` |
| `peer_darwin.go`・`peer_linux.go`・`peer_other.go` の `peerUID` | `PeerUID` |
| `serveConn` の「uid を確かめる → 2 秒で 1 行・上限まで読む」 | `ReadLine(conn, max, wait, peer func) ([]byte, error)`: 相手の uid が自分でなければ `ErrOtherUser`、1 行でない・大きすぎる・遅いは `ErrBadLine` |
| `ServeSockets` の受け付けの輪 (同時 4 つ・それより多ければすぐ閉じる) | `Serve(ctx, lns, max, handle func(*net.UnixConn))` と、止める `Sockets.Close` |
| `dial.go` の「フォルダを確かめ → ソケットが自分のものか → つなぐ → 相手の uid」 | `Dial(ctx, dir, path, timeout) (*net.UnixConn, error)`: 断るわけは `ErrUnsafe`・`ErrNotThere` |
| `sockproto.go` の `HomeMark` | `HomeMark(e)`。`webui.HomeMark` はこれを呼ぶだけにして残す |

- `webui` は `localsock` を使うように書き換えるだけ。web のコード (`CodeXxx`)・文言 (`tSockXxx`)・1 分 10 回・`SocketRequest` は `webui` に残す。
- 層: `localsock` は adapter (`filelock` と同じ)。`webui` (入り口) から使うので `entryAdapters` に足す。`golang.org/x/sys` を使ってよいパッケージの表は、`webui` を `localsock` に替える。
- Windows では、ソケットの関数は `ErrUnsupported` を返す (今の `socket_other.go` と同じ形)。

## 2. TUI が待つ (段階 2)

### 2.1 置き場所と名前

- フォルダ: `yugao web` と同じ `xdg.WebRunDirs` の候補。作り方と確かめは `wire` の `runDirs` (今の web と同じ: 無ければ 0700 で作り、リンク・ほかの人のもの・0700 でないものは断る) を、新しい `wire.TUIRunDirs(e)` から呼ぶ。
- ソケット: 確かめた候補の初めのフォルダに `tui-<pid>.sock` (0600) を 1 つ。パスが長すぎれば次の候補。
- 起動のとき、そのフォルダの `tui-*.sock` (64 個まで) を `localsock.RemoveStale` で片付ける (自分のもので、つないでも断られるものだけ消す)。自分の pid の名前が残っていれば、同じく片付けてから作る。
- 名前のロック: `--name` があれば、確かめたすべての候補のフォルダで `tui-name-<名前>.lock` を `filelock.LockOr` で取り、TUI が終わるまで持つ。取れなければ `ErrTUINameInUse` (終了コード 2)。ロックは中身を持たない (`filelock` の今の形のまま)。
- 終わるとき: ソケットを閉じて消し (`RemoveOwn`)、ロックを放す。

### 2.2 待つのはどの TUI か

- `tui.RunCross` で動く TUI (リポジトリの外、リポジトリの中、bare の形の中)。端末を取る前にソケットとロックを作る。
- 待たないもの: `wire.OpenCrossHere` に失敗して `tui.Run` (1 つのリポジトリの画面) で動くもの、Windows。`--name` を付けてこの形になったら、名前は付けられないので起動を断る (終了コード 2、「この形では名前を付けられません」)。
- ソケットを作れなかった (フォルダが安全でない・パスが長い) ときは、`--name` があれば起動を断る (名指しで届かない名前を残さない)。無ければ TUI は動かし、上の帯に 1 行 (`StartNotice`) 「開く先を受ける口を作れませんでした: <わけ>」を出す。

### 2.3 受け答え (1 行の JSON・1 往復で閉じる)

```
→ {"v":1,"op":"who","home":"<HomeMark>"}
← {"v":1,"pid":4242,"name":"prj-security","inside":false,"scope":"","last":1766012345678}

→ {"v":1,"op":"open","home":"<HomeMark>","from":"cli","target":"acme/api:add-limiter","approval":true}
← {"v":1,"state":"opened"}      または {"v":1,"state":"held"}
← {"v":1,"error":"not_registered","message":"…"}
```

- `who`: TUI の pid・名前 (無ければ `""`)・リポジトリの中で起動したか (`inside`)・その `scope` (登録の `owner/name`。外か、まだ読めていなければ `""`)・最後にキーが押された時刻 (unix ミリ秒。まだ無ければ起動の時刻)。
- `open`: `from` は `cli` か `agent` (要る。ほかは `bad_request`)。TUI のモデルに渡し、2 秒まで答えを待つ (design-tui.md 1 章)。待ちきれなければ `busy`。
- 受ける側の検査 (順に。どれかで断ったら、それより先を読まない):
  1. 相手の uid が自分 (`localsock.ReadLine`)。違えば何も答えずに閉じる。
  2. 2 秒・1 KiB・改行で終わる 1 行。`DisallowUnknownFields`・`v` は 1・`op` は `who` か `open`。`who` に `target`・`approval` があれば断る。違えば `bad_request`。
  3. `home` が自分の `HomeMark` と同じ。違えば `other_home`、無ければ `old_opener` (web と同じ)。
  4. 回数: `open` は `from` ごとに 1 分に 10 回、`who` は 1 分に 60 回まで (TUI ごと。同じ `from` の呼び手どうしは区別できないのでまとめて)。`from` で分けるのは、エージェントが回数を使い切って hub の切り替えを止めないため。超えれば `busy`。
  5. `open` の `target` は 300 バイトまで、形は TUI の側で確かめ直す (`tui.ParseTarget`、design-tui.md 2 章)。
- 同時に 4 つまで (web と同じ)。それより多いつなぎはすぐ閉じる。
- 答えは 4 KiB まで。断る文 (`message`) に、届いた `target` を入れない (決まった文だけ)。

### 2.4 プロセスの組み方

- `internal/tuiopen` (新、adapter): 受ける側 `Serve(ctx, dir, Desk) (*Server, error)` と、呼ぶ側 `Who`・`Open`・`Choose`。`localsock` だけを使い、`tui` を import しない。
- `Desk` は `tui` に置く値 (`tui.Remote`) が満たす interface: `Who() (inside bool, scope string, last time.Time)` と `Deliver(target string, approval bool, fromAgent bool) (state, code string)`。pid と名前は `cmd/yugao` が `Serve` に渡す。
- `cmd/yugao` (`runTUIEnv`・`runCross`) が `wire.TUIRunDirs` → 名前のロック → `tuiopen.Serve` → `tui.CrossOptions.Remote` の順に組む。

## 3. `yugao tui open` (段階 2)

```sh
yugao tui open acme/api:add-limiter
yugao tui open --name prj-security acme/api#42
yugao tui open --approval --json acme/api:add-limiter
```

- 引数は `<target>` 1 つ (要る)。`--name <名前>`・`--approval`・`--json`。
- 形の検査は呼ぶ側でも先にする (`tui.ParseTarget`。`<change>` 単独・`--approvals` の形は断る)。名前は 0 章の形。違えば何もつながずに終了コード 2。
- 選び方 (`tuiopen.Choose`):
  1. すべての候補のフォルダ (`xdg.WebRunDirs`。作らない) を `localsock.CheckDir` で確かめ、`tui-<pid>.sock` の名前のもの (pid は 1〜7 桁の 10 進) を 64 個まで集める。
  2. それぞれに `who` を聞く (同時に、合わせて 3 秒まで)。つなげない・答えない・答えの形が違う・答えの `pid` がファイルの名前の pid と違うものは外す。答えの `name` は 0 章の形、`scope` は `readmodel.ValidScope` か `""` でなければ外す。
  3. 名指しがあれば: `name` が同じものだけ。1 つも無ければ終了コード 3 (`not_running`、「prj-security という名前の TUI が動いていません」)。2 つ以上 (ロックの外でしか起きない) は最後にキーが押されたもの。
  4. 名指しが無ければ: `inside` で `scope` が `<target>` の `owner/name` と同じ (大文字小文字を区別しない) もの → `inside` でないもの → 同じ順位なら `last` が新しいもの → 同じなら pid の大きいもの。`inside` で `scope` が違うもの・`""` のものは外す。残らなければ終了コード 3。
  5. 選んだ 1 つに `open` を送る (答えは 5 秒まで)。
- 名指しした TUI がリポジトリの中で起動したもので、`<target>` が別のリポジトリなら、TUI が `other_repo` で断る (呼ぶ側は先に外さない。決めるのは TUI)。
- 出力: 0 のとき、`--json` なら標準出力に 1 行 `{"v":1,"pid":4242,"name":"prj-security","scope":"","state":"opened"}` (`scope` は選んだ TUI の範囲、`name` は無ければ `""`)。`--json` が無ければ標準エラーに 1 行 (「動いている yugao tui (pid 4242) に渡しました」/「…渡しました。書きかけがあるので、TUI で確かめてから移ります」)。断ったときは標準出力に何も出さず、標準エラーに 1 行 `<code>: <文>` (`web open` と同じ形、termsafe と 300 字)。

### 3.1 終了コード

| コード | いつ | 例 |
|---|---|---|
| 0 | 渡した (`opened`・`held`) | |
| 2 | 断られた | 形の誤り (`bad_target`・`bad_name`)・`not_registered`・`other_repo`・`bad_request`・`other_home`・`old_opener`・`unsafe_socket`・`unsupported` (Windows) |
| 3 | 受けられる TUI が無い (`not_running`) | ソケットが無い・どれも答えない・名指しの名前が無い・ほかのリポジトリの中の TUI しか無い |
| 1 | そのほか | `busy` (回数・TUI が 2 秒で答えない)・`bad_answer`・つないだあとに切れた |

- 断るときの文は、`yugao tui open` 側で決まった文にする。TUI から来た `message` は termsafe を通して 200 字までで、`code` は `[a-z_]` の 32 字まで (`webui.answerError` と同じ確かめ)。

## 4. MCP の道具 `open_in_tui` (段階 3)

```json
{"name": "prj-security", "target": "acme/api:add-limiter", "approval": true}
```

- 引数: `name` (要る。0 章の形)・`target` (要る。`yugao tui open` と同じ形、`tui.ParseRemoteTarget`)・`approval` (省けば false)。`[mcp] repos` があれば、ほかの道具と同じく `repo` も付く。
- `target` の `owner/name` は、サーバーのリポジトリ (`repo` を渡せば、許したそのリポジトリ) の登録の `scope` と同じでなければ断る。`scope` が決まらない (登録が無い・重なる) ときも断る (`open_approval_page` と同じ)。エージェントに、扱ってよいリポジトリの外を開かせない。
- 選び方: 名指しだけ (3 章の 3)。その名前の TUI が無ければ、ほかの TUI に届けず `not_running` を返す。要求の `from` は `agent`。
- 結果: `{"v":1,"pid":…,"name":…,"scope":…,"state":"held"}` (`yugao tui open --json` と同じ形。`agent` からは TUI がいつも保留にするので `state` は `held`)。断ったときは道具のエラーで `<code>: <文>` (コードは 3.1 と同じ)。
- 承認・書き込みをしない。書き込みの回数に数えない。回数は TUI の側の `agent` の 1 分 10 回だけ。
- 書き手 (`agent:mcp:<クライアント>`) は使わない (store に書かない)。
- 道具の説明: 「人が見ている yugao tui に開く先を届けるだけ。表示は移さず、人が y で移る。承認はできない。name は人に聞く」。

## 5. 守り (段階 1〜3 の全部で)

| 脅威 | 守り |
|---|---|
| ほかのユーザーが TUI を動かす | フォルダは 0700 で自分のもの (リンクでない)、ソケットは 0600。つないだら読む前に相手の uid を確かめる。呼ぶ側も、TUI の uid を確かめてから送る |
| ほかの設定フォルダの yugao (テスト・別の環境) から渡される | `HomeMark` が同じでなければ断る |
| 同じユーザーのほかのプロセス (agent など) が開く先を送る | MCP からは表示を移さず届けるだけ (人が y で移る)。CLI からでも、できるのは「表示を移す」だけ。承認・書き込み・送り出し・取り込み (`fetch`)・ほかの人の PR を取ってくることはしない (起動時と同じく、ほかの人の PR は確かめの 1 行で止まり、`y` は人が押す)。`--approval` は確認の画面を開くだけで、`y` は画面が開いてから 1 秒たつまで受けない (design-tui.md 6 章)。1 分に 10 回まで |
| 大きい・遅い・壊れた要求 | 1 行 1 KiB・2 秒・知らないキーを断る・`target` 300 バイト・同時 4 つ |
| `target` に仕込まれた字 (制御文字・向きを変える字・パス) | TUI の側で `ParseTarget` (今の `parseTUITarget` と同じ形: `scope` は `ValidScope`、番号は 1〜2147483647、変更の名前は termsafe を通しても変わらない・空白なし・`-` で始まらない・255 バイト) を通す。変更の名前は store の中を名前で探すだけで、git・パス・SQL の文に渡さない。画面に出すときは `termsafe.Clip` で 80 字 |
| 登録していないリポジトリ | 開けるのは登録したリポジトリだけ (`startKey` が `""` なら `not_registered`) |
| 古いソケットの片付けで、ほかのファイルを消す | 自分のもので、ソケットで、つないで断られ、確かめ直しても同じファイルのときだけ消す (web と同じ `RemoveStale`) |
| ソケットの答えで呼ぶ側の端末を汚す | 呼ぶ側は答えを `DisallowUnknownFields` で読み、`code`・`message`・`name`・`scope` を確かめてから出す |
