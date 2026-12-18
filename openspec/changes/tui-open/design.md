# 設計: 動いている `yugao tui` に開く先を渡す (`tui-open`)

Issue #217。合意した案 (Issue のコメント) の 1〜6 と、あとから足した MCP の道具 `open_in_tui` を形にする。この文書は、ソケットの土台・`yugao tui --name`・`yugao tui open`・`open_in_tui`・守りを書く。受けた TUI の動き (保留・y/N・`ctrl+g`・`--approval`) は design-tui.md。同じ求めの asagao (asagao#297、`asagao open`) と、呼ぶ側 (hub) から見て同じになるよう、名前の形・終了コード・`open_in_tui` の答えをそろえる。

## 0. 決めたこと (合意の外で、設計で決めたもの)

| 論点 | 決め | 理由 |
|---|---|---|
| 名前の形 | 英数字 (ASCII)・`-`・`_`・`.` の 1〜64 字 (`^[A-Za-z0-9._-]{1,64}$`)。大文字と小文字は別。比べるのは完全一致 | asagao と同じ。hub は 2 つのツールに同じ名前を付ける。名前はソケットのパスに入らず (ロックのファイル名にだけ入る)、`/` を含まない |
| 同じ名前の TUI | 後から起動するほうを、端末を取る前に断る。終了コード **4** (`name_in_use`、「prj-security という名前の TUI が動いています」) | 名指しは「この 1 つ」に渡すためのもの。asagao と同じく 4 にして、hub が「4 なら `open` に切り替える」を形の誤り (2) と分けて決められるようにする |
| 名前の無い `tui open` | 名前の無い TUI だけが候補。名前を付けた TUI には渡さない | asagao と同じ。名前を付けた TUI は hub が名指しで使う。名指しの無い呼び出し (ほかのツール・手) が hub の prj の TUI を動かさない |
| `<target>` の形 | `<owner/name>:<change>` と `<owner/name>#<番号>` だけ。`<change>` 単独は断る | 呼ぶ側と TUI の作業フォルダは別。どのリポジトリか決まらない |
| 受けた TUI が答えるもの | `opened` (書きかけが無く、起動時と同じ開き方を始めた) か `held` (持った)。見つからない・GitHub をまだ読めないは TUI の下の行に出し、呼ぶ側には `opened` | 起動時の開き方は最初の読みや GitHub の一覧を待つことがある。呼ぶ側を待たせない (合意の「すぐ終わる」) |
| 確認の画面にいるとき・入る途中・送っている途中 | 書きかけと同じに扱う (持つ) | 選び (送るもの・レビュアー) と承認の途中を壊さない。入りや送り出しを途中で捨てない |
| だれから届いたか | 要求に `from` (`cli` か `agent`)。`yugao tui open` は `cli` (人の操作)、`open_in_tui` は `agent`。決めるのは送るコードの経路だけで、環境変数などから推さない | 質問者の求め (asagao#297 の 3 と同じ)。hub は人の CLI で切り替える |
| `agent` から届いたとき | 書きかけが無くても移らない。下の行に印を出し、人が `ctrl+g` で移る。y/N は聞かない (design-tui.md 5 章) | 人の画面をエージェントが動かさない。勝手に問いを出すと、打っている途中のキーが答えに吸われる |
| `open_in_tui` の `name` | 要る (省けない) | エージェントは人がどの TUI を見ているかを知らない。名前は hub (人) が付けて教える |
| `from` の重み | 案内で、守りの境ではない (5 章) | 同じユーザーのプロセスは `from: "cli"` でも送れる。守りは「表示を移すまでしかできない」こと |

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

- フォルダ: `yugao web` と同じ `xdg.WebRunDirs` の候補。作り方と確かめは `wire` の `runDirs` (無ければ 0700 で作り、リンク・ほかの人のもの・0700 でないものは断る) を、新しい `wire.TUIRunDirs(e)` から呼ぶ。
- ソケット: 確かめたすべての候補のフォルダに `tui-<pid>.sock` (0600) を作る (web と同じ。`XDG_RUNTIME_DIR` のある環境とない環境から呼ばれても届く)。パスが長すぎるフォルダは飛ばす。
- 起動のとき、それぞれのフォルダの `tui-<pid>.sock` の名前のもの (64 個まで) のうち、**その pid のプロセスがもう無い** (`kill(pid, 0)` が `ESRCH`) うえで `localsock.RemoveStale` の確かめ (自分のソケット・つないで断られる・確かめ直しても同じファイル) を通るものだけを消す。pid のプロセスがある (ほかの利用者のものを含む) ものは消さない。同時に起動した TUI が、作った直後でまだ listen していないソケットを消さないため。
- 名前のロック: `--name` があれば、確かめたすべての候補のフォルダで `tui-name-<名前>.lock` を `filelock.LockOr` で取り、TUI が終わるまで持つ。1 秒まで待って取れなければ `ErrTUINameInUse` (終了コード 4。呼ぶ側が `not_answering` を確かめるために一瞬取ったのとぶつかっても、起動を断らない)。ロックは中身を持たない。
- 終わるとき: ソケットを閉じて消し (`RemoveOwn`)、ロックを放す。

### 2.2 待つのはどの TUI か

- `tui.RunCross` で動く TUI (リポジトリの外、リポジトリの中、bare の形の中)。端末を取る前にソケットとロックを作る。
- 待たないもの: `wire.OpenCrossHere` に失敗して `tui.Run` (1 つのリポジトリの画面) で動くもの、Windows。`--name` を付けてこの形になったら起動を断る (終了コード 2、「この形では名前を付けられません」)。
- ソケットを 1 つも作れなかった (フォルダが安全でない・パスが長い) ときは、`--name` があれば起動を断る (終了コード 1。名指しで届かない名前を残さない)。無ければ TUI は動かし、上の帯に 1 行 (`StartNotice`) 「開く先を受ける口を作れませんでした: <わけ>」を出す。

### 2.3 受け答え (1 行の JSON・1 往復で閉じる)

```
→ {"v":1,"op":"who","home":"<HomeMark>","from":"cli"}
← {"v":1,"pid":4242,"name":"prj-security","inside":false,"scope":"","last":1766012345678}

→ {"v":1,"op":"open","home":"<HomeMark>","from":"cli","target":"acme/api:add-limiter","approval":true}
← {"v":1,"state":"opened"}      または {"v":1,"state":"held"}
← {"v":1,"error":"not_registered","message":"…"}
```

- `who`: TUI の pid・名前 (無ければ `""`)・リポジトリの中で起動したか (`inside`)・その `scope` (登録の `owner/name`。外か、まだ読めていなければ `""`)・最後にキーが押された時刻 (unix ミリ秒。まだ無ければ起動の時刻)。
- `open`: TUI のモデルに渡し、2 秒まで答えを待つ。モデルが 2 秒で答えない (`$EDITOR`・`ghq get` を `tea.Exec` で動かしている間は、Bubble Tea のループが止まる) ときは、受け口 (`tui.Remote`) が最後の 1 つを自分で持って `held` を答え、ループが戻った最初の `Update` でモデルに渡す。遅れて渡ったものは、書きかけの有無によらず持つだけにする (design-tui.md 1 章)。
- 受ける側の検査 (順に。どれかで断ったら、それより先を読まない):
  1. 相手の uid が自分 (`localsock.ReadLine`)。違えば何も答えずに閉じる。
  2. 2 秒・1 KiB・改行で終わる 1 行。`DisallowUnknownFields`・`v` は 1・`op` は `who` か `open`・`from` は `cli` か `agent` (要る)。`who` に `target`・`approval` があれば断る。違えば `bad_request`。
  3. `home` が自分の `HomeMark` と同じ。違えば `other_home`、無ければ `old_opener` (web と同じ)。
  4. 回数: `from` ごとに、`open` は 1 分に 10 回、`who` は 1 分に 60 回まで (TUI ごと。同じ `from` の呼び手どうしは区別できないのでまとめて)。`from` で分けるのは、エージェントが回数を使い切って hub の切り替えを止めないため。超えれば `busy`。
  5. `open` の `target` は 300 バイトまで、形は TUI の側で確かめ直す (`readmodel.ParseRemoteTarget`、design-tui.md 2 章)。
- 同時に 4 つまで (web と同じ)。それより多いつなぎはすぐ閉じる。
- 答えは 4 KiB まで。断る文 (`message`) に、届いた `target` を入れない (決まった文だけ)。

### 2.4 プロセスの組み方

- `internal/tuiopen` (新、adapter): 受ける側 `Serve(ctx, dirs, pid, name, Desk) (*Server, error)` と、呼ぶ側 `Choose`・`Open`。`localsock` と `filelock` (名前のロックを確かめる) だけを使い、`tui` を import しない。
- `Desk` は `tui.Remote` が満たす interface: `Who() (inside bool, scope string, last time.Time)` と `Deliver(target string, approval, fromAgent bool) (state, code string)`。
- `cmd/yugao` (`runTUIEnv`・`runCross`) が `wire.TUIRunDirs` → 名前のロック → `tuiopen.Serve` → `tui.CrossOptions.Remote` の順に組む。
- 形の検査 (`ParseTUITarget`・`ParseRemoteTarget`・`ValidTUIName`) は、`cmd/yugao`・`internal/tui`・`internal/mcpserver`・`internal/tuiopen` のどれからも使えるよう、shared の層の `readmodel` に置く (`ParseWebPath` と同じ扱い。入り口どうしは import できない)。`--json` と `open_in_tui` の答えの型 (`readmodel.TUIOpened`) も `readmodel` に置く。

## 3. `yugao tui open` (段階 2)

```sh
yugao tui open acme/api:add-limiter
yugao tui open --name prj-security acme/api#42
yugao tui open --approval --json acme/api:add-limiter
```

- 引数は `<target>` 1 つ (要る)。`--name <名前>`・`--approval`・`--json`。`from` は `cli`。
- 形の検査は呼ぶ側でも先にする (`readmodel.ParseRemoteTarget`・`ValidTUIName`)。違えば何もつながずに終了コード 2。
- 子のコマンド `open` を足すので、リポジトリの中で `open` という名前の変更を開くときは `yugao tui <owner/name>:open` と書く (docs に書く)。起動の `--approvals` (セクション 4) と、渡す `--approval` (確認の画面) は別のもの (docs に並べて書く)。
- 選び方 (`tuiopen.Choose`):
  1. すべての候補のフォルダ (`xdg.WebRunDirs`。作らない) を `localsock.CheckDir` で確かめ、`tui-<pid>.sock` の名前のもの (pid は 1〜7 桁の 10 進) を 64 個まで集める。同じ pid は 1 つにまとめる。
  2. それぞれに `who` を聞く (同時に、合わせて 3 秒まで)。答えの `pid` がファイルの名前の pid と違う・`name` が 0 章の形でも `""` でもない・`scope` が `readmodel.ValidScope` でも `""` でもないものは外す。`busy` と答えたものは「いるが答えられない」として残す。
  3. 名指しがあれば: `name` が同じもの。
     - 1 つなら、それに送る。
     - 2 つ以上 (ロックの外でしか起きない) なら、どれにも送らず終了コード 2 (`ambiguous_name`)。
     - 0 で、`busy` か答えない TUI があり、どれかのフォルダの `tui-name-<名前>.lock` が持たれている (待たずに取ってみて取れない) なら、終了コード 2 (`not_answering`、「prj-security の TUI は動いていますが、答えません」)。hub が二重に起動しないよう 3 にしない (asagao と同じ)。
     - そのほかは終了コード 3 (`not_running`、「prj-security という名前の TUI が動いていません」)。
  4. 名指しが無ければ: `name` が `""` のものだけ。`inside` で `scope` が `<target>` の `owner/name` と同じ (大文字小文字を区別しない) もの → `inside` でないもの → 同じ順位なら `last` が新しいもの → 同じなら pid の大きいもの。`inside` で `scope` が違うもの・`""` のものは外す。残らなければ、`busy` の候補があれば終了コード 1 (`busy`)、無ければ 3。
  5. 選んだ 1 つに `open` を送る (答えは 5 秒まで)。
- 名指しした TUI がリポジトリの中で起動したもので、`<target>` が別のリポジトリなら、TUI が `other_repo` で断る (決めるのは TUI)。
- 出力: 0 のとき、`--json` なら標準出力に 1 行 `{"v":1,"pid":4242,"name":"prj-security","scope":"","state":"opened"}` (`scope` は選んだ TUI の範囲、`name` は無ければ `""`)。`--json` が無ければ標準エラーに 1 行 (「動いている yugao tui (pid 4242) に渡しました」/「…渡しました。書きかけがあるので、TUI で確かめてから移ります」)。断ったときは標準出力に何も出さず、標準エラーに 1 行 `<code>: <文>` (`web open` と同じ形、termsafe と 300 字)。文はすべて組 (`i18n.New`)。

### 3.1 終了コード

| コード | いつ | 例 |
|---|---|---|
| 0 | 渡した (`opened`・`held`) | |
| 2 | 断られた | 形の誤り (`bad_target`・`bad_name`)・`not_registered`・`other_repo`・`ambiguous_name`・`not_answering`・`bad_request`・`other_home`・`old_opener`・`unsafe_socket`・`unsupported` (Windows) |
| 3 | 受けられる TUI が無い (`not_running`) | ソケットが無い・どれも答えない・名指しの名前が無い・ほかのリポジトリの中の TUI しか無い |
| 1 | そのほか | `busy` (回数・TUI が答えない)・`bad_answer`・つないだあとに切れた |
| 4 | (`yugao tui --name` の起動だけ) 同じ名前の TUI が動いている (`name_in_use`) | |

- TUI から来た `message` は termsafe を通して 200 字までで、`code` は `[a-z_]` の 32 字まで (`webui.answerError` と同じ確かめ)。

## 4. MCP の道具 `open_in_tui` (段階 3)

```json
{"name": "prj-security", "target": "acme/api:add-limiter", "approval": true}
```

- 引数: `name` (要る。0 章の形)・`target` (要る。`readmodel.ParseRemoteTarget`)・`approval` (省けば false)。`[mcp] repos` があれば、ほかの道具と同じく `repo` も付く。
- `target` の `owner/name` は、サーバーのリポジトリ (`repo` を渡せば、許したそのリポジトリ) の登録の `scope` と同じでなければ断る。`scope` は `readFace` の面の `ApprovalList.List` が返す `Repos[0].Scope` を使い、`Unscoped` (登録が無い・重なる) なら断る。エージェントに、扱ってよいリポジトリの外を開かせない。
- 選び方: 名指しだけ (3 章の 3)。要求の `from` は `agent`。
- 答え (`readmodel.TUIOpened`): 届いたら `{"v":1,"delivered":true,"pid":…,"name":…,"scope":…,"state":"held"}` (`agent` からは TUI がいつも持つだけなので `held`)。届かないときも道具のエラーにせず `{"v":1,"delivered":false,"reason":…,"detail":…}`。`reason` は `not_running` (名前の TUI が無い)・`not_answering`・`refused` (`detail` にコード: `bad_target`・`bad_name`・`not_allowed`・`other_repo`・`not_registered`・`ambiguous_name`・`busy`)。asagao の `open_in_tui` と同じ形。
- 承認・書き込みをしない。書き込みの回数に数えない。1 つのサーバーで 1 分に 6 回まで (`who` を全部の TUI に聞くので、TUI の側の回数より先に止める)。
- 道具の説明: 「人が見ている yugao tui に開く先を知らせるだけ。画面は人が ctrl+g を押したときだけ移る。承認はできない。name は人に聞く」。

## 5. 守り (段階 1〜3 の全部で)

| 脅威 | 守り |
|---|---|
| ほかのユーザーが TUI を動かす | フォルダは 0700 で自分のもの (リンクでない)、ソケットは 0600。つないだら読む前に相手の uid を確かめる。呼ぶ側も、TUI の uid を確かめてから送る |
| ほかの設定フォルダの yugao から渡される | `HomeMark` が同じでなければ断る |
| 同じユーザーのほかのプロセス (agent など) | `from` は案内で、境ではない: 同じユーザーのプロセスは `from: "cli"` で送れ、`--approval` で登録したどのリポジトリの確認画面でも開ける (MCP の「サーバーのリポジトリだけ」は、MCP を通したときだけ効く)。守りは、ソケットでできるのが表示を移すまでであること。承認・書き込み・送り出し・取り込み (`fetch`)・ほかの人の PR を取ってくることはしない (取ってくる確かめは人が `y` を押す)。ソケットで画面が替わったあと 1 秒はキーを受けず、その間とあとに開いた確認の `y` も、開いてから 1 秒は受けない (design-tui.md 6 章)。ソケットから開いた確認の画面には「外から開きました」を出す。回数は `from` ごとに 1 分 10 回 |
| 大きい・遅い・壊れた要求 | 1 行 1 KiB・2 秒・知らないキーを断る・`target` 300 バイト・同時 4 つ |
| `target` に仕込まれた字 | TUI の側で `ParseRemoteTarget` (今の `parseTUITarget` と同じ形: `scope` は `ValidScope`、番号は 1〜2147483647、変更の名前は termsafe を通しても変わらない・空白なし・`-` で始まらない・255 バイト) を通す。変更の名前は store の中を名前で探すだけで、git・パス・SQL の文に渡さない。画面に出すときは `termsafe.Clip` で 80 字 |
| 登録していないリポジトリ | 開けるのは登録したリポジトリだけ (`startKey` が `""` なら `not_registered`) |
| 古いソケットの片付けで、ほかのファイルや動いている TUI のソケットを消す | pid のプロセスが無く、自分のソケットで、つないで断られ、確かめ直しても同じファイルのときだけ消す |
| エージェントが回数を使い切って hub を止める | 回数を `from` ごとに数える。`open_in_tui` は MCP の側でも 1 分 6 回 |
| ソケットの答えで呼ぶ側の端末を汚す | 呼ぶ側は答えを `DisallowUnknownFields` で読み、`code`・`message`・`name`・`scope` を確かめてから出す |
